package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestTextRestoreJournalRollsBackAndSurvivesRestart(t *testing.T) {
	root, journal := t.TempDir(), t.TempDir()
	ws, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	identity, err := ws.RootIdentity()
	if err != nil {
		t.Fatal(err)
	}
	j := commandJournal{Version: 1, Workspace: ws.Path, WorkspaceIdentity: identity}
	for _, name := range []string{"first.md", "second.md"} {
		before, after := "previous", "restored"
		if err := os.WriteFile(filepath.Join(root, name), []byte(before), 0640); err != nil {
			t.Fatal(err)
		}
		entry := journalChange{CommandChange: CommandChange{Path: name, BeforeHash: Hash([]byte(before)), AfterHash: Hash([]byte(after))}, BeforeMode: 0640, AfterMode: 0640, BeforeFile: name + ".before", AfterFile: name + ".after", KeepParents: true}
		for file, content := range map[string]string{entry.BeforeFile: before, entry.AfterFile: after} {
			if err := writeJournalImage(journal, file, []byte(content)); err != nil {
				t.Fatal(err)
			}
		}
		j.Changes = append(j.Changes, entry)
	}
	failure := errors.New("controlled failure on second file")
	result, err := commitCommandJournal(ws, journal, j, Publication{}, func(change journalChange) error {
		if change.Path == "second.md" {
			return failure
		}
		return nil
	})
	if !errors.Is(err, failure) || result.Status != "rolled_back" {
		t.Fatalf("partial publication did not roll back: %+v (%v)", result, err)
	}
	check := func(want string) {
		t.Helper()
		got, err := os.ReadFile(filepath.Join(root, "first.md"))
		if err != nil || string(got) != want {
			t.Fatalf("first file: got %q (%v), want %q", got, err, want)
		}
	}
	check("previous")
	// Simulate a stop between changing a file and recording its progress.
	j.Status = "applying"
	if err := saveCommandJournal(journal, j); err != nil {
		t.Fatal(err)
	}
	if err := applyJournalChange(ws, journal, j.Changes[0], false); err != nil {
		t.Fatal(err)
	}
	check("restored")
	journalFile := filepath.Join(journal, "journal.json")
	if _, err := RecoverCommandJournal(t.Context(), journalFile, t.TempDir()); err == nil {
		t.Fatal("recovery accepted a different workspace")
	}
	check("restored")
	result, err = RecoverCommandJournal(t.Context(), journalFile, root)
	if err != nil || result.Status != "rolled_back" {
		t.Fatalf("restart recovery failed: %+v (%v)", result, err)
	}
	check("previous")
}
