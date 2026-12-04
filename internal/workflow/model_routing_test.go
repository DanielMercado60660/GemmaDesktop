package workflow

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"

	"gemmadesktop.local/app/internal/engine"
	"gemmadesktop.local/app/internal/inference"
)

type routingFixture struct {
	mu       sync.Mutex
	requests []inference.CompletionRequest
}

func (*routingFixture) Descriptor() inference.BackendDescriptor {
	return inference.BackendDescriptor{Provider: inference.ProviderOllama}
}

func (*routingFixture) ResolveModel(_ context.Context, name string) (inference.CompletionModel, error) {
	return inference.CompletionModel{Name: name}, nil
}

func (b *routingFixture) Generate(_ context.Context, req inference.CompletionRequest, emit func(inference.ChatChunk) error, observe ...func(inference.ChatChunk)) error {
	b.mu.Lock()
	b.requests = append(b.requests, req)
	b.mu.Unlock()
	answer := "Handled by " + req.Model + "."
	if strings.Contains(req.Messages[len(req.Messages)-1].Content, "Classify fixture") {
		answer = "simple"
		if strings.Contains(req.Messages[len(req.Messages)-1].Content, "needs-deep-review") {
			answer = "escalate"
		}
	}
	chunk := inference.ChatChunk{Message: inference.Message{Content: answer}, Done: true, DoneReason: "stop"}
	for _, receive := range observe {
		receive(chunk)
	}
	return emit(chunk)
}

func TestWorkflowRoutesToFrozenModelAndToolProfile(t *testing.T) {
	definition := Definition{
		Nodes: []Node{
			{ID: "classify", Type: "agent", AgentID: "small", Prompt: "Classify fixture"},
			{ID: "route", Type: "condition", Condition: "equals: escalate"},
			{ID: "large", Type: "agent", AgentID: "large"},
			{ID: "small", Type: "agent", AgentID: "small"},
		},
		Edges: []Edge{
			{Source: "classify", Target: "route"},
			{Source: "route", Target: "large", Condition: "true"},
			{Source: "route", Target: "small", Condition: "false"},
		},
	}
	tools := []engine.ToolDefinition{{Name: "read_file"}, {Name: "write_file"}, {Name: "web_search"}}
	resolver := func(id string) (engine.Request, error) {
		profile := "inspect"
		if id == "large" {
			profile = "coding"
		}
		return engine.Request{Model: id + "-model", Tools: tools, HarnessMechanisms: engine.HarnessMechanisms{ToolSet: profile}}, nil
	}
	for _, test := range []struct {
		input string
		model string
		base  string
		tools []string
	}{
		{"simple-edit", "small-model", "", []string{"read_file"}},
		{"needs-deep-review", "large-model", "", []string{"read_file", "write_file"}},
		{"needs-deep-review", "large-model", "inspect", []string{"read_file"}},
	} {
		t.Run(test.input+":"+test.base, func(t *testing.T) {
			backend := &routingFixture{}
			execute := func(context.Context, engine.ToolCall) (engine.ToolResult, error) {
				return engine.ToolResult{}, errors.New("routing fixture should not execute tools")
			}
			request := engine.Request{
				Prompt: test.input, Model: "base", MaxSteps: 5,
				HarnessMechanisms: engine.HarnessMechanisms{ToolSet: test.base},
			}
			result, err := New(engine.New(backend)).Run(t.Context(), definition, request, nil, execute, resolver)
			if err != nil || !strings.Contains(result.Content, test.model) {
				t.Fatalf("workflow result: %q, error: %v", result.Content, err)
			}
			if len(backend.requests) != 2 ||
				backend.requests[0].Model != "small-model" || backend.requests[1].Model != test.model {
				t.Fatalf("unexpected model calls: %v", backend.requests)
			}
			used := []string{}
			for _, tool := range backend.requests[1].Tools {
				used = append(used, tool.Function.Name)
			}
			if !reflect.DeepEqual(used, test.tools) {
				t.Fatalf("selected tool profile delivered %v, expected %v", used, test.tools)
			}
		})
	}
}
