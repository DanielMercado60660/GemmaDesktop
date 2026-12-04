package engine

import (
	"context"
	"errors"
	"testing"

	"google.golang.org/adk/v2/session"
	"google.golang.org/adk/v2/session/compaction"
	"google.golang.org/genai"
)

type memoryTestSummarizer func(context.Context, []*session.Event) (compaction.SummarizeResult, error)

func (f memoryTestSummarizer) SummarizeEvents(ctx context.Context, events []*session.Event) (compaction.SummarizeResult, error) {
	return f(ctx, events)
}

func TestPreCompactionCaptureFailureKeepsSummary(t *testing.T) {
	var order []string
	ctx := WithPreCompactionObserver(t.Context(), func(_ context.Context, turns []string) error {
		order = append(order, "capture")
		if len(turns) != 1 || turns[0] != "Remember that the workbench is local" {
			t.Fatalf("captured non-user text: %v", turns)
		}
		return errors.New("memory temporarily unavailable")
	})
	model := &observedSummarizer{inner: memoryTestSummarizer(func(_ context.Context, _ []*session.Event) (compaction.SummarizeResult, error) {
		order = append(order, "summary")
		return compaction.SummarizeResult{Content: genai.NewContentFromText("Original summary", genai.RoleModel)}, nil
	})}
	events := []*session.Event{
		{Author: "user"},
		{Author: "assistant"},
		{Author: "user", IsolationScope: "other"},
	}
	events[0].Content = genai.NewContentFromText("Remember that the workbench is local", genai.RoleUser)
	events[1].Content = genai.NewContentFromText("Remember that the workbench is remote", genai.RoleModel)
	events[2].Content = genai.NewContentFromText("Remember that another branch owns this", genai.RoleUser)
	result, err := model.SummarizeEvents(ctx, events)
	if err != nil || result.Content == nil || len(order) != 2 || order[0] != "capture" || order[1] != "summary" {
		t.Fatalf("capture blocked compaction: %+v order=%q err=%v", result, order, err)
	}
}
