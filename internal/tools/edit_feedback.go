package tools

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"gemmadesktop.local/app/internal/workspace"
)

// Only a successful edit from this conversation at this exact revision can
// be replayed as already applied. Finding newText somewhere in a file is not
// evidence that an earlier edit succeeded.
type completedEdit struct {
	hunksHash, afterHash string
}

func hashEditHunks(hunks []workspace.EditHunk) string {
	h := sha256.New()
	for i, hunk := range hunks {
		fmt.Fprintf(h, "%d:%d:%s:%d:%s\n", i, len(hunk.OldText), hunk.OldText, len(hunk.NewText), hunk.NewText)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func parseEditHunks(args map[string]any) ([]workspace.EditHunk, error) {
	_, hasEdits := args["edits"]
	_, hasOld := args["oldText"]
	_, hasNew := args["newText"]
	if hasEdits && (hasOld || hasNew) {
		return nil, errors.New("supply either oldText/newText or edits[], not both")
	}
	if !hasEdits {
		if !hasOld || !hasNew {
			return nil, errors.New("edit_file requires either oldText and newText, or edits[]")
		}
		oldText, _ := args["oldText"].(string)
		newText, _ := args["newText"].(string)
		return []workspace.EditHunk{{OldText: oldText, NewText: newText}}, nil
	}
	raw, ok := args["edits"].([]any)
	if !ok || len(raw) == 0 || len(raw) > 32 {
		return nil, errors.New("edits must contain between 1 and 32 replacements")
	}
	hunks := make([]workspace.EditHunk, 0, len(raw))
	for _, item := range raw {
		obj, ok := item.(map[string]any)
		if !ok {
			return nil, errors.New("each edit item must be an object with oldText and newText")
		}
		oldText, okOld := obj["oldText"].(string)
		newText, okNew := obj["newText"].(string)
		if !okOld || !okNew {
			return nil, errors.New("each edit item requires string oldText and newText")
		}
		hunks = append(hunks, workspace.EditHunk{OldText: oldText, NewText: newText})
	}
	return hunks, nil
}

func (m *Manager) existingDirectoryResult(path string) (Result, bool) {
	clean, err := workspace.Clean(path, true)
	if err != nil {
		return Result{}, false
	}
	if _, err = m.workspace.DirectoryPath(clean); err != nil {
		return Result{}, false
	}
	return encode(map[string]any{"path": clean, "created": false, "exists": true, "message": "Directory already exists; no change was made."}), true
}

func (m *Manager) rememberEdit(scope, path string, hunks []workspace.EditHunk, afterHash string) {
	m.revisionMu.Lock()
	defer m.revisionMu.Unlock()
	if m.completedEdits == nil {
		m.completedEdits = map[revisionKey]completedEdit{}
	}
	m.completedEdits[revisionKey{scope: scope, path: path}] = completedEdit{hunksHash: hashEditHunks(hunks), afterHash: afterHash}
}

func (m *Manager) completedEditResult(scope, path string, hunks []workspace.EditHunk, expectedHash string) (Result, bool) {
	clean, err := workspace.Clean(path, true)
	if err != nil {
		return Result{}, false
	}
	m.revisionMu.Lock()
	prior, ok := m.completedEdits[revisionKey{scope: scope, path: clean}]
	m.revisionMu.Unlock()
	if !ok || prior.hunksHash != hashEditHunks(hunks) || prior.afterHash != expectedHash {
		return Result{}, false
	}
	current, err := m.workspace.Read(clean)
	if err != nil || current.Hash != prior.afterHash {
		return Result{}, false
	}
	return encode(map[string]any{"path": clean, "applied": true, "alreadyApplied": true, "replacements": 0, "beforeHash": current.Hash, "afterHash": current.Hash, "message": "Edit already applied successfully at this revision; no additional change was made."}), true
}

func appliedChangeData(name string, change workspace.Change, revisionNote string, replacements int) map[string]any {
	message := "File written successfully."
	if name == "edit_file" {
		message = "Edit applied successfully."
	}
	data := map[string]any{"path": change.Path, "beforeHash": change.BeforeHash, "afterHash": change.AfterHash, "created": change.Created, "applied": true, "message": message}
	if name == "edit_file" {
		data["replacements"] = replacements
		data["diffPreview"] = editDiffPreview(change.Before, change.After)
	}
	if revisionNote != "" {
		data["revisionNote"] = message + " " + revisionNote
	}
	return data
}

// A bounded preview, not a complete patch: show the changed region after
// trimming shared prefix/suffix lines. The artifact keeps the full before/after.
func editDiffPreview(before, after string) string {
	a, b := strings.Split(before, "\n"), strings.Split(after, "\n")
	start := 0
	for start < len(a) && start < len(b) && a[start] == b[start] {
		start++
	}
	endA, endB := len(a), len(b)
	for endA > start && endB > start && a[endA-1] == b[endB-1] {
		endA--
		endB--
	}
	if start == endA && start == endB {
		return "No text difference."
	}
	lines := []string{fmt.Sprintf("@@ -%d,%d +%d,%d @@ (preview)", start+1, endA-start, start+1, endB-start)}
	appendLines := func(prefix string, changed []string) {
		for _, line := range changed[:min(len(changed), 8)] {
			lines = append(lines, prefix+clip(line, 160))
		}
		if len(changed) > 8 {
			lines = append(lines, fmt.Sprintf("… %d more %s lines; see the full change artifact", len(changed)-8, prefix))
		}
	}
	appendLines("-", a[start:endA])
	appendLines("+", b[start:endB])
	return strings.Join(lines, "\n")
}
