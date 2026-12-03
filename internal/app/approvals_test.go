package app

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestScopedRunApprovalsAuditAndDoNotLeakAcrossRuns(t *testing.T) {
	c, err := Open(filepath.Join(t.TempDir(), "data"))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	if err := c.Store.Put("run", Doc{"id": "run-1", "status": "running"}); err != nil {
		t.Fatal(err)
	}

	// Invalid scopes are rejected without mutating pending state.
	errCh := make(chan error, 1)
	go func() {
		errCh <- c.approve(t.Context(), "run-1", "delete_file", map[string]any{"path": "a.txt"}, "Delete file")
	}()
	var pendingID string
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		items, _ := c.Store.List("approval")
		for _, item := range items {
			if item["runId"] == "run-1" && item["status"] == "pending" {
				pendingID = str(item, "id")
				break
			}
		}
		if pendingID != "" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if pendingID == "" {
		t.Fatal("pending approval was not recorded")
	}
	if _, err := c.respondApprovalScoped(pendingID, true, "run_file"); err == nil {
		t.Fatal("expected run_file scope to be rejected for delete_file")
	}
	if _, err := c.respondApprovalScoped(pendingID, true, "once"); err != nil {
		t.Fatal(err)
	}
	if err := <-errCh; err != nil {
		t.Fatal(err)
	}

	// Granting run_file on edit_file auto-approves subsequent edits on that exact file within run-1.
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	go func() {
		errCh <- c.approve(ctx, "run-1", "edit_file", map[string]any{"path": "src/main.go"}, "Edit main.go")
	}()
	pendingID = ""
	for time.Now().Before(deadline) {
		items, _ := c.Store.List("approval")
		for _, item := range items {
			if item["runId"] == "run-1" && item["status"] == "pending" {
				pendingID = str(item, "id")
				break
			}
		}
		if pendingID != "" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if pendingID == "" {
		t.Fatal("second pending approval missing")
	}
	if _, err := c.respondApprovalScoped(pendingID, true, "run_file"); err != nil {
		t.Fatal(err)
	}
	if err := <-errCh; err != nil {
		t.Fatal(err)
	}

	// Same file in same run succeeds immediately without blocking and writes audited record.
	if err := c.approve(ctx, "run-1", "write_file", map[string]any{"path": "./src/main.go"}, "Rewrite main.go"); err != nil {
		t.Fatalf("scoped approval failed for same file: %v", err)
	}
	items, _ := c.Store.List("approval")
	foundAuto := false
	for _, item := range items {
		if item["autoApprovedByScope"] == "file:src/main.go" && item["status"] == "approved" {
			foundAuto = true
		}
	}
	if !foundAuto {
		t.Fatal("auto-approved action lacked audited approval record")
	}

	// Different run does NOT inherit run-1 scope.
	if c.matchedApprovalScope("run-2", "edit_file", map[string]any{"path": "src/main.go"}) != "" {
		t.Fatal("run-1 approval scope leaked to run-2")
	}
	// Cleanup removes run-1 scopes.
	c.clearRunApprovalScopes("run-1")
	if c.matchedApprovalScope("run-1", "edit_file", map[string]any{"path": "src/main.go"}) != "" {
		t.Fatal("run-1 approval scope survived cleanup")
	}
}
