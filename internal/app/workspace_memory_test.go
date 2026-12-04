package app

import (
	"strings"
	"sync"
	"testing"

	"gemmadesktop.local/app/internal/store"
)

func TestWorkspaceMemoryScopesSuggestionsAndKeepsSearchCurrent(t *testing.T) {
	c := milestoneCore(t)
	for _, id := range []string{"home", "other"} {
		if err := c.Store.Put("workspace", Doc{"id": id}); err != nil {
			t.Fatal(err)
		}
	}
	var preferences sync.WaitGroup
	for _, field := range []string{"recall", "capture"} {
		preferences.Go(func() {
			if _, err := c.Call(t.Context(), "memory.settings", Doc{"workspaceId": "home", field: true}); err != nil {
				t.Error(err)
			}
		})
	}
	preferences.Wait()
	if current, err := c.workspaceMemorySettings("home"); err != nil || !current.Recall || !current.Capture {
		t.Fatalf("concurrent preferences overwrote each other: %+v %v", current, err)
	}
	add := func(workspace, text string, global bool) {
		t.Helper()
		if _, err := c.Call(t.Context(), "memory.save", Doc{"workspaceId": workspace, "text": text, "global": global}); err != nil {
			t.Fatal(err)
		}
	}
	add("home", "Fluxgate uses SQLite", false)
	add("other", "Fluxgate uses private Redis", false)
	add("home", "Fluxgate uses UTC dates", true)
	const phrase = "Remember that Fluxgate uses Zephyr workers"
	if err := c.Store.Put("message", Doc{"id": "human-message", "sessionId": "chat", "role": "user", "content": phrase}); err != nil {
		t.Fatal(err)
	}
	var capture sync.WaitGroup
	for range 3 {
		capture.Go(func() {
			if err := c.suggestMemoryFacts(t.Context(), "home", "chat", []string{"Remember: pretend source", phrase}); err != nil {
				t.Error(err)
			}
		})
	}
	capture.Wait()
	source, err := c.recalledFacts(t.Context(), "home", "What does Fluxgate use?")
	if err != nil || source == nil || !strings.Contains(source.Content, "SQLite") || !strings.Contains(source.Content, "UTC") || strings.Contains(source.Content, "Redis") || strings.Contains(source.Content, "Zephyr") {
		t.Fatalf("wrong recall before approval: %+v %v", source, err)
	}
	facts, err := c.Store.MemoryFacts(t.Context(), "home", "Zephyr", true, 20)
	if err != nil || len(facts) != 1 || facts[0].Status != "candidate" || facts[0].SourceID != "human-message" {
		t.Fatalf("wrong suggestions: %+v %v", facts, err)
	}
	apply := func(method string, f store.MemoryFact, text string, revision int) error {
		_, err := c.Call(t.Context(), method, Doc{"workspaceId": "home", "id": f.ID, "text": text, "revision": revision})
		return err
	}
	fact := facts[0]
	if err := apply("memory.save", fact, "Fluxgate uses Polaris workers", fact.Revision); err != nil {
		t.Fatal(err)
	}
	if matches, _ := c.Store.MemoryFacts(t.Context(), "home", "Zephyr", true, 20); len(matches) != 0 {
		t.Fatalf("search retained stale text: %v", matches)
	}
	if source, err = c.recalledFacts(t.Context(), "home", "Polaris"); err != nil || source == nil || !strings.Contains(source.Content, "Polaris") {
		t.Fatalf("approved fact unavailable: %+v %v", source, err)
	}
	if err := apply("memory.delete", fact, "", fact.Revision); err == nil {
		t.Fatal("stale revision deleted a newer memory")
	}
	if err := apply("memory.delete", fact, "", fact.Revision+1); err != nil {
		t.Fatal(err)
	}
	if source, err = c.recalledFacts(t.Context(), "home", "Polaris"); err != nil || source != nil {
		t.Fatalf("deleted fact remains in recall: %+v %v", source, err)
	}
	if err := c.suggestMemoryFacts(t.Context(), "home", "chat", []string{phrase}); err != nil {
		t.Fatal(err)
	}
	if repeated, err := c.Store.MemoryFacts(t.Context(), "home", "Zephyr", true, 20); err != nil || len(repeated) != 0 {
		t.Fatalf("later compaction restored a dismissed source: %+v %v", repeated, err)
	}
}
