package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A resource directory that is itself a symlink must be rejected like a
// symlinked resource file: the snapshot would otherwise store files reached
// through a link under names the package never contained.
func TestSkillsRejectSymlinkedResourceDirectory(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "SKILL.md")
	if err := os.WriteFile(file, []byte("---\nname: dir-link\ndescription: A test skill.\n---\nBody."), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "private"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "private", "notes.txt"), []byte("not a declared resource"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("private", filepath.Join(dir, "references")); err != nil {
		t.Fatal(err)
	}
	source, err := loadSkills([]string{file})
	if err == nil {
		t.Fatalf("symlinked resource directory was accepted: resources=%v", keysOf(source.entries["dir-link"].resources))
	}
	if !strings.Contains(err.Error(), "symlinks are not allowed: references") {
		t.Fatalf("rejected for an unrelated reason: %v", err)
	}
	if _, err := SnapshotSkill(file); err == nil || !strings.Contains(err.Error(), "symlinks are not allowed: references") {
		t.Fatalf("snapshot did not reject the symlinked resource directory: %v", err)
	}
}

func keysOf(m map[string][]byte) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
