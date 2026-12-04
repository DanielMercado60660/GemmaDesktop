package app

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"gemmadesktop.local/app/internal/inference"
)

func TestSharedRuntimeReviewUsesCallerTextOnly(t *testing.T) {
	calls := make(chan inference.ChatRequest, 1)
	h := newIntegrationHarness(t, func(w http.ResponseWriter, _ *http.Request, request inference.ChatRequest) {
		calls <- request
		fmt.Fprintln(w, `{"done":true,"done_reason":"stop","message":{"content":"## Findings\nPotential gap"}}`)
	})
	private := Doc{"id": "private-message", "sessionId": h.sessionID, "role": "user", "content": "Workspace-only conversation"}
	if err := h.core.Store.Put("message", private); err != nil {
		t.Fatal(err)
	}
	result, err := h.core.SharedRuntimeReview(t.Context(), "A caller's sample text")
	if err != nil || str(obj(result), "content") != "## Findings\nPotential gap" {
		t.Fatalf("unexpected result %+v: %v", result, err)
	}
	select {
	case request := <-calls:
		if request.Model != "fixture" || len(request.Tools) != 0 || len(request.Messages) != 2 || request.Messages[0].Role != "system" || request.Messages[0].Content != reviewRubric || request.Messages[1].Content != "Artifact:\nA caller's sample text" {
			t.Fatalf("unexpected model request: %+v", request)
		}
	default:
		t.Fatal("the shared runtime did not call the local model")
	}
	artifacts, err := h.core.Store.ArtifactSummaries()
	if err != nil || len(artifacts) != 0 {
		t.Fatalf("shared review wrote an artifact: %+v, %v", artifacts, err)
	}
}

func TestSharedRuntimeOwnerDecisionPersistsAcrossRestart(t *testing.T) {
	h := newIntegrationHarness(t, func(http.ResponseWriter, *http.Request, inference.ChatRequest) {
		t.Error("approval test should not call the model")
	})
	if duplicate, err := Open(h.dir); err == nil {
		duplicate.Close()
		t.Fatal("a second runtime acquired the app data lock")
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	decisions := make(chan error, 1)
	go func() {
		decisions <- h.core.approve(ctx, "", "write_file", Doc{"path": "example.txt"}, "Shared approval test")
	}()
	id := str(pendingIntegration(t, h.core, ""), "id")
	pending, err := h.core.PendingSharedApprovals()
	if err != nil || len(pending) != 1 || str(pending[0], "id") != id {
		t.Fatalf("unexpected approval inbox: %+v, %v", pending, err)
	}
	decision, err := h.core.RespondSharedApproval(id, "owner-a", false)
	if err != nil || str(obj(decision), "resolvedBy") != "shared:owner-a" || str(obj(decision), "status") != "denied" {
		t.Fatalf("unexpected owner decision: %+v, %v", decision, err)
	}
	if err := <-decisions; err == nil || !strings.Contains(err.Error(), "denied") {
		t.Fatalf("owner decision did not reach the waiting run: %v", err)
	}
	if _, err := h.core.RespondSharedApproval(id, "owner-a", true); err == nil {
		t.Fatal("a completed approval could be answered again")
	}
	h.close()
	reopened, err := Open(h.dir)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	record, err := reopened.Store.Get("approval", id)
	if err != nil || str(record, "resolvedBy") != "shared:owner-a" || str(record, "status") != "denied" {
		t.Fatalf("owner receipt changed after restart: %+v, %v", record, err)
	}
	if _, err := reopened.RespondSharedApproval(id, "owner-a", true); err == nil {
		t.Fatal("restart made a previous approval actionable again")
	}
}
