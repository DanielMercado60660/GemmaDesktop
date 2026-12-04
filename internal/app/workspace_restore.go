package app

import (
	"context"
	"encoding/hex"
	"errors"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"gemmadesktop.local/app/internal/store"
	"gemmadesktop.local/app/internal/workspace"
)

const workspaceRestorePrefix = "restore:"

type restoreScope struct {
	branchID, parentID, workspaceID, root string
	boundary                              time.Time
}

type restoreFile struct {
	Path         string `json:"path"`
	Action       string `json:"action"`
	CurrentHash  string `json:"currentHash"`
	ExpectedHash string `json:"expectedHash"`
	TargetHash   string `json:"targetHash"`
	CurrentMode  uint32 `json:"currentMode"`
	TargetMode   uint32 `json:"targetMode"`
	Conflict     string `json:"conflict,omitempty"`
}

type restoreNotice struct {
	Tool   string   `json:"tool"`
	Paths  []string `json:"paths"`
	Reason string   `json:"reason"`
}

type restorePlan struct {
	rootIdentity string
	SessionID    string          `json:"sessionId"`
	WorkspaceID  string          `json:"workspaceId"`
	Revision     string          `json:"revision"`
	Files        []restoreFile   `json:"files"`
	Unsupported  []restoreNotice `json:"unsupported"`
	CanApply     bool            `json:"canApply"`
	Recovery     Doc             `json:"recovery,omitempty"`
}

type restoreEffect struct {
	name, before, beforeHash, afterHash string
	beforeMode                          *uint32
}

func (c *Core) restoreCall(ctx context.Context, method string, p Doc) (any, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(c.Context(), cancel)
	defer stop()
	branchID, err := required(p, "sessionId")
	if err != nil {
		return nil, err
	}
	scope, err := c.scopeWorkspaceRestore(branchID)
	if err != nil {
		return nil, err
	}
	switch method {
	case "restore.preview":
		if c.workspaceBusy(scope.workspaceID) {
			return nil, errors.New("Wait for the workspace operation to finish")
		}
		plan, _, err := c.previewWorkspaceRestore(ctx, scope)
		return plan, err
	case "restore.apply", "restore.recover":
		if p["confirmed"] != true {
			return nil, errors.New("Confirm the reviewed file operation first")
		}
	default:
		return nil, errors.New("Unknown workspace restore action")
	}
	// Reserve the same workspace admission slot used by runs and editor writes.
	release, err := c.reserveWorkspaceRestore(scope.workspaceID, branchID)
	if err != nil {
		return nil, err
	}
	defer release()
	scope, err = c.scopeWorkspaceRestore(branchID)
	if err != nil {
		return nil, err
	}
	if method == "restore.recover" {
		pending, err := c.pendingWorkspaceRestore(scope.workspaceID)
		if err != nil {
			return nil, err
		}
		if pending == nil || str(pending, "sessionId") != branchID || str(pending, "id") != str(p, "id") {
			return nil, errors.New("The interrupted restore no longer matches this conversation")
		}
		return c.recoverWorkspaceRestore(ctx, pending)
	}
	if c.Settings()["mode"] == "read-only" {
		return nil, errors.New("Workspace is in read-only mode")
	}
	revision, err := required(p, "revision")
	if err != nil {
		return nil, err
	}
	ctx, unlock, err := workspace.AcquireOperation(ctx, scope.root)
	if err != nil {
		return nil, err
	}
	defer unlock()
	plan, changes, err := c.previewWorkspaceRestore(ctx, scope)
	if err != nil {
		return nil, err
	}
	if plan.Revision != revision || !plan.CanApply {
		return nil, errors.New("Restore preview changed or has conflicts. Refresh it before applying")
	}
	id := store.ID()
	receipt := Doc{"id": id, "workspaceId": scope.workspaceID, "sessionId": scope.branchID, "root": scope.root, "status": "applying", "revision": revision, "createdAt": store.Now(), "files": plan.Files}
	if err := c.Store.CreateOnce("workspace_restore", id, receipt); err != nil {
		return nil, err
	}
	result, applyErr := workspace.RestoreTextChanges(ctx, scope.root, plan.rootIdentity, c.workspaceRestoreDir(id), changes)
	return c.finishWorkspaceRestore(receipt, result.Status, applyErr)
}

func (c *Core) scopeWorkspaceRestore(branchID string) (restoreScope, error) {
	var scope restoreScope
	branch, err := c.Store.Get("session", branchID)
	if err != nil {
		return scope, err
	}
	parentID, pointID := str(branch, "parentSessionId"), str(branch, "parentRunId")
	if parentID == "" || pointID == "" {
		return scope, errors.New("Choose a branch from an original completed run")
	}
	selected, err := c.Store.Get("run", pointID)
	if err != nil {
		return scope, err
	}
	workspaceID := str(branch, "workspaceId")
	boundary, err := time.Parse(time.RFC3339Nano, str(selected, "finishedAt"))
	if err != nil || str(selected, "status") != "completed" || selected["incomplete"] == true || str(selected, "sessionId") != parentID || str(selected, "workspaceId") != workspaceID {
		return scope, errors.New("This branch point has no verified run boundary")
	}
	w, err := c.Store.Get("workspace", workspaceID)
	if err != nil {
		return scope, err
	}
	return restoreScope{branchID: branchID, parentID: parentID, workspaceID: workspaceID, root: str(w, "path"), boundary: boundary}, nil
}

func (c *Core) reserveWorkspaceRestore(workspaceID, branchID string) (func(), error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.Context().Err() != nil || c.workspaceRuns[workspaceID] != "" {
		return nil, errors.New("Wait for active workspace work before restoring files")
	}
	if c.workspaceRuns == nil {
		c.workspaceRuns = map[string]string{}
	}
	c.workspaceRuns[workspaceID] = workspaceRestorePrefix + branchID
	c.wg.Add(1)
	return func() {
		c.mu.Lock()
		delete(c.workspaceRuns, workspaceID)
		c.mu.Unlock()
		c.wg.Done()
	}, nil
}

func (c *Core) previewWorkspaceRestore(ctx context.Context, scope restoreScope) (restorePlan, []workspace.TextRestoreChange, error) {
	plan := restorePlan{SessionID: scope.branchID, WorkspaceID: scope.workspaceID, Files: []restoreFile{}, Unsupported: []restoreNotice{}}
	pending, err := c.pendingWorkspaceRestore(scope.workspaceID)
	if err != nil {
		return plan, nil, err
	}
	if pending != nil {
		plan.Recovery = pending
		return plan, nil, nil
	}
	ctx, release, err := workspace.AcquireOperation(ctx, scope.root)
	if err != nil {
		return plan, nil, err
	}
	defer release()
	w, err := workspace.Open(scope.root)
	if err != nil {
		return plan, nil, err
	}
	defer w.Close()
	identity, err := w.RootIdentity()
	if err != nil {
		return plan, nil, err
	}
	plan.rootIdentity = identity
	effects, notices, err := c.restoreEffects(ctx, scope)
	if err != nil {
		return plan, nil, err
	}
	plan.Unsupported = notices
	blocked := map[string]string{}
	for _, notice := range notices {
		if len(notice.Paths) == 0 {
			blocked[""] = "An unverified workspace-wide effect happened after this turn."
		}
		for _, name := range notice.Paths {
			blocked[name] = "An excluded operation affected this path."
		}
	}
	chains := map[string]restoreEffect{}
	for _, effect := range effects {
		chain, exists := chains[effect.name]
		if !exists {
			chains[effect.name] = effect
			continue
		}
		if chain.afterHash != effect.beforeHash {
			blocked[effect.name] = "The recorded changes do not form an unbroken revision history."
		}
		chain.afterHash = effect.afterHash
		chains[effect.name] = chain
	}
	if len(chains) > 64 {
		return plan, nil, errors.New("Choose a newer branch point with at most 64 changed files")
	}
	names := make([]string, 0, len(chains))
	for name := range chains {
		names = append(names, name)
	}
	sort.Strings(names)
	changes := []workspace.TextRestoreChange{}
	hasConflict := false
	for _, name := range names {
		chain := chains[name]
		f := restoreFile{Path: name, ExpectedHash: chain.afterHash, TargetHash: chain.beforeHash, Conflict: blocked[name]}
		if f.Conflict == "" {
			for parent := path.Dir(name); parent != "."; parent = path.Dir(parent) {
				if blocked[parent] != "" {
					f.Conflict = "An excluded operation affected a parent directory."
					break
				}
			}
		}
		if f.Conflict == "" {
			f.Conflict = blocked[""]
		}
		current, readErr := w.Read(name)
		f.CurrentHash, f.CurrentMode, f.TargetMode = current.Hash, current.Mode, current.Mode
		if _, err := w.DirectoryPath(path.Dir(name)); err != nil {
			f.Conflict = "The parent directory is unavailable."
		} else if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
			f.Conflict = "The current path cannot be read as a regular text file."
		} else if current.Mode > 0777 {
			f.Conflict = "Special file permissions are outside text restore."
		}
		if f.Conflict == "" && f.CurrentHash != f.TargetHash && f.CurrentHash != f.ExpectedHash {
			f.Conflict = "Current bytes differ from the last recorded change."
		}
		switch {
		case f.Conflict != "":
			f.Action = "conflict"
		case f.CurrentHash == f.TargetHash:
			f.Action = "unchanged"
		case f.TargetHash == "":
			f.Action, f.TargetMode = "remove", 0
		case f.CurrentHash == "" && chain.beforeMode == nil:
			f.Action, f.Conflict = "conflict", "File permissions from before the deletion were not recorded."
		case f.CurrentHash == "":
			f.Action, f.TargetMode = "recreate", *chain.beforeMode
		default:
			f.Action = "restore"
		}
		if f.Conflict != "" {
			hasConflict = true
		} else if f.Action != "unchanged" {
			changes = append(changes, workspace.TextRestoreChange{Path: name, CurrentHash: f.CurrentHash, CurrentMode: f.CurrentMode, TargetHash: f.TargetHash, TargetMode: f.TargetMode, TargetText: chain.before})
		}
		plan.Files = append(plan.Files, f)
	}
	plan.CanApply = !hasConflict && len(changes) > 0
	plan.Revision = contentDigest(Doc{"plan": plan, "root": w.Path, "identity": identity, "boundary": scope.boundary})
	return plan, changes, nil
}

func validRestoreText(text, hash string) bool {
	return len(text) <= workspace.MaxFileBytes && utf8.ValidString(text) && !strings.ContainsRune(text, 0) && workspace.Hash([]byte(text)) == hash
}

func (c *Core) restoreEffects(ctx context.Context, scope restoreScope) ([]restoreEffect, []restoreNotice, error) {
	runs, err := c.Store.ListScoped("run", "sessionId", scope.parentID)
	if err != nil {
		return nil, nil, err
	}
	sort.SliceStable(runs, func(i, j int) bool {
		a, _ := time.Parse(time.RFC3339Nano, str(runs[i], "startedAt"))
		b, _ := time.Parse(time.RFC3339Nano, str(runs[j], "startedAt"))
		return a.Before(b)
	})
	effects, notices := []restoreEffect{}, []restoreNotice{}
	callCount, bytes := 0, 0
	for _, run := range runs {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		if str(run, "workspaceId") != scope.workspaceID {
			continue
		}
		started, err := time.Parse(time.RFC3339Nano, str(run, "startedAt"))
		if err != nil {
			finished, e := time.Parse(time.RFC3339Nano, str(run, "finishedAt"))
			if e != nil || finished.After(scope.boundary) {
				notices = append(notices, restoreNotice{Tool: "run", Paths: []string{}, Reason: "A run has no verified start time."})
			}
			continue
		}
		if started.Before(scope.boundary) {
			continue
		}
		calls, err := c.Store.ForRun("toolcall", str(run, "id"))
		if err != nil {
			return nil, nil, err
		}
		callCount += len(calls)
		if callCount > 500 {
			return nil, nil, errors.New("Choose a newer branch point with fewer recorded actions")
		}
		sort.SliceStable(calls, func(i, j int) bool {
			a, _ := time.Parse(time.RFC3339Nano, str(calls[i], "createdAt"))
			b, _ := time.Parse(time.RFC3339Nano, str(calls[j], "createdAt"))
			return a.Before(b)
		})
		for _, call := range calls {
			effect, notice := restoreCallEffect(call)
			if notice != nil {
				notices = append(notices, *notice)
			}
			if effect != nil {
				bytes += len(effect.before)
				if bytes > 16<<20 {
					return nil, nil, errors.New("Choose a newer branch point with smaller recorded file changes")
				}
				effects = append(effects, *effect)
			}
		}
	}
	return effects, notices, nil
}

func restoreCallEffect(call Doc) (*restoreEffect, *restoreNotice) {
	tool := str(call, "tool")
	args := obj(call["arguments"])
	result := obj(call["result"])
	data := obj(result["data"])
	paths := []string{}
	appendPath := func(value string) {
		name, err := workspace.Clean(value, true)
		if err == nil && name != "." {
			paths = append(paths, name)
		}
	}
	appendPath(str(args, "path"))
	exclude := func(reason string) (*restoreEffect, *restoreNotice) {
		return nil, &restoreNotice{Tool: tool, Paths: paths, Reason: reason}
	}
	status := str(call, "status")
	switch tool {
	case "run_command", "setup_dependencies", "verify_task":
		for _, change := range restoreList(data["changes"]) {
			appendPath(str(obj(change), "path"))
		}
		publication := str(data, "publication")
		if len(paths) == 0 && data["workspaceChanged"] != true && (publication == "unchanged" || publication == "not_applied" || strings.HasPrefix(publication, "discarded") || status == "completed" && data["readOnly"] == true) {
			return nil, nil
		}
		return exclude("Command effects are outside recorded text restore.")
	case "move_file":
		appendPath(str(args, "destination"))
		return exclude("Recorded moves are outside text restore.")
	case "make_directory":
		return exclude("Directory changes are outside text restore.")
	case "skill_materialize":
		appendPath(str(args, "targetPath"))
		return exclude("Materialized resources are outside text restore.")
	case "write_file", "edit_file", "delete_file":
		// These tools can prove exact old and new bytes through host receipts.
	default:
		return nil, nil
	}
	if status == "completed" && data["alreadyApplied"] == true {
		return nil, nil
	}
	if status != "completed" || data["applied"] != true || len(paths) != 1 || paths[0] != str(data, "path") || !workspace.CommandPathAllowed(paths[0], nil) {
		return exclude("The host did not record a complete text change for this path.")
	}
	name := paths[0]
	beforeHash, afterHash := str(data, "beforeHash"), str(data, "afterHash")
	var beforeMode *uint32
	if tool == "delete_file" {
		mode := number(data, "beforeMode", -1)
		if beforeHash == "" || beforeHash != str(args, "expectedHash") || afterHash != "" || mode < 0 || mode > 0777 {
			return exclude("The deleted file has no exact recorded bytes and permissions.")
		}
		value := uint32(mode)
		beforeMode = &value
	} else {
		created, ok := data["created"].(bool)
		if !ok || afterHash == "" || beforeHash == "" {
			return exclude("The receipt does not prove the prior file state.")
		}
		if created {
			if beforeHash != workspace.Hash(nil) && beforeHash != "missing" {
				return exclude("The creation receipt does not prove that the prior file was absent.")
			}
			beforeHash = ""
		}
	}
	for _, stored := range restoreList(result["artifacts"]) {
		artifact := obj(stored)
		if str(artifact, "path") != name {
			continue
		}
		before, after := str(artifact, "before"), str(artifact, "after")
		if beforeHash == "" && before != "" || beforeHash != "" && !validRestoreText(before, beforeHash) || afterHash == "" && after != "" || afterHash != "" && !validRestoreText(after, afterHash) {
			continue
		}
		return &restoreEffect{name: name, before: before, beforeHash: beforeHash, afterHash: afterHash, beforeMode: beforeMode}, nil
	}
	return exclude("The recorded text does not match the before and after hashes.")
}

func restoreList(raw any) []any {
	values, _ := raw.([]any)
	return values
}

func (c *Core) workspaceRestoreDir(id string) string {
	return filepath.Join(c.DataDir, "workspace-restores", id)
}

func workspaceRestorePending(row Doc) bool {
	return str(row, "status") == "applying" || str(row, "status") == "recovery_required"
}

func (c *Core) pendingWorkspaceRestore(workspaceID string) (Doc, error) {
	records, err := c.Store.ListScoped("workspace_restore", "workspaceId", workspaceID)
	if err != nil {
		return nil, err
	}
	for i := len(records) - 1; i >= 0; i-- {
		if workspaceRestorePending(records[i]) {
			return records[i], nil
		}
	}
	return nil, nil
}

func (c *Core) requireSettledWorkspaceRestore(workspaceID string) error {
	pending, err := c.pendingWorkspaceRestore(workspaceID)
	if err != nil {
		return err
	}
	if pending != nil {
		return errors.New("Finish the interrupted workspace restore before writing more files")
	}
	return nil
}

func (c *Core) finishWorkspaceRestore(receipt Doc, status string, applyErr error) (Doc, error) {
	if status == "" {
		status = "recovery_required"
	}
	receipt["status"], receipt["updatedAt"] = status, store.Now()
	if applyErr != nil {
		receipt["error"] = applyErr.Error()
	} else {
		delete(receipt, "error")
	}
	if err := c.Store.Put("workspace_restore", receipt); err != nil {
		return nil, errors.Join(applyErr, err)
	}
	c.publishLiveEvent(LiveEvent{Type: "workspace_restore_updated"})
	return receipt, nil
}

func (c *Core) recoverWorkspaceRestore(ctx context.Context, row Doc) (Doc, error) {
	id := str(row, "id")
	if _, err := hex.DecodeString(id); err != nil || len(id) != 32 {
		return nil, errors.New("Invalid workspace restore receipt")
	}
	w, err := c.Store.Get("workspace", str(row, "workspaceId"))
	if err != nil || str(w, "path") != str(row, "root") {
		return c.finishWorkspaceRestore(row, "recovery_required", errors.New("The recorded workspace is unavailable"))
	}
	journalPath := filepath.Join(c.workspaceRestoreDir(id), "journal.json")
	info, err := os.Lstat(journalPath)
	if errors.Is(err, os.ErrNotExist) && str(row, "status") == "applying" {
		// No workspace mutations are possible before the durable journal is written.
		return c.finishWorkspaceRestore(row, "not_applied", nil)
	}
	if err != nil || !info.Mode().IsRegular() {
		return c.finishWorkspaceRestore(row, "recovery_required", errors.New("The restore journal is unavailable"))
	}
	result, err := workspace.RecoverCommandJournal(ctx, journalPath, str(w, "path"))
	if err != nil {
		return c.finishWorkspaceRestore(row, "recovery_required", err)
	}
	status := result.Status
	if status == "committed" {
		status = "applied"
	}
	return c.finishWorkspaceRestore(row, status, nil)
}

func (c *Core) recoverWorkspaceRestores(ctx context.Context) error {
	rows, err := c.Store.List("workspace_restore")
	if err != nil {
		return err
	}
	for _, row := range rows {
		if workspaceRestorePending(row) {
			_, recoverErr := c.recoverWorkspaceRestore(ctx, row)
			err = errors.Join(err, recoverErr)
		}
	}
	return err
}
