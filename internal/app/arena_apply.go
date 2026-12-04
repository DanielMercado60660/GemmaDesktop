package app

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"gemmadesktop.local/app/internal/store"
	"gemmadesktop.local/app/internal/workspace"
)

func (c *Core) applyArena(ctx context.Context, p Doc) (any, error) {
	c.runtimeGuard.Lock()
	defer c.runtimeGuard.Unlock()
	id, key := str(p, "id"), str(p, "arm")
	if !validArenaID(id) {
		return nil, errors.New("An Arena trial ID is required")
	}
	record, err := c.Store.Get("arena", id)
	if err != nil {
		return nil, err
	}
	previous := str(obj(record["publication"]), "status")
	if (record["status"] != "completed" && record["status"] != "failed") || previous == "committed" || previous == "applying" || previous == "recovery_required" {
		return nil, errors.New("This Arena trial has no available patch to apply")
	}
	diff, err := arenaSelectedPatch(record, key, str(p, "patchDigest"))
	if err != nil {
		return nil, err
	}
	if c.Settings()["mode"] == "read-only" {
		return nil, errors.New("The workspace is in read-only mode")
	}
	workspaceID := str(record, "workspaceId")
	if wid := str(p, "workspaceId"); wid != workspaceID {
		return nil, errors.New("The selected Arena patch belongs to a different workspace")
	}
	w, err := c.Store.Get("workspace", workspaceID)
	if err != nil {
		return nil, err
	}
	source, err := filepath.EvalSymlinks(str(w, "path"))
	if err != nil || source != str(record, "sourcePath") {
		return nil, errors.New("The source workspace moved after this trial")
	}
	if err := arenaCheckLocation(source, c.DataDir); err != nil {
		return nil, err
	}
	c.mu.Lock()
	if c.Context().Err() != nil || c.workspaceRuns[workspaceID] != "" {
		c.mu.Unlock()
		return nil, errors.New("Wait for the active workspace run before applying the patch")
	}
	c.workspaceRuns[workspaceID] = id
	c.wg.Add(1)
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.workspaceRuns, workspaceID)
		c.mu.Unlock()
		c.wg.Done()
	}()
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	ctx, release, err := workspace.AcquireOperation(ctx, source)
	if err != nil {
		return nil, err
	}
	defer release()
	var private []string
	encoded, _ := json.Marshal(record["privatePaths"])
	if err := json.Unmarshal(encoded, &private); err != nil {
		return nil, err
	}
	contract, err := decodeVerificationContract(record["verificationContract"])
	if err != nil {
		return nil, err
	}
	var protected []string
	if contract != nil {
		protected = contract.ProtectedPaths
	}
	root := filepath.Join(c.DataDir, "arena-work", id)
	defer os.RemoveAll(root)
	snapshot := filepath.Join(root, "apply")
	base, manifest, err := arenaCapture(ctx, source, snapshot, private)
	if err != nil {
		return nil, err
	}
	if base != str(record, "baseCommit") || manifest.Digest != str(record, "baseDigest") {
		return nil, errors.New("The workspace has changed since the Arena trial. Run a new trial to apply changes safely")
	}
	if err := arenaInitGit(ctx, snapshot); err != nil {
		return nil, err
	}
	if _, err := arenaGit(ctx, snapshot, str(diff, "patch"), "apply", "--binary", "--whitespace=nowarn", "-"); err != nil {
		return nil, err
	}
	after, err := workspace.ScanCommandTree(ctx, snapshot, "", private)
	if err != nil || arenaFileDigest(after) != str(diff, "afterDigest") {
		return nil, errors.New("The saved patch no longer reproduces the exact Arena result")
	}
	if commit, err := arenaCleanSource(ctx, source); err != nil || commit != base {
		return nil, errors.New("The source revision changed during patch preparation")
	}
	attempt := store.ID()
	publication := Doc{"status": "applying", "attempt": attempt, "arm": key, "startedAt": store.Now()}
	record["publication"] = publication
	if err = c.Store.Put("arena", record); err != nil {
		return nil, err
	}
	output, publishErr := workspace.PublishCommand(ctx, source, snapshot, c.arenaPublicationDir(id, attempt), manifest, private, protected)
	if output.Status == "applied" {
		output.Status = "committed" // use the same receipt state after journal recovery
	}
	publication["status"], publication["changes"], publication["finishedAt"] = output.Status, output.Changes, store.Now()
	if publishErr != nil {
		publication["error"] = receiptText(publishErr.Error(), 2048)
	}
	saveErr := c.Store.Put("arena", record)
	c.publishLiveEvent(LiveEvent{Type: "arena_updated"})
	if err := errors.Join(publishErr, saveErr); err != nil {
		return nil, err
	}
	return record, nil
}

func arenaSelectedPatch(record Doc, key, digest string) (Doc, error) {
	if key != "baseline" && key != "candidate" {
		return nil, errors.New("Select a completed Arena arm")
	}
	var results []Doc
	data, _ := json.Marshal(record["results"])
	if err := json.Unmarshal(data, &results); err != nil {
		return nil, err
	}
	for _, arm := range results {
		patch := str(arm, "patch")
		if arm["key"] == key && arm["status"] == "completed" && len(patch) > 0 && len(patch) <= arenaPatchLimit && digest == str(arm, "patchDigest") && workspace.Hash([]byte(patch)) == digest {
			return arm, nil
		}
	}
	return nil, errors.New("The selected patch is missing, failed verification, or changed after preview")
}

func validArenaID(id string) bool {
	d, err := hex.DecodeString(id)
	return err == nil && len(d) == 16
}

func (c *Core) arenaPublicationDir(id, attempt string) string {
	return filepath.Join(c.DataDir, "arena-publications", id, attempt)
}

func (c *Core) recoverArena(ctx context.Context) error {
	records, err := c.Store.PendingArenaRecovery()
	if err != nil {
		return err
	}
	for _, record := range records {
		id := str(record, "id")
		if !validArenaID(id) {
			continue
		}
		updated := record["status"] == "preparing" || record["status"] == "running"
		if updated {
			record["status"], record["error"], record["finishedAt"] = "interrupted", "Arena stopped before completing. Start a new trial to retry", store.Now()
		}
		publication := obj(record["publication"])
		if publication["status"] == "applying" || publication["status"] == "recovery_required" {
			updated = true
			attempt := str(publication, "attempt")
			if validArenaID(attempt) {
				journal := filepath.Join(c.arenaPublicationDir(id, attempt), "journal.json")
				result, recoverErr := workspace.RecoverCommandJournal(ctx, journal)
				switch {
				case errors.Is(recoverErr, os.ErrNotExist) && publication["status"] == "applying":
					publication["status"] = "not_applied"
				case recoverErr != nil:
					publication["status"], publication["error"] = "recovery_required", receiptText(recoverErr.Error(), 2048)
				default:
					publication["status"] = result.Status
					delete(publication, "error")
				}
			}
			record["publication"] = publication
		}
		if updated {
			if err := os.RemoveAll(filepath.Join(c.DataDir, "arena-work", id)); err != nil {
				return err
			}
			if err := c.Store.Put("arena", record); err != nil {
				return err
			}
		}
	}
	return nil
}
