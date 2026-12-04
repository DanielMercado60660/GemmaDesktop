package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"gemmadesktop.local/app/internal/engine"
	"gemmadesktop.local/app/internal/execution"
	"gemmadesktop.local/app/internal/store"
	"gemmadesktop.local/app/internal/tools"
	"gemmadesktop.local/app/internal/workspace"
)

type arenaAgent struct {
	key     string
	frozen  FrozenAgent
	request engine.Request
	binding Doc
}

func (c *Core) arenaCall(ctx context.Context, method string, p Doc) (any, error) {
	switch method {
	case "arena.start":
		return c.startArena(p)
	case "arena.list":
		return c.Store.ArenaSummaries(str(p, "workspaceId"))
	case "arena.get":
		return c.Store.Get("arena", str(p, "id"))
	case "arena.cancel":
		if record, err := c.Store.Get("arena", str(p, "id")); err != nil || (record["status"] != "preparing" && record["status"] != "running") {
			return nil, errors.New("This Arena trial is no longer active")
		}
		return c.cancelEval(str(p, "id"))
	case "arena.apply":
		return c.applyArena(ctx, p)
	default:
		return nil, errors.New("Unknown Arena operation")
	}
}

func (c *Core) startArena(p Doc) (any, error) {
	c.runtimeGuard.Lock()
	defer c.runtimeGuard.Unlock()
	c.videoGuard.Lock()
	defer c.videoGuard.Unlock()
	if c.videoBusy() || c.harnessBusy() {
		return nil, errors.New("Wait for active video and Harness work before starting Arena")
	}
	workspaceID := str(p, "workspaceId")
	w, err := c.Store.Get("workspace", workspaceID)
	if err != nil {
		return nil, err
	}
	source, err := filepath.EvalSymlinks(str(w, "path"))
	if err != nil {
		return nil, err
	}
	if err := arenaCheckLocation(source, c.DataDir); err != nil {
		return nil, err
	}
	prompt := strings.TrimSpace(str(p, "prompt"))
	if prompt == "" || len(prompt) > 10<<10 {
		return nil, errors.New("Provide a repeatable Arena task of at most 10 KiB")
	}
	contract, err := decodeVerificationContract(p["verificationContract"])
	if err != nil {
		return nil, err
	}
	budget, err := narrowedRunTimeout(p, 8*time.Minute)
	if err != nil {
		return nil, err
	}
	settings := c.Settings()
	if settings["mode"] == "read-only" {
		return nil, errors.New("Writable Arena needs a workspace in approval mode")
	}
	baseline, candidate := str(p, "baselineAgentId"), str(p, "candidateAgentId")
	if baseline == "" || baseline == candidate {
		return nil, errors.New("Choose a baseline agent and a different candidate for a paired trial")
	}
	ids := []string{baseline, candidate}
	agents := make([]arenaAgent, 0, len(ids))
	profiles := make([]Doc, 0, len(ids))
	private := append(slices.Clone(workspace.DefaultPrivatePaths), "vendor", "build", "dist", "artifacts")
	for i, id := range ids {
		if id == "" {
			continue
		}
		a, err := c.freezeArenaAgent(id, []string{"baseline", "candidate"}[i], settings)
		if err != nil {
			return nil, err
		}
		agents = append(agents, a)
		profiles = append(profiles, Doc{"key": a.key, "agentId": id, "agentName": a.frozen.Agent["name"], "model": a.request.Model, "agent": a.frozen.Agent, "capabilityDigest": a.frozen.Digest})
		private = append(private, a.frozen.Profile.PrivatePaths...)
	}
	slices.Sort(private)
	private = slices.Compact(private)
	if err := workspace.ValidatePrivatePaths(private); err != nil {
		return nil, err
	}
	id := store.ID()
	c.mu.Lock()
	if c.Context().Err() != nil || len(c.runs)+len(c.evals)+len(c.pulls) > 0 || c.workspaceRuns[workspaceID] != "" {
		c.mu.Unlock()
		return nil, errors.New("Wait for active work before starting Arena")
	}
	ctx, cancel := context.WithTimeout(c.Context(), budget)
	c.evals[id] = cancel
	c.workspaceRuns[workspaceID] = id
	c.wg.Add(1)
	c.mu.Unlock()
	release := func() {
		cancel()
		c.mu.Lock()
		delete(c.evals, id)
		delete(c.workspaceRuns, workspaceID)
		c.mu.Unlock()
		c.wg.Done()
	}
	record := Doc{"id": id, "workspaceId": workspaceID, "sourcePath": source, "prompt": prompt, "agents": profiles, "status": "preparing", "createdAt": store.Now(), "privatePaths": private, "verificationContract": contract, "results": []Doc{}}
	if err := c.Store.CreateOnce("arena", id, record); err != nil {
		release()
		return nil, err
	}
	response := clone(record)
	go func() {
		defer release()
		c.runArena(ctx, record, source, private, contract, agents)
	}()
	return response, nil
}

func (c *Core) freezeArenaAgent(id, key string, settings Doc) (arenaAgent, error) {
	config, err := c.Store.Get("agent", id)
	if err != nil {
		return arenaAgent{}, err
	}
	if config["mode"] == "read-only" || c.runtimeID(config) != ollamaRuntimeID {
		return arenaAgent{}, errors.New("Arena currently uses writable Ollama agent profiles")
	}
	frozen, err := c.FreezeAgent(config)
	if err != nil {
		return arenaAgent{}, err
	}
	controls, err := agentGenerationControls(config)
	if err != nil {
		return arenaAgent{}, err
	}
	model := str(config, "model")
	if model == "" {
		model = str(settings, "defaultModel")
	}
	if err := c.validateCompletionChoice(ollamaRuntimeID, model); err != nil {
		return arenaAgent{}, err
	}
	request := engine.Request{Model: model, ContextSize: number(settings, "contextSize", 32768), MaxSteps: min(number(config, "maxSteps", 12), 12), MaxToolCalls: 32, CapabilityID: frozen.Digest, ContextPolicy: &engine.ContextPolicy{Enabled: true}}
	request.Instructions = agentInstructions(config) + "\n\nThis Arena task runs in a disposable workspace. Read project files and apply the requested edit using the available text tools. The host runs any user-declared check after your final answer. Report what you changed."
	controls.apply(&request)
	return arenaAgent{key: key, frozen: frozen, request: request}, nil
}

func (c *Core) runArena(ctx context.Context, record Doc, source string, private []string, contract *execution.VerificationContract, agents []arenaAgent) {
	id := str(record, "id")
	root := filepath.Join(c.DataDir, "arena-work", id)
	status := "completed"
	var runErr error
	defer func() {
		if err := os.RemoveAll(root); err != nil {
			status = "failed"
			runErr = errors.Join(runErr, err)
		}
		record["status"], record["finishedAt"] = status, store.Now()
		if runErr != nil {
			record["error"] = receiptText(runErr.Error(), 2048)
		}
		_ = c.Store.Put("arena", record)
		c.publishLiveEvent(LiveEvent{Type: "arena_finished"})
	}()
	input := filepath.Join(root, "input")
	base, manifest, err := arenaCapture(ctx, source, input, private)
	if err == nil {
		err = arenaInitGit(ctx, input)
	}
	if err != nil {
		status, runErr = arenaTrialFailure(ctx), err
		return
	}
	bindings := map[string]Doc{}
	for i := range agents {
		model := agents[i].request.Model
		if bindings[model] == nil {
			bindings[model], err = c.completionIdentity(ctx, ollamaRuntimeID, model, agents[i].request.ContextSize)
			if err != nil {
				status, runErr = arenaTrialFailure(ctx), err
				return
			}
		}
		agents[i].binding = bindings[model]
	}
	record["baseCommit"], record["baseDigest"], record["status"] = base, manifest.Digest, "running"
	if err = c.Store.Put("arena", record); err != nil {
		status, runErr = "failed", err
		return
	}
	results := make([]Doc, 0, len(agents))
	for _, arm := range agents {
		if ctx.Err() != nil {
			status, runErr = "cancelled", ctx.Err()
			return
		}
		path := filepath.Join(root, arm.key)
		result := Doc{"key": arm.key, "agentName": arm.frozen.Agent["name"], "model": arm.request.Model, "status": "failed"}
		if _, err = arenaGit(ctx, input, "", "worktree", "add", "--detach", path, "HEAD"); err == nil {
			var checkout workspace.CommandManifest
			checkout, err = workspace.ScanCommandTree(ctx, path, "", private)
			if err == nil && arenaFileDigest(checkout) != arenaFileDigest(manifest) {
				err = errors.New("Arena checkout differs from the frozen workspace bytes")
			}
		}
		if err == nil {
			err = c.runArenaArm(ctx, arm, path, filepath.Join(root, "receipts", arm.key), str(record, "prompt"), private, contract, result)
		}
		if err != nil {
			result["status"], result["error"] = arenaTrialFailure(ctx), receiptText(err.Error(), 2048)
			status = arenaTrialFailure(ctx)
		} else {
			result["status"] = "completed"
		}
		results = append(results, result)
		record["results"] = results
		if err := c.Store.Put("arena", record); err != nil {
			status, runErr = "failed", err
			return
		}
		c.publishLiveEvent(LiveEvent{Type: "arena_updated"})
	}
}

func arenaCapture(ctx context.Context, source, input string, private []string) (string, workspace.CommandManifest, error) {
	ctx, release, err := workspace.AcquireOperation(ctx, source)
	if err != nil {
		return "", workspace.CommandManifest{}, err
	}
	defer release()
	commit, err := arenaCleanSource(ctx, source)
	if err != nil {
		return "", workspace.CommandManifest{}, err
	}
	if err = os.MkdirAll(input, 0700); err != nil {
		return "", workspace.CommandManifest{}, err
	}
	manifest, err := workspace.ScanCommandTree(ctx, source, input, private)
	if err != nil {
		return "", workspace.CommandManifest{}, err
	}
	again, err := arenaCleanSource(ctx, source)
	if err != nil || again != commit {
		return "", workspace.CommandManifest{}, errors.New("The source Git workspace changed during Arena snapshot")
	}
	current, err := workspace.ScanCommandTree(ctx, source, "", private)
	if err != nil || !workspace.SameCommandManifest(manifest, current) {
		return "", workspace.CommandManifest{}, errors.New("The source files changed during Arena snapshot")
	}
	return commit, manifest, nil
}

func (c *Core) runArenaArm(ctx context.Context, arm arenaAgent, path, artifacts, prompt string, private []string, contract *execution.VerificationContract, out Doc) error {
	started := time.Now()
	defer func() { out["durationMs"] = time.Since(started).Milliseconds() }()
	req := arm.request
	req.Prompt = prompt
	if deadline, ok := ctx.Deadline(); ok {
		req.Deadline, req.Timeout = deadline, time.Until(deadline)
	}
	out["runtimeBinding"] = arm.binding
	allowed := map[string]bool{}
	for _, tool := range []string{"list_files", "read_file", "outline_file", "search_files", "write_file", "edit_file", "move_file", "make_directory", "delete_file"} {
		allowed[tool] = contains(arm.frozen.Profile.Tools, tool)
	}
	manager, err := tools.New(path, tools.Options{Mode: "approval", ArtifactDir: artifacts, Verification: contract, Executor: execution.NewRunner(), Approve: func(_ context.Context, a execution.Approval) error {
		if allowed[a.Tool] || (a.Tool == "verify_task" && contract != nil) {
			return nil
		}
		return execution.ErrDenied
	}, BeforeAccess: func(_ context.Context, _ string, args map[string]any) (tools.Result, error) {
		for _, key := range []string{"path", "destination"} {
			if target := str(args, key); target != "" {
				clean, err := workspace.Clean(target, false)
				if err != nil || (clean != "." && !workspace.CommandPathAllowed(clean, private)) {
					return tools.Result{}, workspace.ErrProtected
				}
			}
		}
		return tools.Result{}, nil
	}})
	if err != nil {
		return err
	}
	defer manager.Close()
	for _, definition := range manager.List() {
		if allowed[definition.Name] {
			req.Tools = append(req.Tools, engine.ToolDefinition{Name: definition.Name, Description: definition.Description, Parameters: definition.Parameters})
		}
	}
	if contract != nil {
		req.Instructions += taskCheckInstructions(contract, false, false)
	}
	var mu sync.Mutex
	receipts := []Doc{}
	backend := &frozenCompletion{CompletionBackend: c.Client(), core: c, bindings: Doc{req.Model: arm.binding}}
	ctx = engine.WithBudget(ctx, &engine.Budget{MaxModelCalls: req.MaxSteps, MaxToolCalls: req.MaxToolCalls, MaxOutputBytes: 1 << 20})
	result, runErr := engine.New(backend).Run(ctx, req, nil, func(ctx context.Context, call engine.ToolCall) (engine.ToolResult, error) {
		if !allowed[call.Name] {
			return engine.ToolResult{IsError: true}, execution.ErrDenied
		}
		authorized, err := arm.frozen.Authorize(ctx, call)
		if err != nil {
			return engine.ToolResult{IsError: true}, err
		}
		value, err := manager.Execute(authorized, call.Name, call.Arguments)
		entry := Doc{"tool": call.Name, "path": str(call.Arguments, "path"), "status": "completed"}
		if err != nil {
			entry["status"], entry["error"] = "failed", receiptText(err.Error(), 512)
		}
		mu.Lock()
		if len(receipts) < 32 {
			receipts = append(receipts, entry)
		}
		mu.Unlock()
		return engine.ToolResult{Content: value.Content, Data: obj(value.Data), IsError: err != nil}, err
	})
	out["content"], out["toolReceipts"], out["usage"] = receiptText(result.Content, 8<<10), receipts, result.Usage
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if runErr == nil && result.Incomplete {
		runErr = errors.New("The model did not finish this trial")
	}
	if contract != nil && runErr == nil {
		check, err := manager.Execute(ctx, "verify_task", map[string]any{})
		checkData := obj(check.Data)
		for _, key := range []string{"stdout", "stderr"} {
			if text := str(checkData, key); text != "" {
				checkData[key] = receiptText(text, 8<<10)
			}
		}
		out["verification"] = checkData
		if err != nil {
			runErr = fmt.Errorf("Arena check: %w", err)
		}
	}
	patch, err := arenaWorktreePatch(ctx, path)
	if err != nil {
		return errors.Join(runErr, err)
	}
	if patch == "" {
		return errors.Join(runErr, errors.New("The trial produced no file changes"))
	}
	manifest, err := workspace.ScanCommandTree(ctx, path, "", private)
	if err != nil {
		return errors.Join(runErr, err)
	}
	out["patch"], out["patchDigest"], out["afterDigest"] = patch, workspace.Hash([]byte(patch)), arenaFileDigest(manifest)
	return runErr
}

func arenaTrialFailure(ctx context.Context) string {
	if ctx.Err() != nil {
		return "cancelled"
	}
	return "failed"
}
