package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestMCPToolDiscoveryAndCalls(t *testing.T) {
	listen, connect := mcp.NewInMemoryTransports()
	server, err := New().Connect(t.Context(), listen, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	client, err := mcp.NewClient(&mcp.Implementation{Name: "gemmadesktop-test", Version: "1.0.0"}, nil).Connect(t.Context(), connect, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	listed, err := client.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(listed.Tools) != 2 || listed.Tools[0].Name != "format_json" || listed.Tools[1].Name != "text_metrics" {
		t.Fatalf("unexpected tools: %+v", listed.Tools)
	}
	for _, tool := range listed.Tools {
		if !tool.Annotations.ReadOnlyHint || !tool.Annotations.IdempotentHint {
			t.Fatalf("missing read-only tool annotations on %q", tool.Name)
		}
	}

	var calls sync.WaitGroup
	for range 6 {
		calls.Go(func() {
			result, err := client.CallTool(t.Context(), &mcp.CallToolParams{Name: "text_metrics", Arguments: TextInput{Text: "café ☕\nnew line\n"}})
			if err != nil || result.IsError {
				t.Errorf("text_metrics failed: %v", err)
				return
			}
			var metrics TextMetrics
			data, _ := json.Marshal(result.StructuredContent)
			if err := json.Unmarshal(data, &metrics); err != nil || metrics != (TextMetrics{Bytes: 19, Characters: 16, Words: 4, Lines: 2}) {
				t.Errorf("unexpected metrics %+v: %v", metrics, err)
			}
		})
	}
	calls.Wait()

	result, err := client.CallTool(t.Context(), &mcp.CallToolParams{Name: "format_json", Arguments: JSONInput{JSON: `{"b":2,"a":9e4,"a":null}`}})
	if err != nil || result.IsError {
		t.Fatalf("format_json failed: %v", err)
	}
	var output FormattedJSON
	data, _ := json.Marshal(result.StructuredContent)
	if err := json.Unmarshal(data, &output); err != nil || output.JSON != "{\n  \"b\": 2,\n  \"a\": 9e4,\n  \"a\": null\n}" {
		t.Fatalf("unexpected formatted JSON %q: %v", output.JSON, err)
	}

	for _, input := range []JSONInput{{JSON: `{} []`}, {JSON: strings.Repeat("[", 33) + "{}" + strings.Repeat("]", 33)}, {JSON: strings.Repeat(" ", MaxInputBytes+1)}} {
		result, err := client.CallTool(t.Context(), &mcp.CallToolParams{Name: "format_json", Arguments: input})
		if err == nil && !result.IsError {
			t.Errorf("unexpected success for malformed or over-budget input (%d bytes)", len(input.JSON))
		}
	}
}

func TestMCPTransformsObserveCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := MeasureText(ctx, "text"); !errors.Is(err, context.Canceled) {
		t.Fatalf("text cancellation: %v", err)
	}
	if _, err := FormatJSON(ctx, "{}"); !errors.Is(err, context.Canceled) {
		t.Fatalf("JSON cancellation: %v", err)
	}
}
