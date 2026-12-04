package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gemmadesktop.local/app/internal/store"
)

func TestArtifactRevisionKeepsEverySnapshot(t *testing.T) {
	c := milestoneCore(t)
	putMessageArtifactFixture(t, c)
	original := "# Café\r\n\r\nFirst draft.\r\n"
	putMessageArtifactRecord(t, c, "artifact", Doc{
		"id": "original", "runId": "run", "workspaceId": "workspace", "name": "Café.md",
		"mediaType": "text/plain", "after": original, "size": len(original),
	})
	write := func(parent, content string) Doc {
		t.Helper()
		result, err := c.Call(t.Context(), "artifact.revise", Doc{"id": parent, "content": content})
		if err != nil {
			t.Fatal(err)
		}
		doc := obj(result)
		if str(doc, "id") == "" || str(doc, "id") == parent || str(doc, "parentArtifactId") != parent || str(doc, "rootArtifactId") != "original" || str(doc, "workspaceId") != "workspace" || str(doc, "sessionId") != "chat" || str(doc, "runId") != "" || str(doc, "after") != content {
			t.Fatalf("wrong version identity, links or bytes: %v", doc)
		}
		return doc
	}
	second := write("original", "# Café\n\nSecond draft.\n")
	retried := write("original", "# Café\n\nSecond draft.\n")
	third := write(str(second, "id"), "# Café\n\nThird draft.\n")
	if str(second, "id") != str(retried, "id") || str(second, "createdAt") != str(retried, "createdAt") {
		t.Fatal("retry created another version")
	}
	for id, want := range map[string]string{"original": original, str(second, "id"): str(second, "after"), str(third, "id"): str(third, "after")} {
		value, err := c.Call(t.Context(), "artifact.get", Doc{"id": id})
		if err != nil || str(obj(value), "after") != want {
			t.Fatalf("cannot reopen %q: %v (%v)", id, value, err)
		}
	}
	summaries, err := c.Store.ArtifactSummaries()
	if err != nil || len(summaries) != 3 {
		t.Fatalf("unexpected artifact summaries: %v (%v)", summaries, err)
	}
	for _, summary := range summaries {
		if summary["after"] != nil || (str(summary, "id") != "original" && str(summary, "rootArtifactId") != "original") {
			t.Fatalf("incorrect summary: %v", summary)
		}
	}
	for _, invalid := range []string{original, "bad\x00text", strings.Repeat("ä", maxAssistantArtifactSize)} {
		if _, err := c.Call(t.Context(), "artifact.revise", Doc{"id": "original", "content": invalid}); err == nil {
			t.Fatal("accepted an invalid revision")
		}
	}
	storePath := c.Store.Path
	if err := c.Store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := store.Open(storePath)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if restored, err := reopened.Get("artifact", str(third, "id")); err != nil || str(restored, "rootArtifactId") != "original" || str(restored, "parentArtifactId") != str(second, "id") || str(restored, "after") != str(third, "after") {
		t.Fatalf("version did not survive a store reopen: %v (%v)", restored, err)
	}
	if restored, err := reopened.Get("artifact", "original"); err != nil || str(restored, "after") != original {
		t.Fatalf("earlier version did not survive a store reopen: %v (%v)", restored, err)
	}
}

func TestArtifactSaveAsUsesExactBytesAndNativeConsent(t *testing.T) {
	c := milestoneCore(t)
	stored := "\ufeff# Réponse\r\n\r\nPreserve my final line.\r\n"
	putMessageArtifactRecord(t, c, "artifact", Doc{
		"id": "stored", "name": "Réponse.md", "mediaType": "text/markdown; charset=utf-8", "after": stored,
	})
	dir := t.TempDir()
	selected := filepath.Join(dir, "selected.md")
	other := filepath.Join(dir, "other.md")
	path := selected
	chooseCount := 0
	c.SaveMarkdown.Choose = func(name string) (string, error) {
		chooseCount++
		if name != "Réponse.md" {
			t.Fatalf("wrong suggested name %q", name)
		}
		return path, nil
	}
	call := func(ctx context.Context) (Doc, error) {
		t.Helper()
		result, err := c.Call(ctx, "artifact.export", Doc{"id": "stored", "path": other, "content": "caller tries to replace the bytes", "replace": true})
		return obj(result), err
	}
	check := func(filename, want string) {
		t.Helper()
		data, err := os.ReadFile(filename)
		if err != nil || string(data) != want {
			t.Fatalf("unexpected file %q: %q (%v)", filename, data, err)
		}
	}
	value, err := call(t.Context())
	if err != nil || str(value, "path") != selected {
		t.Fatalf("wrong stored export receipt: %v (%v)", value, err)
	}
	check(selected, stored)
	if _, err := os.Stat(other); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("request-supplied destination was opened: %v", err)
	}
	path = ""
	value, err = call(t.Context())
	if err != nil || value["cancelled"] != true {
		t.Fatalf("cancelling destination selection: %v (%v)", value, err)
	}
	path = selected
	if err := os.WriteFile(path, []byte("Leave me alone"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := call(t.Context()); err == nil {
		t.Fatal("overwrote existing file without a confirmation provider")
	}
	check(selected, "Leave me alone")
	confirmed := false
	confirmCount := 0
	c.SaveMarkdown.ConfirmReplace = func(_ context.Context, path string) (bool, error) {
		confirmCount++
		if path != selected {
			t.Fatalf("wrong replacement prompt %q", path)
		}
		return confirmed, nil
	}
	value, err = call(t.Context())
	if err != nil || value["cancelled"] != true {
		t.Fatalf("declining replacement: %v (%v)", value, err)
	}
	check(selected, "Leave me alone")
	confirmed = true
	if _, err := call(t.Context()); err != nil {
		t.Fatal(err)
	}
	check(selected, stored)
	if chooseCount != 5 || confirmCount != 2 {
		t.Fatalf("unexpected dialog sequence: %d choices and %d confirmations", chooseCount, confirmCount)
	}
}

func TestArtifactSaveAsRejectsChangedDestinationAndUnsafeNames(t *testing.T) {
	c := milestoneCore(t)
	putMessageArtifactRecord(t, c, "artifact", Doc{"id": "stored", "mediaType": "text/markdown", "after": "# File"})
	dir := t.TempDir()
	filename := filepath.Join(dir, "existing.md")
	if err := os.WriteFile(filename, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	path := filename
	c.SaveMarkdown = ArtifactSaveDialog{
		Choose: func(_ string) (string, error) { return path, nil },
		ConfirmReplace: func(_ context.Context, _ string) (bool, error) {
			return true, os.WriteFile(filename, []byte("changed after selection"), 0600)
		},
	}
	for _, candidate := range []string{filename, filepath.Join(dir, "file.command"), "relative.md"} {
		path = candidate
		if _, err := c.Call(t.Context(), "artifact.export", Doc{"id": "stored"}); err == nil {
			t.Fatalf("accepted invalid destination %q", candidate)
		}
	}
	data, err := os.ReadFile(filename)
	if err != nil || string(data) != "changed after selection" {
		t.Fatalf("export overwrote a changed file: %q (%v)", data, err)
	}
	path = filepath.Join(dir, "link.md")
	if err := os.Symlink(filename, path); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Call(t.Context(), "artifact.export", Doc{"id": "stored"}); err == nil {
		t.Fatal("accepted a symlink destination")
	}
}
