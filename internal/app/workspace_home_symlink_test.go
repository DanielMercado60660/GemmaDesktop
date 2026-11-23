package app

import (
	"os"
	"path/filepath"
	"testing"

	"gemmadesktop.local/app/internal/store"
)

// The workspace path is resolved through symlinks before the home-directory
// guard runs, so the guard must compare against the resolved home as well.
func TestAddWorkspaceRejectsHomeReachedThroughSymlink(t *testing.T) {
	home := filepath.Join(t.TempDir(), "home")
	if err := os.MkdirAll(filepath.Join(home, "project"), 0700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "homelink")
	if err := os.Symlink(home, link); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", link)
	if got, err := os.UserHomeDir(); err != nil || got != link {
		t.Fatalf("test setup: home = %q, %v", got, err)
	}
	s, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	c := &Core{Store: s}
	if d, err := c.addWorkspace(Doc{"path": link}); err == nil {
		t.Fatalf("home directory behind a symlinked $HOME was accepted as a workspace: %v", d)
	}
	list, err := s.List("workspace")
	if err != nil || len(list) != 0 {
		t.Fatalf("home directory was recorded as a workspace: %v %v", list, err)
	}
	if _, err := c.addWorkspace(Doc{"path": filepath.Join(link, "project")}); err != nil {
		t.Fatalf("project folder under the home directory was rejected: %v", err)
	}
}
