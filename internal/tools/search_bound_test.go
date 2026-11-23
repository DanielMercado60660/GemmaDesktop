package tools

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Each match keeps up to 1000 characters and JSON escapes every quote, so 100
// matches in a JSON Lines file exceed the 128 KiB result bound. The search
// must then return fewer whole matches marked truncated, not a cut-off
// fragment that is no longer JSON and carries no matches in its data.
func TestSearchFilesOfQuoteDenseLinesStaysStructured(t *testing.T) {
	root := t.TempDir()
	line := strings.Repeat(`{"id":"needle","tag":"x"},`, 60)
	body := strings.Repeat(line+"\n", 100)
	if err := os.WriteFile(filepath.Join(root, "data.jsonl"), []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	m, err := New(root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	r, err := m.Execute(t.Context(), "search_files", map[string]any{"query": "needle", "limit": 100})
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Matches []struct {
			Path string `json:"path"`
			Line int    `json:"line"`
			Text string `json:"text"`
		} `json:"matches"`
		Truncated bool `json:"truncated"`
	}
	if err := json.Unmarshal([]byte(r.Content), &out); err != nil {
		t.Fatalf("result is not JSON (%d bytes): %v", len(r.Content), err)
	}
	if len(out.Matches) == 0 || len(out.Matches) >= 100 {
		t.Fatalf("got %d matches, want a non-empty shortened list", len(out.Matches))
	}
	if !out.Truncated {
		t.Fatal("shortened match list is not marked truncated")
	}
	for i, match := range out.Matches {
		if match.Line != i+1 || match.Text != line[:1000] {
			t.Fatalf("match %d is not a whole match: line %d, %d bytes", i, match.Line, len(match.Text))
		}
	}
	data, _ := r.Data.(map[string]any)
	if _, ok := data["matches"]; !ok {
		t.Fatalf("result data carries no matches: %v", r.Data)
	}
}
