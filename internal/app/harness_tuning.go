package app

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"gemmadesktop.local/app/internal/harness"
	"gemmadesktop.local/app/internal/store"
)

func (c *Core) proposeRunTuning(ctx context.Context, p Doc) (Doc, error) {
	runID, err := required(p, "runId")
	if err != nil {
		return nil, err
	}
	run, err := c.Store.Get("run", runID)
	if err != nil {
		return nil, err
	}
	status := str(run, "status")
	if active(status) || (status != "failed" && run["incomplete"] != true && run["verification"] != "unverified") {
		return nil, errors.New("choose a finished failed, incomplete, or unverified run")
	}
	sessionID, workspaceID := str(run, "sessionId"), str(run, "workspaceId")
	session, err := c.Store.Get("session", sessionID)
	if err != nil {
		return nil, err
	}
	if str(session, "workspaceId") != workspaceID {
		return nil, errors.New("the run belongs to a different workspace")
	}
	id := "tuning-" + harness.Hash([]string{"guidance-v1", runID})[:24]
	summary, err := c.Store.ToolSummary(runID)
	if err != nil {
		return nil, err
	}
	evidence := fmt.Sprintf("Run %s finished with status %s. The journal recorded %d tool calls, %d failed calls, and %d unresolved outcomes.", runID, status, summary.ToolCalls, summary.FailedTools, summary.UnresolvedTools)
	before := "# Run evidence\n\n" + evidence + "\n"
	guidance := []string{}
	if summary.UnresolvedTools > 0 {
		guidance = append(guidance, "Before retrying a tool whose outcome is unknown, inspect the current state with an allowed read-only tool. Do not replay a write or command without evidence that it is still needed.")
	}
	if summary.FailedTools > 0 {
		guidance = append(guidance, "After a tool error, check the tool's declared arguments and the latest evidence. Change an unsupported argument or approach before retrying. Stop when the tool reports an approval or scope boundary.")
	}
	guidance = append(guidance, "Reserve time to report a result. If the operation or verification is incomplete, say what succeeded, what remains uncertain, and the next missing check. Base completion claims on recorded tool results.")
	proposal := strings.Join(guidance, "\n\n")
	after := before + "\n# Proposed tool guidance\n\n" + proposal + "\n"
	agentID := str(run, "agentId")
	if agentID == "" {
		agentID = "default"
	}
	row := Doc{
		"id": id, "runId": runID, "sessionId": sessionID, "workspaceId": workspaceID, "agentId": agentID,
		"name": "Harness tuning proposal.md", "mediaType": "text/markdown", "source": "harness_tuning",
		"createdAt": store.Now(), "size": len(after), "before": before, "after": after, "immutable": true,
		"tuningGuidance": proposal, "tuningStatus": "staged",
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if _, err = c.Store.Get("session", sessionID); err != nil {
		return nil, err
	}
	if existing, err := c.Store.Get("artifact", id); err == nil {
		return existing, nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	if err = c.Store.CreateOnce("artifact", id, row); err != nil {
		return nil, err
	}
	c.publishLiveEvent(LiveEvent{Type: "artifact_created", RunID: runID})
	return row, nil
}

func (c *Core) stageRunTuning(ctx context.Context, p Doc) (Doc, error) {
	id, err := required(p, "artifactId")
	if err != nil {
		return nil, err
	}
	baselineID, err := required(p, "baselineArmId")
	if err != nil {
		return nil, err
	}
	c.runtimeGuard.Lock()
	defer c.runtimeGuard.Unlock()
	if c.harness == nil {
		return nil, errors.New("Harness Lab is unavailable")
	}
	proposal, err := c.Store.Get("artifact", id)
	if err != nil {
		return nil, err
	}
	if str(proposal, "source") != "harness_tuning" {
		return nil, errors.New("choose a staged tuning proposal")
	}
	if _, err = c.Store.Get("workspace", str(proposal, "workspaceId")); err != nil {
		return nil, err
	}
	baseline, err := c.harness.GetArmV2(baselineID)
	if err != nil {
		return nil, err
	}
	if baseline.Provenance != "product:frozen" || baseline.Spec.WorkspaceID != str(proposal, "workspaceId") || baseline.Spec.AgentID != str(proposal, "agentId") {
		return nil, errors.New("choose a frozen product baseline for the proposal's workspace and agent")
	}
	if staged := str(proposal, "candidateArmId"); staged != "" {
		if str(proposal, "baselineArmId") != baselineID {
			return nil, errors.New("this proposal is already staged against another baseline")
		}
		return proposal, nil
	}
	if str(proposal, "tuningStatus") != "staged" {
		return nil, errors.New("the proposal is no longer staged")
	}
	current, err := c.currentHarnessBinding(baseline.Spec.WorkspaceID, baseline.Spec.AgentID)
	if err != nil {
		return nil, err
	}
	agent, err := c.Store.Get("agent", baseline.Spec.AgentID)
	if err != nil {
		return nil, err
	}
	frozen, err := c.FreezeAgent(agent)
	if err != nil {
		return nil, err
	}
	if baseline.Spec.ProfileBindingHash != harness.Hash(bindingSelectionV2(current)) || baseline.Spec.AuthorityHash != harnessAuthorityHash(frozen) ||
		(baseline.Revision.ParentID == "" && baseline.Revision.AuthoredBy.Kind == "baseline" && str(current, "revisionId") == "" &&
			str(agent, "instructions") != baseline.Revision.Content.Instructions) {
		return nil, errors.New("the baseline is stale; freeze the current product profile again")
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	candidate, err := c.harness.RegisterTuningArm(baseline, id, str(proposal, "tuningGuidance"))
	if err != nil {
		return nil, err
	}
	result, err := c.Store.Update("artifact", id, func(row Doc) error {
		row["baselineArmId"] = baselineID
		row["candidateArmId"] = candidate.ID
		row["tuningStatus"] = "candidate"
		return nil
	})
	if err == nil {
		c.publishLiveEvent(LiveEvent{Type: "artifact_updated", RunID: str(proposal, "runId")})
	}
	return result, err
}

func (c *Core) rejectRunTuning(ctx context.Context, p Doc) (Doc, error) {
	id, err := required(p, "artifactId")
	if err != nil {
		return nil, err
	}
	c.runtimeGuard.Lock()
	defer c.runtimeGuard.Unlock()
	result, err := c.Store.Mutate("artifact", id, func(row Doc) (Doc, error) {
		if str(row, "source") != "harness_tuning" {
			return nil, errors.New("choose a staged tuning proposal")
		}
		if str(row, "tuningStatus") == "rejected" {
			return nil, nil
		}
		if str(row, "tuningStatus") != "staged" {
			return nil, errors.New("the proposal already has a frozen candidate")
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		row["tuningStatus"] = "rejected"
		return row, nil
	})
	if err == nil {
		c.publishLiveEvent(LiveEvent{Type: "artifact_updated", RunID: str(result, "runId")})
	}
	return result, err
}
