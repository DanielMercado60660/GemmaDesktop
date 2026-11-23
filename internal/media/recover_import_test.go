package media

import (
	"os"
	"path/filepath"
	"testing"

	"gemmadesktop.local/app/internal/store"
)

// A process killed mid-import never runs the import worker's deferred cleanup.
// The clip is then marked interrupted, can never be opened or indexed (it has
// no validated duration), and nothing else removes its private copy.
func TestRecoveryRemovesInterruptedImportCopy(t *testing.T) {
	root, workspace := t.TempDir(), t.TempDir()
	m := testManager(t, root, workspace, nil, nil)
	seed := func(clip Clip, kind string) string {
		t.Helper()
		j := newJob("workspace", clip.ID, kind)
		j.Status = "running"
		if e := m.saveClip(clip); e != nil {
			t.Fatal(e)
		}
		if e := m.saveJob(j); e != nil {
			t.Fatal(e)
		}
		dir := filepath.Join(m.root, "assets", clip.ID)
		if e := os.MkdirAll(dir, 0700); e != nil {
			t.Fatal(e)
		}
		if e := os.WriteFile(filepath.Join(dir, "source.mp4"), []byte("copy"), 0400); e != nil {
			t.Fatal(e)
		}
		return dir
	}
	// Copied but never validated: killed during probing.
	orphan := seed(Clip{ID: store.ID(), WorkspaceID: "workspace", Name: "a.mp4", SHA256: "aa", Bytes: 4, Status: "importing", CreatedAt: store.Now()}, "import")
	// Validated clip whose index job was interrupted: its copy must survive.
	kept := seed(Clip{ID: store.ID(), WorkspaceID: "workspace", Name: "b.mp4", SHA256: "bb", Bytes: 4, DurationSeconds: 3, Status: "indexing", CreatedAt: store.Now()}, "index")
	m.Close()
	testManager(t, root, workspace, nil, nil)
	if _, e := os.Stat(orphan); !os.IsNotExist(e) {
		t.Fatalf("interrupted import left its unusable private copy on disk: %v", e)
	}
	if _, e := os.Stat(filepath.Join(kept, "source.mp4")); e != nil {
		t.Fatalf("recovery removed a validated clip's copy: %v", e)
	}
}
