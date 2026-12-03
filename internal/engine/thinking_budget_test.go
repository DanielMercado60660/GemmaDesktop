package engine

import (
	"context"
	"errors"
	"strings"
	"testing"

	"gemmadesktop.local/app/internal/inference"
)

func TestThinkingBudgetGuardInterruptsAndForcesThinkingOffOnSecondRetry(t *testing.T) {
	b := &cycleScriptBackend{}
	b.script = func(_ context.Context, n int, emit func(inference.ChatChunk) error, observe []func(inference.ChatChunk)) error {
		switch n {
		case 1, 2:
			// Exceeds max(2048, 256*3)=2048 runes with zero visible content or tool calls.
			return emit(inference.ChatChunk{Message: inference.Message{Thinking: strings.Repeat("reasoning ", 260)}})
		default:
			return cycleFinal(emit, observe, inference.Message{Content: "concise answer"}, "stop")
		}
	}
	var events []Event
	req := Request{
		Model:             "fixture",
		Instructions:      "Keep the same permissions.",
		Prompt:            "Solve cleanly",
		MaxSteps:          4,
		MaxOutputTokens:   256,
		HarnessMechanisms: HarnessMechanisms{ThinkingBudgetGuard: true},
	}
	result, err := New(b).Run(t.Context(), req, func(e Event) { events = append(events, e) }, nil)
	if err != nil || result.Incomplete || result.Content != "concise answer" || len(b.requests) != 3 {
		t.Fatalf("unexpected result: err=%v result=%+v requests=%d", err, result, len(b.requests))
	}
	if b.requests[1].Controls.Thinking != inference.ThinkingDefault {
		t.Fatalf("first retry unexpectedly changed thinking mode: %v", b.requests[1].Controls.Thinking)
	}
	if b.requests[2].Controls.Thinking != inference.ThinkingOff {
		t.Fatalf("second retry did not force ThinkingOff: %v", b.requests[2].Controls.Thinking)
	}
	interrupted := 0
	for _, e := range events {
		if e.Type == "thinking_budget_interrupted" {
			interrupted++
		}
	}
	if interrupted != 2 {
		t.Fatalf("expected 2 thinking_budget_interrupted events, got %d", interrupted)
	}
}

func TestThinkingBudgetGuardAllowsNormalThinkingWhenVisibleOutputStarts(t *testing.T) {
	b := &cycleScriptBackend{}
	b.script = func(_ context.Context, _ int, emit func(inference.ChatChunk) error, observe []func(inference.ChatChunk)) error {
		if err := emit(inference.ChatChunk{Message: inference.Message{Content: "Answer: "}}); err != nil {
			return err
		}
		if err := emit(inference.ChatChunk{Message: inference.Message{Thinking: strings.Repeat("long ", 600)}}); err != nil {
			return err
		}
		return cycleFinal(emit, observe, inference.Message{Content: "42"}, "stop")
	}
	req := Request{
		Model:             "fixture",
		Prompt:            "Calculate",
		MaxSteps:          2,
		MaxOutputTokens:   256,
		HarnessMechanisms: HarnessMechanisms{ThinkingBudgetGuard: true},
	}
	result, err := New(b).Run(t.Context(), req, nil, nil)
	if err != nil || result.Content != "Answer: 42" || len(b.requests) != 1 {
		t.Fatalf("visible output interrupted prematurely: err=%v result=%+v", err, result)
	}
}

func TestThinkingBudgetExhaustedFailsWithErrThinkingBudget(t *testing.T) {
	b := &cycleScriptBackend{script: func(_ context.Context, _ int, emit func(inference.ChatChunk) error, _ []func(inference.ChatChunk)) error {
		return emit(inference.ChatChunk{Message: inference.Message{Thinking: strings.Repeat("r", 2500)}})
	}}
	req := Request{
		Model:             "fixture",
		Prompt:            "Solve",
		MaxSteps:          1,
		MaxOutputTokens:   256,
		HarnessMechanisms: HarnessMechanisms{ThinkingBudgetGuard: true},
	}
	result, err := New(b).Run(t.Context(), req, nil, nil)
	if !errors.Is(err, ErrThinkingBudget) || !result.Incomplete || len(b.requests) != 1 {
		t.Fatalf("expected ErrThinkingBudget, got err=%v result=%+v", err, result)
	}
}
