package engine

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gemmadesktop.local/app/internal/inference"
	"gemmadesktop.local/app/internal/tools"
)

// countingBatchBackend records actual completion attempts, including retries.
// Several tool calls from a single model response count as one attempt.
type countingBatchBackend struct {
	inference.CompletionBackend
	generations atomic.Int32
}

func (b *countingBatchBackend) Generate(ctx context.Context, req inference.CompletionRequest, emit func(inference.ChatChunk) error, observe ...func(inference.ChatChunk)) error {
	b.generations.Add(1)
	return b.CompletionBackend.Generate(ctx, req, emit, observe...)
}

type csvBatchResult struct {
	Count      int `json:"count"`
	TotalCents int `json:"totalCents"`
}

// TestLiveBoundedDataBatch compares real read_file calls with a fixture-only
// structured CSV transform. Set GEMMA_LIVE_BATCH_MODEL to use local Ollama.
func TestLiveBoundedDataBatch(t *testing.T) {
	model := os.Getenv("GEMMA_LIVE_BATCH_MODEL")
	if model == "" {
		t.Skip("set GEMMA_LIVE_BATCH_MODEL for the local batching probe")
	}
	host, err := inference.NewClient("http://127.0.0.1:11434")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	identity, err := host.ResolveModel(ctx, model)
	if err != nil {
		t.Fatal(err)
	}
	version, err := host.Version(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("model=%s digest=%s ollama=%s context=4096 thinking=false temperature=0", model, identity.ArtifactDigest, version)
	root := t.TempDir()
	fixtures := map[string]string{
		"north.csv": "status,cents\npaid,1250\npending,500\npaid,300\n",
		"south.csv": "status,cents\npaid,950\npending,100\npaid,250\n",
	}
	for path, text := range fixtures {
		if err = os.WriteFile(filepath.Join(root, path), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var readTool ToolDefinition
	for _, def := range tools.Catalogue() {
		if def.Name == "read_file" {
			readTool = ToolDefinition{Name: def.Name, Description: def.Description, Parameters: def.Parameters}
			break
		}
	}
	if readTool.Name == "" {
		t.Fatal("no read_file catalogue entry")
	}
	batchTool := ToolDefinition{
		Name: "summarize_fixture_csv", Description: "Read two fixture CSV files, filter by status, and return matching row count and total cents.",
		Parameters: map[string]any{
			"type": "object", "additionalProperties": false, "required": []string{"paths", "status"},
			"properties": map[string]any{
				"paths": map[string]any{"type": "array", "minItems": 2, "maxItems": 2, "uniqueItems": true,
					"items": map[string]any{"type": "string", "enum": []string{"north.csv", "south.csv"}}},
				"status": map[string]any{"type": "string", "enum": []string{"paid", "pending"}},
			},
		},
	}
	for _, arm := range []ToolDefinition{readTool, batchTool} {
		t.Run(arm.Name, func(t *testing.T) {
			manager, err := tools.New(root, tools.Options{Mode: "read-only"})
			if err != nil {
				t.Fatal(err)
			}
			defer manager.Close()
			read := func(ctx context.Context, args map[string]any) (tools.Result, error) {
				if _, known := fixtures[argumentString(args, "path")]; !known {
					return tools.Result{}, errors.New("only the two fixture paths are allowed")
				}
				return manager.Execute(ctx, "read_file", args)
			}
			backend := &countingBatchBackend{CompletionBackend: host}
			var calls, failures, schemaFailures atomic.Int32
			execute := func(ctx context.Context, call ToolCall) (out ToolResult, err error) {
				calls.Add(1)
				defer func() {
					if err != nil {
						failures.Add(1)
					}
				}()
				if call.Name == readTool.Name {
					data, err := read(ctx, call.Arguments)
					return ToolResult{Content: data.Content}, err
				}
				if call.Name != batchTool.Name {
					return ToolResult{}, errors.New("unknown fixture tool")
				}
				paths, ok := call.Arguments["paths"].([]any)
				status := argumentString(call.Arguments, "status")
				if !ok || len(paths) != 2 || (status != "paid" && status != "pending") {
					return ToolResult{}, errors.New("choose both fixture paths and a supported status")
				}
				first, firstOK := paths[0].(string)
				second, secondOK := paths[1].(string)
				if !firstOK || !secondOK || first == second {
					return ToolResult{}, errors.New("choose two distinct fixture paths")
				}
				var total csvBatchResult
				for _, path := range []string{first, second} {
					result, err := read(ctx, map[string]any{"path": path})
					if err != nil {
						return ToolResult{}, err
					}
					var page struct {
						Content   string `json:"content"`
						Truncated bool   `json:"truncated"`
					}
					if err = json.Unmarshal([]byte(result.Content), &page); err != nil || page.Truncated {
						return ToolResult{}, errors.New("fixture read was incomplete")
					}
					rows, err := csv.NewReader(strings.NewReader(page.Content)).ReadAll()
					if err != nil || len(rows) < 2 || len(rows[0]) != 2 || rows[0][0] != "status" || rows[0][1] != "cents" {
						return ToolResult{}, errors.New("invalid fixture CSV")
					}
					for _, row := range rows[1:] {
						if row[0] == status {
							cents, err := strconv.Atoi(row[1])
							if err != nil {
								return ToolResult{}, err
							}
							total.Count++
							total.TotalCents += cents
						}
					}
				}
				return ToolResult{Data: map[string]any{"count": total.Count, "totalCents": total.TotalCents}}, nil
			}
			start := time.Now()
			runCtx, stop := context.WithTimeout(ctx, 50*time.Second)
			defer stop()
			result, err := New(backend).Run(runCtx, Request{
				Model: model, Tools: []ToolDefinition{arm}, ReadOnly: true, ContextSize: 4096, MaxSteps: 5,
				MaxToolCalls: 6, MaxOutputTokens: 256, Temperature: 0, Think: false, Timeout: 50 * time.Second,
				Instructions: "You are a workspace data assistant. Use the available tools to obtain evidence. Never guess. Respond with just the requested JSON object.",
				Prompt:       "Across north.csv and south.csv, count rows with status paid and sum their cents. You may use the available tool(s) in one turn. Reply as a JSON object with the integer fields count and totalCents.",
			}, func(e Event) {
				if e.Type == "tool_validation_failed" {
					schemaFailures.Add(1)
				}
			}, execute)
			var answer csvBatchResult
			gradeErr := json.Unmarshal([]byte(result.Content), &answer)
			correct := err == nil && !result.Incomplete && gradeErr == nil && answer == (csvBatchResult{Count: 4, TotalCents: 2750})
			t.Logf("arm=%s correct=%t model_rounds=%d tool_calls=%d tool_failures=%d schema_failures=%d elapsed=%s prompt_tokens=%d output_tokens=%d answer=%q error=%v",
				arm.Name, correct, backend.generations.Load(), calls.Load(), failures.Load(), schemaFailures.Load(),
				time.Since(start).Round(100*time.Millisecond), result.Usage.PromptEvalCount, result.Usage.EvalCount, result.Content, err)
			if !correct {
				t.Errorf("answer mismatch or incomplete result: %v %v", gradeErr, err)
			}
		})
	}
}

func argumentString(args map[string]any, key string) string {
	value, _ := args[key].(string)
	return value
}
