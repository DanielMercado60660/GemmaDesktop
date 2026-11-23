package workspace

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestProtectedPublicationRejectsAllChangesBeforeApplying(t *testing.T) {
	root, snapshot, journal, base := commandFixture(t)
	if err := os.WriteFile(filepath.Join(snapshot, "input.txt"), []byte("rewritten protected input"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(snapshot, "legitimate.txt"), []byte("repair"), 0644); err != nil {
		t.Fatal(err)
	}
	r, err := PublishCommand(t.Context(), root, snapshot, journal, base, DefaultPrivatePaths, []string{"input.txt"})
	if err == nil || r.Status != "discarded_task_protection" {
		t.Fatalf("%+v %v", r, err)
	}
	if _, err = os.Stat(filepath.Join(root, "legitimate.txt")); !os.IsNotExist(err) {
		t.Fatal("partial publication despite protected change")
	}
	b, err := os.ReadFile(filepath.Join(root, "input.txt"))
	if err != nil || string(b) != "original\n" {
		t.Fatalf("protected original changed: %q %v", b, err)
	}
}

func TestProtectedPathsIncludeCaseAndAncestorMutations(t *testing.T) {
	for _, p := range []string{"tests", "tests/public.py", "TESTS/PUBLIC.PY"} {
		if !TaskProtected(p, []string{"tests/public.py"}) {
			t.Fatal(p)
		}
	}
	if TaskProtected("tests/new.py", []string{"tests/public.py"}) {
		t.Fatal("new test blocked")
	}
	for _, paths := range [][]string{{"../escape"}, {"/absolute"}, {"."}} {
		if ValidateProtectedPaths(paths) == nil {
			t.Fatal(paths)
		}
	}
}

// The snapshot copy creates every directory 0755, so a workspace directory
// with any other mode differs from its copy before the command has run.
func TestProtectedPublicationIgnoresUncopiedDirectoryMode(t *testing.T) {
	defer syscall.Umask(syscall.Umask(022))
	root, snapshot, journal := t.TempDir(), t.TempDir(), filepath.Join(t.TempDir(), "journal")
	if err := os.Mkdir(filepath.Join(root, "tests"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "tests", "public.py"), []byte("assert True\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "main.py"), []byte("print(1)\n"), 0644); err != nil {
		t.Fatal(err)
	}
	base, err := ScanCommandTree(t.Context(), root, snapshot, DefaultPrivatePaths)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(snapshot, "main.py"), []byte("print(2)\n"), 0644); err != nil {
		t.Fatal(err)
	}
	r, err := PublishCommand(t.Context(), root, snapshot, journal, base, DefaultPrivatePaths, []string{"tests/public.py"})
	if err != nil || r.Status != "applied" || len(r.Changes) != 1 || r.Changes[0].Path != "main.py" {
		t.Fatalf("unprotected edit beside an untouched protected file: %+v %v", r, err)
	}
	b, err := os.ReadFile(filepath.Join(root, "main.py"))
	if err != nil || string(b) != "print(2)\n" {
		t.Fatalf("%q %v", b, err)
	}
}

func TestProtectedPublicationRejectsAncestorReplacedByFile(t *testing.T) {
	root, snapshot, journal := t.TempDir(), t.TempDir(), filepath.Join(t.TempDir(), "journal")
	if err := os.Mkdir(filepath.Join(root, "tests"), 0755); err != nil {
		t.Fatal(err)
	}
	base, err := ScanCommandTree(t.Context(), root, snapshot, DefaultPrivatePaths)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(filepath.Join(snapshot, "tests")); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(snapshot, "tests"), []byte("shadow"), 0644); err != nil {
		t.Fatal(err)
	}
	r, err := PublishCommand(t.Context(), root, snapshot, journal, base, DefaultPrivatePaths, []string{"tests/public.py"})
	if err == nil || r.Status != "discarded_task_protection" {
		t.Fatalf("%+v %v", r, err)
	}
	if info, err := os.Stat(filepath.Join(root, "tests")); err != nil || !info.IsDir() {
		t.Fatalf("protected ancestor directory replaced: %v", err)
	}
}

func TestProtectedPublicationRejectsAncestorCreatedAsFile(t *testing.T) {
	root, snapshot, journal, base := commandFixture(t)
	if err := os.WriteFile(filepath.Join(snapshot, "tests"), []byte("shadow"), 0644); err != nil {
		t.Fatal(err)
	}
	r, err := PublishCommand(t.Context(), root, snapshot, journal, base, DefaultPrivatePaths, []string{"tests/public.py"})
	if err == nil || r.Status != "discarded_task_protection" {
		t.Fatalf("%+v %v", r, err)
	}
	if _, err = os.Stat(filepath.Join(root, "tests")); !os.IsNotExist(err) {
		t.Fatal("protected ancestor published")
	}
}
