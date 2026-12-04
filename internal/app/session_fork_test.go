package app

import "testing"

func TestConversationForkCopiesAncestryWithoutRunEffects(t *testing.T) {
	c := milestoneCore(t)
	fixture := []struct {
		kind string
		doc  Doc
	}{
		{"workspace", Doc{"id": "w"}},
		{"session", Doc{"id": "parent", "workspaceId": "w", "title": "Original"}},
		{"session", Doc{"id": "other", "workspaceId": "w", "title": "Other"}},
		{"run", Doc{"id": "partial-run", "sessionId": "parent", "workspaceId": "w", "status": "failed"}},
		{"run", Doc{"id": "complete-run", "sessionId": "parent", "workspaceId": "w", "status": "completed"}},
		{"message", Doc{"id": "q", "sessionId": "parent", "role": "user", "content": "first question"}},
		{"message", Doc{"id": "partial", "sessionId": "parent", "role": "assistant", "runId": "partial-run", "content": "incomplete reply"}},
		{"message", Doc{"id": "private", "sessionId": "other", "role": "assistant", "content": "other chat"}},
		{"message", Doc{"id": "a", "sessionId": "parent", "role": "assistant", "runId": "complete-run", "content": "completed reply"}},
		{"message", Doc{"id": "later", "sessionId": "parent", "role": "user", "content": "later question"}},
		{"toolcall", Doc{"id": "write", "runId": "complete-run", "tool": "write_file"}},
	}
	for _, entry := range fixture {
		if err := c.Store.Put(entry.kind, entry.doc); err != nil {
			t.Fatal(err)
		}
	}
	for _, rejected := range []string{"q", "partial", "private"} {
		if _, err := c.Call(t.Context(), "session.fork", Doc{"sessionId": "parent", "messageId": rejected}); err == nil {
			t.Fatalf("accepted %s as a branch point", rejected)
		}
	}
	result, err := c.Call(t.Context(), "session.fork", Doc{"sessionId": "parent", "messageId": "a"})
	if err != nil {
		t.Fatal(err)
	}
	branch := obj(result)
	branchID := str(branch, "id")
	if branchID == "" || str(branch, "parentSessionId") != "parent" || str(branch, "parentRunId") != "complete-run" || str(branch, "parentMessageId") != "a" {
		t.Fatalf("bad branch identity: %v", branch)
	}
	page, err := c.Store.MessagesBefore(branchID, "", 50)
	if err != nil || len(page.Messages) != 2 {
		t.Fatalf("unexpected ancestry %+v: %v", page, err)
	}
	for i, source := range []string{"q", "a"} {
		message := page.Messages[i]
		if str(message, "id") == source || str(message, "sourceMessageId") != source || str(message, "sessionId") != branchID || str(message, "runId") != "" {
			t.Fatalf("copied a source identity or lost ancestry: %v", message)
		}
	}
	if runs, err := c.Store.ListScoped("run", "sessionId", branchID); err != nil || len(runs) != 0 {
		t.Fatalf("branch gained a parent execution: %v %v", runs, err)
	}
	if _, err := c.deleteSession("parent"); err != nil {
		t.Fatal(err)
	}
	if page, err := c.Store.MessagesBefore(branchID, "", 50); err != nil || len(page.Messages) != 2 {
		t.Fatalf("branch depended on mutable parent history: %v %v", page, err)
	}
}
