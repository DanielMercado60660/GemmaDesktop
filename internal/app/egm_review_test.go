package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"gemmadesktop.local/app/internal/inference"
	"gemmadesktop.local/app/internal/store"
)

type reviewTestBackend struct {
	inference.CompletionBackend
	requests []inference.CompletionRequest
	chunks   []inference.ChatChunk
}

func (b *reviewTestBackend) Generate(_ context.Context, req inference.CompletionRequest, emit func(inference.ChatChunk) error, _ ...func(inference.ChatChunk)) error {
	b.requests = append(b.requests, req)
	for _, chunk := range b.chunks {
		if err := emit(chunk); err != nil {
			return err
		}
	}
	return nil
}

func TestArtifactReviewUsesOneToolFreeRequest(t *testing.T) {
	backend := &reviewTestBackend{chunks: []inference.ChatChunk{
		{Message: inference.Message{Thinking: "internal reasoning", Content: "## Understanding\n"}},
		{Message: inference.Message{Content: "The plan adds a workflow."}, Done: true, DoneReason: "stop", TokenCountsPresent: true, Metrics: inference.Metrics{PromptEvalCount: 60, EvalCount: 8}},
	}}
	prompt := "Artifact:\nAdd a workflow"
	content, receipt, err := generateArtifactReview(t.Context(), backend, "gemma", 4096, 1024, prompt, true)
	if err != nil {
		t.Fatal(err)
	}
	if content != "## Understanding\nThe plan adds a workflow." || !receipt.TokenCountsPresent || receipt.EvalCount != 8 {
		t.Fatalf("content %q, receipt %+v", content, receipt)
	}
	if len(backend.requests) != 1 {
		t.Fatalf("sent %d requests", len(backend.requests))
	}
	req := backend.requests[0]
	expected := []inference.Message{{Role: "system", Content: reviewRubric}, {Role: "user", Content: prompt}}
	if req.Model != "gemma" || len(req.Tools) != 0 || !reflect.DeepEqual(req.Messages, expected) {
		t.Fatalf("unexpected model request %+v", req)
	}
	if req.Controls.ContextTokens != 4096 || req.Controls.MaxOutputTokens != 1024 || req.Controls.Thinking != inference.ThinkingOff {
		t.Fatalf("incorrect controls %+v", req.Controls)
	}
}

func TestArtifactReviewRejectsIncompleteAndOutOfContractOutput(t *testing.T) {
	for _, tc := range []struct {
		name  string
		chunk inference.ChatChunk
	}{
		{"truncated", inference.ChatChunk{Done: true, DoneReason: "length", Message: inference.Message{Content: "partial"}}},
		{"unterminated", inference.ChatChunk{Message: inference.Message{Content: "partial"}}},
		{"tool call", inference.ChatChunk{Done: true, Message: inference.Message{ToolCalls: []inference.ToolCall{{ID: "unexpected"}}}}},
		{"oversized", inference.ChatChunk{Done: true, Message: inference.Message{Content: strings.Repeat("a", reviewMaxOutputBytes+1)}}},
		{"empty", inference.ChatChunk{Done: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			backend := &reviewTestBackend{chunks: []inference.ChatChunk{tc.chunk}}
			content, _, err := generateArtifactReview(t.Context(), backend, "gemma", 4096, 1024, "Artifact:\nreview me", false)
			if err == nil || content != "" {
				t.Fatalf("accepted invalid review, %d bytes, error %v", len(content), err)
			}
			if backend.requests[0].Controls.Thinking != inference.ThinkingDefault {
				t.Fatal("unsupported thinking control was sent")
			}
		})
	}
}

func TestArtifactReviewInputIsScopedAndBounded(t *testing.T) {
	s, err := store.Open(filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	c := &Core{Store: s}
	session := Doc{"id": "selected", "workspaceId": "workspace"}
	for _, run := range []Doc{
		{"id": "selected-run", "workspaceId": "workspace", "sessionId": "selected"},
		{"id": "other-run", "workspaceId": "workspace", "sessionId": "other"},
		{"id": "foreign-workspace-run", "workspaceId": "other-workspace", "sessionId": "selected"},
	} {
		if err := s.Put("run", run); err != nil {
			t.Fatal(err)
		}
	}
	for _, artifact := range []Doc{
		{"id": "edit", "runId": "selected-run", "workspaceId": "workspace", "before": "old", "after": "new", "path": "/never/read"},
		{"id": "other", "runId": "other-run", "sessionId": "selected", "workspaceId": "workspace", "after": "private"},
		{"id": "conflicting-session", "runId": "selected-run", "sessionId": "other", "workspaceId": "workspace", "after": "private"},
		{"id": "foreign-workspace", "runId": "foreign-workspace-run", "sessionId": "selected", "workspaceId": "workspace", "after": "private"},
		{"id": "file-only", "runId": "selected-run", "workspaceId": "workspace", "path": "/never/read"},
		{"id": "inline", "sessionId": "selected", "workspaceId": "workspace", "after": "prior review"},
	} {
		if err := s.Put("artifact", artifact); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name   string
		input  Doc
		prompt string
		source string
	}{
		{"run artifact", Doc{"artifactId": "edit"}, "Artifact before:\nold\n\nArtifact after:\nnew", "edit"},
		{"inline artifact", Doc{"artifactId": "inline"}, "Artifact:\nprior review", "inline"},
		{"pasted text", Doc{"text": "selected excerpt"}, "Artifact:\nselected excerpt", ""},
		{"different session", Doc{"artifactId": "other"}, "", ""},
		{"conflicting session", Doc{"artifactId": "conflicting-session"}, "", ""},
		{"different workspace", Doc{"artifactId": "foreign-workspace"}, "", ""},
		{"file without retained text", Doc{"artifactId": "file-only"}, "", ""},
		{"both sources", Doc{"artifactId": "edit", "text": "selected excerpt"}, "", ""},
		{"neither source", Doc{}, "", ""},
		{"oversized", Doc{"text": strings.Repeat("β", reviewMaxInputBytes/2+1)}, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prompt, source, err := c.reviewInput(session, tc.input)
			if (err != nil) != (tc.prompt == "") || prompt != tc.prompt || source != tc.source {
				t.Fatalf("unexpected result %d bytes, source %q, error %v", len(prompt), source, err)
			}
		})
	}
}

func TestArtifactReviewJobsCancelReleaseAndRetry(t *testing.T) {
	started, stopped := make(chan struct{}), make(chan struct{})
	h := newIntegrationHarness(t, func(w http.ResponseWriter, r *http.Request, request inference.ChatRequest) {
		switch request.Messages[1].Content {
		case "Artifact:\nslow review":
			fmt.Fprintln(w, `{"message":{"content":"partial review"},"done":false}`)
			w.(http.Flusher).Flush()
			close(started)
			<-r.Context().Done()
			close(stopped)
		case "Artifact:\ntruncated review":
			fmt.Fprintln(w, `{"message":{"content":"partial review"},"done":true,"done_reason":"length"}`)
		default:
			fmt.Fprintln(w, `{"message":{"content":"Complete review."},"done":true,"done_reason":"stop"}`)
		}
	})
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	c := h.core
	startCtx, finishRequest := context.WithCancel(ctx)
	startedJob, err := c.Call(startCtx, "egm.review.start", Doc{"sessionId": h.sessionID, "text": "slow review"})
	finishRequest()
	if err != nil || str(obj(startedJob), "reviewId") == "" {
		t.Fatalf("start review: %v (%v)", startedJob, err)
	}
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("review did not outlive the start request")
	}
	handle := Doc{"sessionId": h.sessionID, "reviewId": str(obj(startedJob), "reviewId")}
	other := callIntegration(t, c, "session.create", Doc{"workspaceId": h.workID})
	foreignHandle := Doc{"sessionId": str(other, "id"), "reviewId": handle["reviewId"]}
	if _, err := c.Call(ctx, "egm.review.wait", foreignHandle); err == nil {
		t.Fatal("another conversation can access this review")
	}
	callIntegration(t, c, "egm.review.cancel", foreignHandle)
	callIntegration(t, c, "egm.review.cancel", Doc{"sessionId": h.sessionID, "reviewId": "unknown"})
	waitCtx, abandonWait := context.WithCancel(ctx)
	abandonWait()
	if _, err := c.Call(waitCtx, "egm.review.wait", handle); !errors.Is(err, context.Canceled) {
		t.Fatalf("wait request did not respect its context: %v", err)
	}
	if _, err := c.Call(ctx, "egm.review.start", Doc{"sessionId": h.sessionID, "text": "concurrent review"}); err == nil {
		t.Fatal("a second review bypassed the current job's admission slot")
	}
	select {
	case <-stopped:
		t.Fatal("unrelated Stop or wait request cancelled this review")
	default:
	}
	callIntegration(t, c, "egm.review.cancel", handle)
	callIntegration(t, c, "egm.review.cancel", handle)
	result, err := c.Call(ctx, "egm.review.wait", handle)
	if err != nil || !reflect.DeepEqual(obj(result), Doc{"status": "cancelled"}) {
		t.Fatalf("cancelled review returned %v (%v)", result, err)
	}
	select {
	case <-stopped:
	case <-ctx.Done():
		t.Fatal("fake Ollama never observed cancellation")
	}
	if artifacts, err := c.Store.List("artifact"); err != nil || len(artifacts) != 0 {
		t.Fatalf("cancelled review saved an artifact: %v (%v)", artifacts, err)
	}

	retry := callIntegration(t, c, "egm.review.start", Doc{"sessionId": h.sessionID, "text": "next review"})
	retryHandle := Doc{"sessionId": h.sessionID, "reviewId": retry["reviewId"]}
	result, err = c.Call(ctx, "egm.review.wait", retryHandle)
	completed := obj(result)
	if err != nil || str(completed, "status") != "completed" || str(completed, "content") != "Complete review." || str(completed, "model") != "fixture" {
		t.Fatalf("next review did not complete: %v (%v)", result, err)
	}
	callIntegration(t, c, "egm.review.cancel", retryHandle)
	if again := callIntegration(t, c, "egm.review.wait", retryHandle); !reflect.DeepEqual(again, completed) {
		t.Fatalf("late Stop changed the completed review: %v", again)
	}
	if saved, err := c.Store.Get("artifact", str(completed, "artifactId")); err != nil || str(saved, "after") != "Complete review." {
		t.Fatalf("completed review did not save its artifact: %v (%v)", saved, err)
	}

	rejected := callIntegration(t, c, "egm.review.start", Doc{"sessionId": h.sessionID, "text": "truncated review"})
	if _, err := c.Call(ctx, "egm.review.wait", Doc{"sessionId": h.sessionID, "reviewId": rejected["reviewId"]}); err == nil || !strings.Contains(err.Error(), "incomplete") {
		t.Fatalf("an incomplete response did not return a review error: %v", err)
	}
	if artifacts, err := c.Store.List("artifact"); err != nil || len(artifacts) != 1 {
		t.Fatalf("failed review left a partial artifact: %v (%v)", artifacts, err)
	}
	compat, err := c.Call(ctx, "egm.review", Doc{"sessionId": h.sessionID, "text": "blocking compatibility"})
	if result := obj(compat); err != nil || str(result, "content") != "Complete review." || str(result, "status") != "" {
		t.Fatalf("blocking review changed its contract: %v (%v)", result, err)
	}
}

func TestArtifactReviewJobsCanStopBeforeGeneration(t *testing.T) {
	h := newIntegrationHarness(t, func(w http.ResponseWriter, _ *http.Request, _ inference.ChatRequest) {
		t.Error("cancelled review reached generation")
		http.Error(w, "unexpected generation", http.StatusBadRequest)
	})
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	release, err := h.core.inferenceGate.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	started := callIntegration(t, h.core, "egm.review.start", Doc{"sessionId": h.sessionID, "text": "review waiting to begin"})
	handle := Doc{"sessionId": h.sessionID, "reviewId": started["reviewId"]}
	callIntegration(t, h.core, "egm.review.cancel", handle)
	result, err := h.core.Call(ctx, "egm.review.wait", handle)
	if err != nil || str(obj(result), "status") != "cancelled" {
		t.Fatalf("review did not stop before generation: %v (%v)", result, err)
	}
	if artifacts, err := h.core.Store.List("artifact"); err != nil || len(artifacts) != 0 {
		t.Fatalf("cancelled review saved an artifact: %v (%v)", artifacts, err)
	}
}

func TestArtifactReviewJobsEndWithCore(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	started := make(chan struct{})
	h := newIntegrationHarness(t, func(w http.ResponseWriter, r *http.Request, _ inference.ChatRequest) {
		fmt.Fprintln(w, `{"message":{"content":"partial review"},"done":false}`)
		w.(http.Flusher).Flush()
		close(started)
		select {
		case <-r.Context().Done():
		case <-ctx.Done():
		}
	})
	job := callIntegration(t, h.core, "egm.review.start", Doc{"sessionId": h.sessionID, "text": "review while closing"})
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("provider did not start")
	}
	h.close()
	h.core.mu.Lock()
	review := h.core.artifactReviews[str(job, "reviewId")]
	h.core.mu.Unlock()
	select {
	case <-review.done:
	default:
		t.Fatal("core closed before releasing the review reservation")
	}
	handle := Doc{"sessionId": h.sessionID, "reviewId": job["reviewId"]}
	if _, err := h.core.Call(ctx, "egm.review.wait", handle); !errors.Is(err, context.Canceled) {
		t.Fatalf("shutdown was mistaken for an explicit Stop: %v", err)
	}
	reopened, err := store.Open(filepath.Join(h.dir, "gemma.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if artifacts, err := reopened.List("artifact"); err != nil || len(artifacts) != 0 {
		t.Fatalf("shutdown saved an unfinished artifact: %v (%v)", artifacts, err)
	}
}

func TestArtifactReviewStopKeepsProviderCleanupFailures(t *testing.T) {
	if !onlyArtifactReviewCancellation(fmt.Errorf("reading provider response: %w", context.Canceled)) {
		t.Fatal("provider-wrapped cancellation was not recognized")
	}
	if onlyArtifactReviewCancellation(errors.Join(context.Canceled, errors.New("provider cleanup failed"))) {
		t.Fatal("cancellation hid a provider cleanup failure")
	}
}
