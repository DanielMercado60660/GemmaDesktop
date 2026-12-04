package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"gemmadesktop.local/app/internal/inference"
	"gemmadesktop.local/app/internal/store"
)

// SharedRuntimeStatus exposes readiness without disclosing workspace or session data.
func (c *Core) SharedRuntimeStatus() Doc {
	c.mu.Lock()
	defer c.mu.Unlock()
	return Doc{"ollamaAvailable": c.runtime["available"] == true}
}

// SharedRuntimeReview sends caller-supplied text to the same admission gate as
// the desktop reviewer. The shared route has no workspace, session, or tools.
func (c *Core) SharedRuntimeReview(ctx context.Context, text string) (any, error) {
	if len(text) > reviewMaxInputBytes || !utf8.ValidString(text) || strings.ContainsRune(text, 0) || strings.TrimSpace(text) == "" {
		return nil, errors.New("Supply between 1 byte and 32 KiB of readable review text")
	}
	ctx, cancel := context.WithTimeout(ctx, reviewTimeout)
	defer cancel()
	stop := context.AfterFunc(c.Context(), cancel)
	defer stop()
	release, err := c.reserveArtifactReview(ctx, cancel)
	if err != nil {
		return nil, err
	}
	defer release()
	agent, err := c.Store.Get("agent", "default")
	if err != nil {
		return nil, err
	}
	settings := c.Settings()
	model := str(agent, "model")
	if model == "" {
		model = str(settings, "defaultModel")
	}
	contextTokens := number(settings, "contextSize", 32768)
	outputTokens := min(1024, contextTokens/4)
	prompt := "Artifact:\n" + text
	if len(prompt)+len(reviewRubric)+128+outputTokens > contextTokens {
		return nil, errors.New("The review input is too large for the selected context")
	}
	runtimeID := c.runtimeID(agent)
	if err := c.validateCompletionChoice(runtimeID, model); err != nil {
		return nil, err
	}
	runtime, binding, err := c.completionBackend(ctx, runtimeID, model, contextTokens)
	if err != nil {
		return nil, err
	}
	if client, ok := runtime.(*inference.Client); ok {
		ctx = inference.WithVerifiedModel(ctx, client.BaseURL(), model)
	}
	modelIdentity, _ := binding["modelIdentity"].(inference.CompletionModel)
	content, _, err := generateArtifactReview(ctx, runtime, model, contextTokens, outputTokens, prompt, modelIdentity.Capabilities.Thinking)
	if err != nil {
		return nil, err
	}
	return Doc{"content": content, "model": model}, nil
}

// PendingSharedApprovals returns the active approval inbox for the local owner.
func (c *Core) PendingSharedApprovals() ([]Doc, error) {
	c.mu.Lock()
	ids := make([]string, 0, len(c.approvals))
	for id := range c.approvals {
		ids = append(ids, id)
	}
	c.mu.Unlock()
	slices.Sort(ids)
	approvals := make([]Doc, 0, min(100, len(ids)))
	for _, id := range ids {
		doc, err := c.Store.Get("approval", id)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if doc["status"] == "pending" {
			approvals = append(approvals, doc)
			if len(approvals) == 100 {
				break
			}
		}
	}
	return approvals, nil
}

// RespondSharedApproval answers exactly one pending intent and records the
// authenticated owner. Only the transport's owner route calls this method.
func (c *Core) RespondSharedApproval(id, owner string, allow bool) (any, error) {
	if owner == "" {
		return nil, errors.New("An authenticated runtime owner is required")
	}
	return c.respondApprovalAs(id, allow, "once", "shared:"+owner)
}
