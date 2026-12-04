package app

import (
	"strings"
	"sync"
	"testing"
)

func TestSaveMessageArtifactKeepsStoredTextAndSource(t *testing.T) {
	c := milestoneCore(t)
	putMessageArtifactFixture(t, c)
	content := "# Réponse\n\nSaved **Markdown**.\n"
	putMessageArtifactRecord(t, c, "message", Doc{"id": "reply", "sessionId": "chat", "runId": "run", "role": "assistant", "content": content})
	events, unsubscribe := c.SubscribeLiveEvents()
	defer unsubscribe()

	type saveResult struct {
		artifact Doc
		err      error
	}
	var callers sync.WaitGroup
	var results [2]saveResult
	for i := range results {
		callers.Go(func() {
			value, err := c.Call(t.Context(), "artifact.saveMessage", Doc{"sessionId": "chat", "messageId": "reply", "content": "caller-supplied replacement"})
			results[i] = saveResult{artifact: obj(value), err: err}
		})
	}
	callers.Wait()
	for _, result := range results {
		if result.err != nil {
			t.Fatal(result.err)
		}
		artifact := result.artifact
		if str(artifact, "id") == "" || str(artifact, "id") != str(results[0].artifact, "id") || str(artifact, "createdAt") != str(results[0].artifact, "createdAt") {
			t.Fatalf("repeated save did not return the original artifact: %v", artifact)
		}
		if str(artifact, "sourceMessageId") != "reply" || str(artifact, "source") != assistantArtifactSource || str(artifact, "runId") != "run" || str(artifact, "sessionId") != "chat" || str(artifact, "workspaceId") != "workspace" {
			t.Fatalf("artifact source is incorrect: %v", artifact)
		}
		if str(artifact, "after") != content || str(artifact, "name") != "Réponse.md" || number(artifact, "size", 0) != len(content) || str(artifact, "mediaType") != "text/markdown" || artifact["immutable"] != true || str(artifact, "path") != "" {
			t.Fatalf("unexpected inline Markdown artifact: %v", artifact)
		}
	}
	summaries, err := c.Store.ArtifactSummaries()
	if err != nil || len(summaries) != 1 || summaries[0]["after"] != nil || str(summaries[0], "sourceMessageId") != "reply" {
		t.Fatalf("unexpected artifact summaries: %v (%v)", summaries, err)
	}
	full, err := c.Call(t.Context(), "artifact.get", Doc{"id": str(summaries[0], "id")})
	if err != nil || str(obj(full), "after") != content {
		t.Fatalf("the saved contents could not be loaded: %v (%v)", full, err)
	}
	select {
	case event := <-events:
		if event.Type != "artifact_created" || event.RunID != "run" {
			t.Fatalf("unexpected event: %+v", event)
		}
	default:
		t.Fatal("artifact creation did not notify the frontend")
	}
	select {
	case event := <-events:
		t.Fatalf("duplicate save notified the frontend: %+v", event)
	default:
	}
}

func TestSaveMessageArtifactAdmitsOnlyCompletedAssistantResponses(t *testing.T) {
	c := milestoneCore(t)
	putMessageArtifactFixture(t, c)
	putMessageArtifactRecord(t, c, "run", Doc{"id": "failed", "sessionId": "chat", "workspaceId": "workspace", "status": "failed"})
	putMessageArtifactRecord(t, c, "run", Doc{"id": "foreign", "sessionId": "other-chat", "workspaceId": "workspace", "status": "completed"})
	for _, tc := range []struct {
		name    string
		message Doc
	}{
		{"foreign message", Doc{"sessionId": "other-chat"}},
		{"user message", Doc{"role": "user"}},
		{"incomplete message", Doc{"incomplete": true}},
		{"failed run", Doc{"runId": "failed"}},
		{"foreign run", Doc{"runId": "foreign"}},
		{"blank text", Doc{"content": " \n\t"}},
		{"oversized text", Doc{"content": strings.Repeat("é", maxAssistantArtifactSize/2+1)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			message := Doc{"id": "reply", "sessionId": "chat", "role": "assistant", "content": "Response"}
			for key, value := range tc.message {
				message[key] = value
			}
			putMessageArtifactRecord(t, c, "message", message)
			if _, err := c.Call(t.Context(), "artifact.saveMessage", Doc{"sessionId": "chat", "messageId": "reply"}); err == nil {
				t.Fatal("a message outside the save contract was accepted")
			}
		})
	}
	summaries, err := c.Store.ArtifactSummaries()
	if err != nil || len(summaries) != 0 {
		t.Fatalf("invalid saves produced records: %v (%v)", summaries, err)
	}

	// Older messages do not always have an associated run.
	putMessageArtifactRecord(t, c, "message", Doc{"id": "legacy", "sessionId": "chat", "role": "assistant", "content": "Earlier response"})
	value, err := c.Call(t.Context(), "artifact.saveMessage", Doc{"sessionId": "chat", "messageId": "legacy"})
	if err != nil || str(obj(value), "runId") != "" || str(obj(value), "sessionId") != "chat" {
		t.Fatalf("legacy reply was not saved to its conversation: %v (%v)", value, err)
	}
}

func putMessageArtifactFixture(t *testing.T, c *Core) {
	t.Helper()
	putMessageArtifactRecord(t, c, "workspace", Doc{"id": "workspace"})
	putMessageArtifactRecord(t, c, "session", Doc{"id": "chat", "workspaceId": "workspace"})
	putMessageArtifactRecord(t, c, "run", Doc{"id": "run", "sessionId": "chat", "workspaceId": "workspace", "status": "completed"})
}

func putMessageArtifactRecord(t *testing.T, c *Core, kind string, data Doc) {
	t.Helper()
	if err := c.Store.Put(kind, data); err != nil {
		t.Fatal(err)
	}
}
