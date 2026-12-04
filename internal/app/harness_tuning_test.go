package app

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"gemmadesktop.local/app/internal/inference"
)

func TestRunTuningCreatesProposalAndStagesFrozenCandidate(t *testing.T) {
	h := newIntegrationHarness(t, func(w http.ResponseWriter, _ *http.Request, _ inference.ChatRequest) {
		fmt.Fprintln(w, `{"done":true,"message":{"content":"Fixture answer."}}`)
	})
	if _, err := h.core.Store.Update("settings", "default", func(settings Doc) error {
		settings["dockerImage"] = "fixture@sha256:" + strings.Repeat("a", 64)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	profile := callIntegration(t, h.core, "capability.save", Doc{
		"name": "Tuning fixture", "executionProfile": "docker", "tools": []string{"read_file"},
	})
	agent := Doc{"id": "default", "name": "Fixture", "mode": "approval", "maxSteps": 3, "capabilityProfileId": profile["id"], "instructions": "Use the project evidence."}
	callIntegration(t, h.core, "agent.save", agent)
	if err := h.core.Store.Put("run", Doc{"id": "failed-run", "sessionId": h.sessionID, "workspaceId": h.workID, "agentId": "default", "status": "failed", "error": "UNTRUSTED_RESULT_DETAIL"}); err != nil {
		t.Fatal(err)
	}
	if err := h.core.Store.Put("toolcall", Doc{"id": "failed-tool", "runId": "failed-run", "status": "failed", "tool": "read_file", "arguments": "PRIVATE_TOOL_ARGUMENTS"}); err != nil {
		t.Fatal(err)
	}
	proposal := callIntegration(t, h.core, "harness.tuning.propose", Doc{"runId": "failed-run"})
	if proposal["tuningStatus"] != "staged" || proposal["runId"] != "failed-run" ||
		strings.Contains(str(proposal, "after"), "UNTRUSTED_RESULT_DETAIL") ||
		strings.Contains(str(proposal, "after"), "PRIVATE_TOOL_ARGUMENTS") {
		t.Fatalf("unexpected proposal evidence: %v", proposal)
	}
	baseline := func() Doc {
		t.Helper()
		return callIntegration(t, h.core, "harness.arms.create", Doc{
			"workspaceId": h.workID, "agentId": "default", "name": "Tuning baseline", "provenance": "product:frozen",
		})
	}
	old := baseline()
	agent["instructions"] = "Use the current project evidence."
	callIntegration(t, h.core, "agent.save", agent)
	if _, err := h.core.Call(t.Context(), "harness.tuning.stage", Doc{"artifactId": proposal["id"], "baselineArmId": old["id"]}); err == nil || !strings.Contains(err.Error(), "stale") {
		t.Fatalf("stale baseline was accepted: %v", err)
	}
	base := baseline()
	params := Doc{"artifactId": proposal["id"], "baselineArmId": base["id"]}
	staged := callIntegration(t, h.core, "harness.tuning.stage", params)
	retry := callIntegration(t, h.core, "harness.tuning.stage", params)
	candidate, err := h.core.harness.GetArmV2(str(staged, "candidateArmId"))
	if err != nil || candidate.ID == "" || candidate.ID != str(retry, "candidateArmId") ||
		candidate.Revision.Content.ToolGuidance != str(proposal, "tuningGuidance") ||
		candidate.Revision.AuthoredBy.Kind != "local_tuning" {
		t.Fatalf("invalid frozen candidate: %v %v", candidate, err)
	}
	binding, err := h.core.currentHarnessBinding(h.workID, "default")
	if err != nil || str(binding, "revisionId") != "" {
		t.Fatalf("staging changed the active binding: %v %v", binding, err)
	}
	if _, err := h.core.Call(t.Context(), "harness.tuning.reject", Doc{"artifactId": proposal["id"]}); err == nil {
		t.Fatal("a frozen candidate was retroactively rejected")
	}
	if err := h.core.Store.Put("run", Doc{"id": "interrupted-run", "sessionId": h.sessionID, "workspaceId": h.workID, "agentId": "default", "status": "interrupted", "incomplete": true}); err != nil {
		t.Fatal(err)
	}
	next := callIntegration(t, h.core, "harness.tuning.propose", Doc{"runId": "interrupted-run"})
	rejected := callIntegration(t, h.core, "harness.tuning.reject", Doc{"artifactId": next["id"]})
	if rejected["tuningStatus"] != "rejected" || rejected["after"] != next["after"] {
		t.Fatalf("rejection lost immutable proposal evidence: %v", rejected)
	}
	if _, err := h.core.Call(t.Context(), "harness.tuning.stage", Doc{"artifactId": next["id"], "baselineArmId": base["id"]}); err == nil {
		t.Fatal("a rejected proposal was staged")
	}
}
