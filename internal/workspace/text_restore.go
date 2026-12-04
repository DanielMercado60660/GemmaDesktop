package workspace

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// TextRestoreChange is a reviewed file transition. An empty hash means the
// file is absent, while an empty file has the SHA-256 hash of zero bytes.
type TextRestoreChange struct {
	Path        string
	CurrentHash string
	CurrentMode uint32
	TargetHash  string
	TargetMode  uint32
	TargetText  string
}

// RestoreTextChanges reuses the command publication journal for durable file
// rollback. Each path keeps its existing parent directories.
func RestoreTextChanges(ctx context.Context, root, identity, journalDir string, changes []TextRestoreChange) (Publication, error) {
	out := Publication{Status: "not_applied", Changes: []CommandChange{}, JournalPath: filepath.Join(journalDir, "journal.json")}
	if len(changes) == 0 || len(changes) > 64 {
		return out, errors.New("Choose between one and 64 verified file changes")
	}
	ctx, release, err := AcquireOperation(ctx, root)
	if err != nil {
		return out, err
	}
	defer release()
	w, err := Open(root)
	if err != nil {
		return out, err
	}
	defer w.Close()
	actual, err := w.RootIdentity()
	if err != nil || actual != identity {
		out.Status = "conflict"
		return out, errors.New("Restore workspace changed after review")
	}
	if err := os.MkdirAll(journalDir, 0700); err != nil {
		return out, err
	}
	j := commandJournal{Version: 1, Workspace: w.Path, WorkspaceIdentity: identity, Status: "prepared", Changes: []journalChange{}}
	seen := map[string]bool{}
	total := 0
	readCurrent := func(name string, hash string, mode uint32) (File, error) {
		if _, err := w.DirectoryPath(path.Dir(name)); err != nil {
			return File{}, fmt.Errorf("%s: parent directory is unavailable: %w", name, err)
		}
		file, err := w.Read(name)
		if errors.Is(err, os.ErrNotExist) && hash == "" {
			return File{}, nil
		}
		if err != nil || file.Hash != hash || file.Mode != mode {
			return File{}, fmt.Errorf("%s: %w", name, ErrConflict)
		}
		return file, nil
	}
	for i, change := range changes {
		name, err := Clean(change.Path, true)
		if err != nil || name != change.Path || name == "." || !CommandPathAllowed(name, nil) || seen[name] {
			return out, fmt.Errorf("Invalid or repeated restore path %q", change.Path)
		}
		seen[name] = true
		if change.CurrentMode > 0777 || change.TargetMode > 0777 || change.CurrentHash == change.TargetHash ||
			(change.TargetHash == "" && change.TargetText != "") ||
			(change.TargetHash != "" && (!utf8.ValidString(change.TargetText) || strings.ContainsRune(change.TargetText, 0) || len(change.TargetText) > MaxFileBytes || Hash([]byte(change.TargetText)) != change.TargetHash)) {
			return out, fmt.Errorf("Unverified restore evidence for %q", change.Path)
		}
		current, err := readCurrent(name, change.CurrentHash, change.CurrentMode)
		if err != nil {
			out.Status = "conflict"
			return out, err
		}
		total += len(current.Content) + len(change.TargetText)
		if total > 16<<20 {
			return out, errors.New("Restore text images exceed the 16 MiB journal limit")
		}
		entry := journalChange{
			CommandChange: CommandChange{Path: name, BeforeHash: current.Hash, AfterHash: change.TargetHash, Size: int64(len(change.TargetText)), Deleted: change.TargetHash == ""},
			BeforeMode:    current.Mode,
			AfterMode:     change.TargetMode,
			KeepParents:   true,
		}
		if current.Hash != "" {
			entry.BeforeFile = fmt.Sprintf("before-%04d", i)
			if err := writeJournalImage(journalDir, entry.BeforeFile, []byte(current.Content)); err != nil {
				return out, err
			}
		}
		if change.TargetHash != "" {
			entry.AfterFile = fmt.Sprintf("after-%04d", i)
			if err := writeJournalImage(journalDir, entry.AfterFile, []byte(change.TargetText)); err != nil {
				return out, err
			}
		}
		j.Changes = append(j.Changes, entry)
		out.Changes = append(out.Changes, entry.CommandChange)
	}
	checkCurrent := func(entry journalChange) error {
		_, err := readCurrent(entry.Path, entry.BeforeHash, entry.BeforeMode)
		return err
	}
	for _, change := range j.Changes {
		if err := checkCurrent(change); err != nil {
			out.Status = "conflict"
			return out, err
		}
	}
	if err := ctx.Err(); err != nil {
		return out, err
	}
	return commitCommandJournal(w, journalDir, j, out, checkCurrent)
}
