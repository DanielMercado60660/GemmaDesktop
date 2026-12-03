package tools

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOutlineFileExtractsSymbolsAndServesRevisionForEdit(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		"sample.go": `package sample

type Config struct {
	Port int
}

type Runner interface {
	Run() error
}

func (c *Config) Validate() error {
	return nil
}

func Start() {
	_ = Config{Port: 1}
}
`,
		"app.ts": `export interface State {
  count: number;
}
export function increment(n: number): number {
  return n + 1;
}
export const double = (n: number) => n * 2;
`,
		"mod.py": `class Worker:
    def run(self):
        return 1

async def helper():
    return 2
`,
		"README.md": `# Title
## Usage
Details
`,
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	m, err := New(root, Options{
		ArtifactDir: t.TempDir(),
		Approve:     func(context.Context, Approval) error { return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()

	res, err := m.Execute(t.Context(), "outline_file", map[string]any{"path": "sample.go"})
	if err != nil {
		t.Fatal(err)
	}
	data := res.Data.(map[string]any)
	if data["language"] != "go" || data["hash"] == "" {
		t.Fatalf("unexpected go outline header: %+v", data)
	}
	syms := data["symbols"].([]OutlineSymbol)
	if len(syms) < 4 {
		t.Fatalf("expected >=4 Go symbols, got %+v", syms)
	}
	foundMethod := false
	for _, s := range syms {
		if s.Kind == "method" && s.Name == "(*Config).Validate" && s.StartLine > 0 && s.EndLine >= s.StartLine {
			foundMethod = true
		}
	}
	if !foundMethod {
		t.Fatalf("missing Go method in outline: %+v", syms)
	}

	// outline_file serves the revision so a follow-up edit_file can omit expectedHash.
	if _, err := m.Execute(t.Context(), "edit_file", map[string]any{
		"path":    "sample.go",
		"oldText": "Port: 1",
		"newText": "Port: 8080",
	}); err != nil {
		t.Fatalf("edit_file after outline_file failed: %v", err)
	}

	for _, tc := range []struct {
		path string
		lang string
		want string
	}{
		{"app.ts", "typescript", "increment"},
		{"mod.py", "python", "Worker"},
		{"README.md", "markdown", "Usage"},
	} {
		r, err := m.Execute(t.Context(), "outline_file", map[string]any{"path": tc.path})
		if err != nil {
			t.Fatalf("%s: %v", tc.path, err)
		}
		d := r.Data.(map[string]any)
		if d["language"] != tc.lang || !strings.Contains(r.Content, tc.want) {
			t.Fatalf("%s outline mismatch: %s", tc.path, r.Content)
		}
	}
}
