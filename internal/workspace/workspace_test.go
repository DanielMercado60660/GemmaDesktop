package workspace

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func openTest(t *testing.T) (*Workspace, string) {
	t.Helper()
	dir := t.TempDir()
	w, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { w.Close() })
	return w, dir
}
func TestPathBoundary(t *testing.T) {
	w, dir := openTest(t)
	outside := t.TempDir()
	os.WriteFile(filepath.Join(outside, "secret"), []byte("outside"), 0600)
	os.Symlink(outside, filepath.Join(dir, "link"))
	os.Symlink(filepath.Join(outside, "secret"), filepath.Join(dir, "filelink"))
	for _, p := range []string{"../secret", "a/../../secret", filepath.Join(outside, "secret"), "link/secret", "filelink", ".git/config", ".env", ".env.production", ".ssh/id_rsa"} {
		if _, err := w.Read(p); err == nil {
			t.Errorf("read accepted %q", p)
		}
		if _, err := w.Write(p, "changed", "missing"); err == nil {
			t.Errorf("write accepted %q", p)
		}
	}
	data, _ := os.ReadFile(filepath.Join(outside, "secret"))
	if string(data) != "outside" {
		t.Fatal("outside file changed")
	}
	if _, err := w.Write(".env.example", "DEMO=true", "missing"); err != nil {
		t.Fatal(err)
	}
}
func TestHashAndAtomicCreate(t *testing.T) {
	w, _ := openTest(t)
	a, err := w.Write("file.txt", "first", "missing")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = w.Write("file.txt", "bad", "missing"); !errors.Is(err, ErrConflict) {
		t.Fatalf("create existing: %v", err)
	}
	if _, err = w.Write("file.txt", "bad", "stale"); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale edit: %v", err)
	}
	b, err := w.Replace("file.txt", "first", "second", a.AfterHash)
	if err != nil || b.Before != "first" || b.After != "second" {
		t.Fatalf("replace: %+v %v", b, err)
	}
	if _, err = w.Replace("file.txt", "absent", "bad", b.AfterHash); err == nil {
		t.Fatal("ambiguous replacement accepted")
	}
}
func TestHardLinksAndBinary(t *testing.T) {
	w, dir := openTest(t)
	os.WriteFile(filepath.Join(dir, "original"), []byte("text"), 0600)
	os.Link(filepath.Join(dir, "original"), filepath.Join(dir, "linked"))
	if _, err := w.Read("linked"); err == nil {
		t.Fatal("hard link accepted")
	}
	os.WriteFile(filepath.Join(dir, "binary"), []byte{0, 1, 2}, 0600)
	if _, err := w.Read("binary"); err == nil {
		t.Fatal("binary accepted")
	}
}
func TestSearchLimitCancelAndProtectedPaths(t *testing.T) {
	w, dir := openTest(t)
	os.WriteFile(filepath.Join(dir, "text"), []byte(strings.Repeat("needle\n", 10)), 0600)
	os.WriteFile(filepath.Join(dir, ".env"), []byte("needle"), 0600)
	r, err := w.Search(context.Background(), "", "needle", false, 2)
	if err != nil || len(r.Matches) != 2 || !r.Truncated {
		t.Fatalf("search: %+v %v", r, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err = w.Search(ctx, "", "needle", false, 2); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel: %v", err)
	}
}
func TestMoveDeleteRevisionAndDestination(t *testing.T) {
	w, dir := openTest(t)
	a, _ := w.Write("a", "saved", "missing")
	w.Write("exists", "keep", "missing")
	if _, err := w.Move("a", "exists", a.AfterHash); err == nil {
		t.Fatal("overwrote destination")
	}
	if _, err := w.Delete("a", "stale"); !errors.Is(err, ErrConflict) {
		t.Fatalf("delete stale: %v", err)
	}
	if err := w.Mkdir("nested"); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Move("a", "nested/b", a.AfterHash); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "a")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("source remains")
	}
	d, err := w.Delete("nested/b", a.AfterHash)
	if err != nil || d.Before != "saved" {
		t.Fatalf("delete: %+v %v", d, err)
	}
}

func TestDirectoryBoundaryAndPythonSearch(t *testing.T) {
	w, root := openTest(t)
	outside := t.TempDir()
	os.MkdirAll(filepath.Join(root, "package", "tests"), 0700)
	os.Symlink(outside, filepath.Join(root, "escape"))
	os.Mkdir(filepath.Join(root, ".aws"), 0700)
	for _, p := range []string{"../outside", outside, "escape", "escape/nested", ".aws"} {
		if _, err := w.DirectoryPath(p); err == nil {
			t.Errorf("working directory accepted %q", p)
		}
	}
	got, err := w.DirectoryPath("package/tests")
	if err != nil || got != filepath.Join(w.Path, "package", "tests") {
		t.Fatalf("working directory %q %v", got, err)
	}
	os.MkdirAll(filepath.Join(root, ".venv", "lib"), 0700)
	os.WriteFile(filepath.Join(root, ".venv", "lib", "dependency.py"), []byte("needle"), 0600)
	os.WriteFile(filepath.Join(root, "package", "store.py"), []byte("needle"), 0600)
	r, err := w.Search(context.Background(), ".", "needle", false, 10)
	if err != nil || len(r.Matches) != 1 || r.Matches[0].Path != "package/store.py" {
		t.Fatalf("dependency search noise: %+v %v", r, err)
	}
}

func TestReplaceMismatchExplainsRecoveryWithoutUnescaping(t *testing.T) {
	w, _ := openTest(t)
	content := "first\nsecond\nrepeat repeat\n"
	f, err := w.Write("source.py", content, "missing")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = w.Replace("source.py", `first\nsecond`, "changed", f.AfterHash); err == nil || !strings.Contains(err.Error(), "was not found") || !strings.Contains(err.Error(), "JSON escape") {
		t.Fatalf("missing match diagnostic: %v", err)
	}
	if _, err = w.Replace("source.py", "repeat", "changed", f.AfterHash); err == nil || !strings.Contains(err.Error(), "matches 2 places in source.py") || !strings.Contains(err.Error(), "surrounding lines") {
		t.Fatalf("ambiguous match diagnostic: %v", err)
	}
	got, err := w.Read("source.py")
	if err != nil || got.Content != content || got.Hash != f.AfterHash {
		t.Fatal("mismatch mutated the file")
	}
}

// Write replaces a file through a new temporary sibling; creating that sibling
// is subject to the process umask, so the reviewed file's mode must be reapplied.
func TestWritePreservesModeBeyondUmask(t *testing.T) {
	old := syscall.Umask(022)
	defer syscall.Umask(old)
	w, dir := openTest(t)
	for _, mode := range []os.FileMode{0664, 0775, 0600} {
		p := filepath.Join(dir, "shared.sh")
		os.Remove(p)
		if err := os.WriteFile(p, []byte("echo 1\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(p, mode); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write("shared.sh", "echo 2\n", Hash([]byte("echo 1\n"))); err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != mode {
			t.Fatalf("mode %o became %o after edit", mode, info.Mode().Perm())
		}
		if b, err := os.ReadFile(p); err != nil || string(b) != "echo 2\n" {
			t.Fatalf("%q %v", b, err)
		}
	}
}

func TestSearchGitignoreGlobAndDeterministicOrder(t *testing.T) {
	w, root := openTest(t)
	if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte("# comment\nignored_dir/\n*.log\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "ignored_dir"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "src"), 0700); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(root, "ignored_dir", "secret.go"), []byte("needle\n"), 0600)
	_ = os.WriteFile(filepath.Join(root, "app.log"), []byte("needle\n"), 0600)
	_ = os.WriteFile(filepath.Join(root, "src", "b.go"), []byte("needle B\n"), 0600)
	_ = os.WriteFile(filepath.Join(root, "src", "a.go"), []byte("needle A\n"), 0600)
	_ = os.WriteFile(filepath.Join(root, "src", "notes.md"), []byte("needle md\n"), 0600)

	res, err := w.SearchWithOptions(t.Context(), ".", SearchOptions{Query: "needle", Glob: "*.go", Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Matches) != 2 || res.Matches[0].Path != "src/a.go" || res.Matches[1].Path != "src/b.go" {
		t.Fatalf("unexpected matches: %+v", res)
	}
}

func BenchmarkWorkspaceSearch(b *testing.B) {
	dir := b.TempDir()
	for d := 0; d < 20; d++ {
		sub := filepath.Join(dir, fmt.Sprintf("pkg%02d", d))
		if err := os.MkdirAll(sub, 0700); err != nil {
			b.Fatal(err)
		}
		for f := 0; f < 25; f++ {
			body := strings.Repeat("func placeholder() int { return 42 }\n", 80)
			if d == 19 && f == 24 {
				body += "func targetNeedle() int { return 1 }\n"
			}
			if err := os.WriteFile(filepath.Join(sub, fmt.Sprintf("file%02d.go", f)), []byte(body), 0600); err != nil {
				b.Fatal(err)
			}
		}
	}
	w, err := Open(dir)
	if err != nil {
		b.Fatal(err)
	}
	defer w.Close()
	b.ReportAllocs()
	for b.Loop() {
		res, err := w.SearchWithOptions(b.Context(), ".", SearchOptions{Query: "targetNeedle", Glob: "*.go", Limit: 10})
		if err != nil || len(res.Matches) != 1 {
			b.Fatalf("search failed: %+v err=%v", res, err)
		}
	}
}
