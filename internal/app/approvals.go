package app

import (
	"context"
	"errors"
	"fmt"
	"gemmadesktop.local/app/internal/store"
	"gemmadesktop.local/app/internal/workspace"
)

func (c *Core) clearRunApprovalScopes(runID string) {
	if c == nil || runID == "" {
		return
	}
	c.mu.Lock()
	delete(c.runApprovalScopes, runID)
	c.mu.Unlock()
}

func approvalCandidateKeys(tool string, args any) []string {
	m, _ := args.(map[string]any)
	if m == nil {
		m = obj(args)
	}
	switch tool {
	case "run_command":
		if ro, _ := m["readOnly"].(bool); ro {
			return []string{"run_readonly_command"}
		}
	case "edit_file", "write_file":
		if raw, _ := m["path"].(string); raw != "" {
			if clean, err := workspace.Clean(raw, true); err == nil {
				return []string{"file:" + clean}
			}
		}
	}
	return nil
}

func (c *Core) matchedApprovalScope(runID, tool string, args any) string {
	if runID == "" {
		return ""
	}
	keys := approvalCandidateKeys(tool, args)
	if len(keys) == 0 {
		return ""
	}
	c.mu.Lock()
	scopes := c.runApprovalScopes[runID]
	var matched string
	for _, k := range keys {
		if scopes[k] {
			matched = k
			break
		}
	}
	c.mu.Unlock()
	return matched
}

func validateApprovalScope(runID, tool string, args any, allow bool, scope string) (string, error) {
	if scope == "" || scope == "once" {
		return "", nil
	}
	if !allow {
		return "", errors.New("approval scope can only be set when approving")
	}
	if runID == "" {
		return "", errors.New("run-scoped approval requires an active run")
	}
	m, _ := args.(map[string]any)
	if m == nil {
		m = obj(args)
	}
	switch scope {
	case "run_readonly_command":
		if tool != "run_command" || m["readOnly"] != true {
			return "", errors.New("run_readonly_command scope applies only to readOnly run_command calls")
		}
		return "run_readonly_command", nil
	case "run_file":
		if tool != "edit_file" && tool != "write_file" {
			return "", errors.New("run_file scope applies only to edit_file or write_file")
		}
		clean, err := workspace.Clean(str(m, "path"), true)
		if err != nil || clean == "" {
			return "", errors.New("run_file scope requires a clean workspace file path")
		}
		return "file:" + clean, nil
	default:
		return "", errors.New("unsupported approval scope")
	}
}

func (c *Core) approve(ctx context.Context, runID, tool string, args any, reason string) error {
	if scopeKey := c.matchedApprovalScope(runID, tool, args); scopeKey != "" {
		now := store.Now()
		d := Doc{
			"id":                  store.ID(),
			"runId":               runID,
			"tool":                tool,
			"arguments":           args,
			"reason":              reason,
			"status":              "approved",
			"autoApprovedByScope": scopeKey,
			"createdAt":           now,
			"resolvedAt":          now,
		}
		if e := c.Store.Put("approval", d); e != nil {
			return e
		}
		if e := c.Emit(runID, "approval", "Auto-approved by run scope", reason, Doc{"approvalId": d["id"], "tool": tool, "scope": scopeKey}); e != nil {
			return e
		}
		return nil
	}
	id := store.ID()
	ch := make(chan bool, 1)
	d := Doc{"id": id, "runId": runID, "tool": tool, "arguments": args, "reason": reason, "status": "pending", "createdAt": store.Now()}
	c.mu.Lock()
	c.approvals[id] = ch
	c.mu.Unlock()
	defer func() { c.mu.Lock(); delete(c.approvals, id); c.mu.Unlock() }()
	if e := c.Store.Put("approval", d); e != nil {
		return e
	}
	if runID != "" {
		if _, e := c.Store.Update("run", runID, func(r Doc) error { r["status"] = "waiting_approval"; return nil }); e != nil {
			return e
		}
	}
	if e := c.Emit(runID, "approval", "Approval required", reason, Doc{"approvalId": id, "tool": tool}); e != nil {
		return e
	}
	select {
	case <-ctx.Done():
		d["status"] = "expired"
		_ = c.Store.Put("approval", d)
		return ctx.Err()
	case allow := <-ch:
		if runID != "" {
			_, _ = c.Store.Update("run", runID, func(r Doc) error {
				if r["status"] == "waiting_approval" {
					r["status"] = "running"
				}
				return nil
			})
		}
		if !allow {
			return errors.New("The user denied this operation")
		}
		return nil
	}
}

func (c *Core) respondApproval(id string, allow bool) (any, error) {
	return c.respondApprovalScoped(id, allow, "")
}

func (c *Core) respondApprovalScoped(id string, allow bool, scope string) (any, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	ch := c.approvals[id]
	if ch == nil {
		return nil, errors.New("This approval is no longer pending")
	}
	d, e := c.Store.Get("approval", id)
	if e != nil {
		return nil, e
	}
	if d["status"] != "pending" {
		return nil, errors.New("This approval has already been answered")
	}
	runID := store.String(d, "runId")
	scopeKey, e := validateApprovalScope(runID, store.String(d, "tool"), d["arguments"], allow, scope)
	if e != nil {
		return nil, e
	}
	if allow {
		d["status"] = "approved"
	} else {
		d["status"] = "denied"
	}
	if scopeKey != "" {
		d["grantedScope"] = scopeKey
	}
	d["resolvedAt"] = store.Now()
	if e = c.Store.Put("approval", d); e != nil {
		return nil, e
	}
	if scopeKey != "" {
		if c.runApprovalScopes == nil {
			c.runApprovalScopes = map[string]map[string]bool{}
		}
		if c.runApprovalScopes[runID] == nil {
			c.runApprovalScopes[runID] = map[string]bool{}
		}
		c.runApprovalScopes[runID][scopeKey] = true
	}
	select {
	case ch <- allow:
		c.publishLiveEvent(LiveEvent{Type: "approval_resolved", RunID: runID})
		return d, nil
	default:
		return nil, fmt.Errorf("approval %s already delivered", id)
	}
}
