package tools

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// JSON encoding expands <, > and & to six bytes each, so a range that fits
// the 64 KiB content bound can still overflow the 128 KiB result bound. The
// read must then return a shorter page, not a cut-off result with no hash or
// endLine to continue from.
func TestReadFileOfMarkupDenseTextStaysPageable(t *testing.T) {
	root := t.TempDir()
	lines := make([]string, 150)
	for i := range lines {
		lines[i] = strings.Repeat("<>", 200)
	}
	want := strings.Join(lines, "\n")
	if err := os.WriteFile(filepath.Join(root, "table.html"), []byte(want), 0600); err != nil {
		t.Fatal(err)
	}
	m, err := New(root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	var pages []string
	start := 1
	for range 20 {
		r, err := m.Execute(t.Context(), "read_file", map[string]any{"path": "table.html", "startLine": start})
		if err != nil {
			t.Fatal(err)
		}
		var page struct {
			Content   string `json:"content"`
			Hash      string `json:"hash"`
			EndLine   int    `json:"endLine"`
			Truncated bool   `json:"truncated"`
		}
		if err := json.Unmarshal([]byte(r.Content), &page); err != nil {
			t.Fatalf("startLine=%d: result of %d bytes is not JSON: %v", start, len(r.Content), err)
		}
		if page.Hash == "" || page.EndLine < start {
			t.Fatalf("startLine=%d: hash=%q endLine=%d", start, page.Hash, page.EndLine)
		}
		pages = append(pages, page.Content)
		if !page.Truncated {
			break
		}
		start = page.EndLine + 1
	}
	if got := strings.Join(pages, "\n"); got != want {
		t.Fatalf("pages rebuild %d bytes, file holds %d", len(got), len(want))
	}
}
