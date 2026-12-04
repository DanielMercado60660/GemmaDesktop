package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gemmadesktop.local/app/internal/store"
	"gemmadesktop.local/app/internal/workspace"
)

func TestWorkspaceRestorePreviewsAndRechecksRecordedTextChanges(t *testing.T) {
	c := milestoneCore(t)
	root := t.TempDir()
	putMessageArtifactRecord(t, c, "workspace", Doc{"id": "workspace", "path": root})
	putMessageArtifactRecord(t, c, "session", Doc{"id": "parent", "workspaceId": "workspace"})
	putMessageArtifactRecord(t, c, "session", Doc{"id": "fork", "workspaceId": "workspace", "parentSessionId": "parent", "parentRunId": "anchor"})
	putMessageArtifactRecord(t, c, "run", Doc{"id": "anchor", "sessionId": "parent", "workspaceId": "workspace", "status": "completed", "startedAt": "2026-01-01T01:00:00Z", "finishedAt": "2026-01-01T01:01:00Z"})
	putMessageArtifactRecord(t, c, "run", Doc{"id": "later", "sessionId": "parent", "workspaceId": "workspace", "status": "failed", "startedAt": "2026-01-01T01:02:00Z"})
	putMessageArtifactRecord(t, c, "run", Doc{"id": "unrelated", "sessionId": "different", "workspaceId": "workspace", "status": "completed", "startedAt": "2026-01-01T01:02:00Z"})
	hash := func(s string) string { return workspace.Hash([]byte(s)) }
	record := func(id, run, tool, name, before, after string, data Doc) {
		t.Helper()
		data["path"] = name
		data["applied"] = true
		putMessageArtifactRecord(t, c, "toolcall", Doc{
			"id": id, "runId": run, "tool": tool, "status": "completed",
			"createdAt": "2026-01-01T01:02:" + id + "Z",
			"arguments": Doc{"path": name, "expectedHash": hash(before)},
			"result":    Doc{"data": data, "artifacts": []Doc{{"path": name, "before": before, "after": after}}},
		})
	}
	record("01", "later", "edit_file", "kept.md", "original\r\n", "middle", Doc{"created": false, "beforeHash": hash("original\r\n"), "afterHash": hash("middle")})
	record("02", "later", "write_file", "kept.md", "middle", "changed", Doc{"created": false, "beforeHash": hash("middle"), "afterHash": hash("changed")})
	record("03", "later", "write_file", "new.md", "", "created", Doc{"created": true, "beforeHash": hash(""), "afterHash": hash("created")})
	record("04", "later", "delete_file", "dropped.md", "deleted text", "", Doc{"beforeHash": hash("deleted text"), "beforeMode": 0750})
	record("05", "later", "delete_file", "legacy.md", "old record", "", Doc{})
	record("06", "unrelated", "write_file", "separate.md", "old unrelated data", "other chat", Doc{"created": false, "beforeHash": hash("old unrelated data"), "afterHash": hash("other chat")})
	for name, content := range map[string]string{"kept.md": "changed", "new.md": "created", "separate.md": "other chat"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0640); err != nil {
			t.Fatal(err)
		}
	}
	preview := func() restorePlan {
		t.Helper()
		result, err := c.Call(t.Context(), "restore.preview", Doc{"sessionId": "fork"})
		if err != nil {
			t.Fatal(err)
		}
		return result.(restorePlan)
	}
	check := func(name, want string) {
		t.Helper()
		got, err := os.ReadFile(filepath.Join(root, name))
		if err != nil || string(got) != want {
			t.Fatalf("%s: got %q (%v), want %q", name, got, err, want)
		}
	}
	first := preview()
	if !first.CanApply || len(first.Files) != 3 || len(first.Unsupported) != 1 || first.Files[0].Action != "recreate" || first.Files[1].Action != "restore" || first.Files[2].Action != "remove" {
		t.Fatalf("unexpected preview: %+v", first)
	}
	check("kept.md", "changed")
	if _, err := c.Call(t.Context(), "restore.apply", Doc{"sessionId": "fork", "revision": first.Revision}); err == nil {
		t.Fatal("restore applied without confirmation")
	}
	current := filepath.Join(root, "kept.md")
	if err := os.WriteFile(current, []byte("external edit"), 0640); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Call(t.Context(), "restore.apply", Doc{"sessionId": "fork", "revision": first.Revision, "confirmed": true}); err == nil {
		t.Fatal("stale preview was accepted")
	}
	check("new.md", "created")
	conflict := preview()
	if conflict.CanApply || conflict.Files[1].Action != "conflict" || conflict.Files[1].CurrentHash != hash("external edit") {
		t.Fatalf("external edit was not reported: %+v", conflict)
	}
	if err := os.WriteFile(current, []byte("changed"), 0640); err != nil {
		t.Fatal(err)
	}
	result, err := c.Call(t.Context(), "restore.apply", Doc{"sessionId": "fork", "revision": preview().Revision, "confirmed": true})
	if err != nil || str(obj(result), "status") != "applied" {
		t.Fatalf("restore failed: %+v (%v)", result, err)
	}
	check("kept.md", "original\r\n")
	check("dropped.md", "deleted text")
	check("separate.md", "other chat")
	if info, err := os.Stat(filepath.Join(root, "dropped.md")); err != nil || info.Mode().Perm() != 0750 {
		t.Fatalf("recreated permissions: %v (%v)", info, err)
	}
	if _, err := os.Lstat(filepath.Join(root, "new.md")); !os.IsNotExist(err) {
		t.Fatalf("undone file creation still exists: %v", err)
	}
	if next := preview(); next.CanApply || next.Files[1].Action != "unchanged" {
		t.Fatalf("completed restore was still actionable: %+v", next)
	}
}

func TestWorkspaceRestoreKeepsRecoveryConversation(t *testing.T) {
	c := milestoneCore(t)
	root := t.TempDir()
	putMessageArtifactRecord(t, c, "workspace", Doc{"id": "workspace", "path": root})
	putMessageArtifactRecord(t, c, "session", Doc{"id": "fork", "workspaceId": "workspace", "parentSessionId": "parent", "parentRunId": "anchor"})
	putMessageArtifactRecord(t, c, "session", Doc{"id": "other", "workspaceId": "workspace"})
	putMessageArtifactRecord(t, c, "message", Doc{"id": "fork-message", "sessionId": "fork"})
	putMessageArtifactRecord(t, c, "run", Doc{"id": "anchor", "sessionId": "parent", "workspaceId": "workspace", "status": "completed", "finishedAt": "2026-01-01T01:01:00Z"})
	deleteChat := func(id string) error {
		_, err := c.Call(t.Context(), "session.delete", Doc{"id": id})
		return err
	}

	release, err := c.reserveWorkspaceRestore("workspace", "fork")
	if err != nil {
		t.Fatal(err)
	}
	blockedErr := deleteChat("fork")
	release()
	if blockedErr == nil || !strings.Contains(blockedErr.Error(), "Wait for the workspace restore") {
		t.Fatalf("deletion during a reserved restore: %v", blockedErr)
	}

	id := store.ID()
	putMessageArtifactRecord(t, c, "workspace_restore", Doc{"id": id, "workspaceId": "workspace", "sessionId": "fork", "root": root, "status": "applying"})
	if err := deleteChat("fork"); err == nil || !strings.Contains(err.Error(), "Recover the interrupted workspace restore") {
		t.Fatalf("deletion with unresolved recovery: %v", err)
	}
	if _, err := c.Store.Get("message", "fork-message"); err != nil {
		t.Fatalf("blocked deletion changed chat history: %v", err)
	}
	if err := deleteChat("other"); err != nil {
		t.Fatalf("deleting unrelated chat in the same workspace: %v", err)
	}
	result, err := c.Call(t.Context(), "restore.recover", Doc{"sessionId": "fork", "id": id, "confirmed": true})
	if err != nil || str(obj(result), "status") != "not_applied" {
		t.Fatalf("interrupted restore recovery: %+v (%v)", result, err)
	}
	if err := deleteChat("fork"); err != nil {
		t.Fatalf("deletion after recovery: %v", err)
	}
	if _, err := c.Store.Get("session", "fork"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("expected recovered chat to be deleted: %v", err)
	}
}
