package tools

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// endLine is what the model continues from. When the 64 KiB content bound cuts
// a requested range short, endLine must name the last line actually returned,
// so reading on from endLine+1 reconstructs the file without a silent gap.
func TestReadFilePagingByEndLineSkipsNothingWhenContentIsBounded(t *testing.T) {
	root := t.TempDir()
	lines := make([]string, 300)
	for i := range lines {
		lines[i] = fmt.Sprintf("line %03d %s", i+1, strings.Repeat("x", 490))
	}
	want := strings.Join(lines, "\n")
	if err := os.WriteFile(filepath.Join(root, "wide.txt"), []byte(want), 0600); err != nil {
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
		r, err := m.Execute(t.Context(), "read_file", map[string]any{"path": "wide.txt", "startLine": start})
		if err != nil {
			t.Fatal(err)
		}
		data := r.Data.(map[string]any)
		content, end := data["content"].(string), data["endLine"].(int)
		if len(content) > 64<<10 {
			t.Fatalf("content bound exceeded: %d bytes", len(content))
		}
		if got := strings.Count(content, "\n") + 1; got != end-start+1 {
			t.Fatalf("startLine=%d endLine=%d claims %d lines but content holds %d (truncated=%v)", start, end, end-start+1, got, data["truncated"])
		}
		pages = append(pages, content)
		if data["truncated"] != true {
			break
		}
		start = end + 1
	}
	if got := strings.Join(pages, "\n"); got != want {
		t.Fatalf("paging by endLine lost content: got %d bytes in %d pages, want %d", len(got), len(pages), len(want))
	}
}
