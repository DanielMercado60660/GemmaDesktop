package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gemmadesktop.local/app/internal/inference"
	"gemmadesktop.local/app/internal/store"
	"gemmadesktop.local/app/internal/workspace"
)

func arenaTestSource(t *testing.T, h *integrationHarness) string {
	t.Helper()
	file := filepath.Join(h.workspace, "sample.txt")
	if err := os.WriteFile(file, []byte("before\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := arenaInitGit(t.Context(), h.workspace); err != nil {
		t.Fatal(err)
	}
	return file
}

func TestArenaPairedIsolationAndExplicitPublication(t *testing.T) {
	h := newIntegrationHarness(t, func(w http.ResponseWriter, _ *http.Request, req inference.ChatRequest) {
		variant := "baseline"
		for _, message := range req.Messages {
			if message.Role == "system" && strings.Contains(message.Content, "candidate sentinel") {
				variant = "candidate"
			}
		}
		for _, tool := range req.Tools {
			if tool.Function.Name == "run_command" || tool.Function.Name == "mcp_call" || tool.Function.Name == "browser_navigate" {
				t.Errorf("Arena offered process or external tool %q", tool.Function.Name)
			}
		}
		for i := len(req.Messages) - 1; i >= 0; i-- {
			if message := req.Messages[i]; message.Role == "tool" {
				if strings.Contains(message.Content, "afterHash") {
					fmt.Fprintln(w, `{"done":true,"done_reason":"stop","message":{"content":"Updated sample.txt."}}`)
					return
				}
				if strings.Contains(message.Content, "before") {
					args := map[string]any{"path": "sample.txt", "content": variant + "\n", "expectedHash": workspace.Hash([]byte("before\n"))}
					writeArenaFixtureTool(t, w, "write_file", args)
					return
				}
				t.Errorf("Unexpected tool reply %q", message.Content)
				break
			}
		}
		writeArenaFixtureTool(t, w, "read_file", map[string]any{"path": "sample.txt"})
	})
	file := arenaTestSource(t, h)
	candidate := callIntegration(t, h.core, "agent.save", Doc{"name": "Candidate", "instructions": "candidate sentinel", "maxSteps": 8, "mode": "approval"})
	started := callIntegration(t, h.core, "arena.start", Doc{"workspaceId": h.workID, "baselineAgentId": "default", "candidateAgentId": candidate["id"], "prompt": "Change sample.txt"})
	id := str(started, "id")
	var record Doc
	waitIntegration(t, func() bool {
		record = callIntegration(t, h.core, "arena.get", Doc{"id": id})
		return record["status"] != "preparing" && record["status"] != "running" && !h.core.workspaceBusy(h.workID)
	})
	if record["status"] != "completed" {
		t.Fatalf("Arena did not complete: %+v", record)
	}
	if b, err := os.ReadFile(file); err != nil || string(b) != "before\n" {
		t.Fatalf("trial changed source: %q, %v", b, err)
	}
	results := record["results"].([]any)
	if len(results) != 2 || !strings.Contains(str(obj(results[0]), "patch"), "+baseline") || !strings.Contains(str(obj(results[1]), "patch"), "+candidate") {
		t.Fatalf("arms did not yield distinct diffs: %+v", results)
	}
	if _, err := os.Stat(filepath.Join(h.core.DataDir, "arena-work", id)); !os.IsNotExist(err) {
		t.Fatalf("trial worktrees were not cleaned: %v", err)
	}
	apply := Doc{"workspaceId": h.workID, "id": id, "arm": "candidate", "patchDigest": "stale"}
	if _, err := h.core.Call(t.Context(), "arena.apply", apply); err == nil {
		t.Fatal("accepted a stale patch preview")
	}
	apply["patchDigest"] = obj(results[1])["patchDigest"]
	if err := os.WriteFile(file, []byte("outside edit\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := h.core.Call(t.Context(), "arena.apply", apply); err == nil {
		t.Fatal("accepted an externally edited source")
	}
	if b, err := os.ReadFile(file); err != nil || string(b) != "outside edit\n" {
		t.Fatalf("conflict changed source: %q, %v", b, err)
	}
	if err := os.WriteFile(file, []byte("before\n"), 0644); err != nil {
		t.Fatal(err)
	}
	applied := callIntegration(t, h.core, "arena.apply", apply)
	if str(obj(applied["publication"]), "status") != "committed" {
		t.Fatalf("unexpected publication: %+v", applied["publication"])
	}
	if b, err := os.ReadFile(file); err != nil || string(b) != "candidate\n" {
		t.Fatalf("publication bytes: %q, %v", b, err)
	}
	if staged, err := arenaGit(t.Context(), h.workspace, "", "diff", "--cached", "--name-only"); err != nil || staged != "" {
		t.Fatalf("publication modified the source index: %q, %v", staged, err)
	}
	if _, err := h.core.Call(t.Context(), "arena.apply", apply); err == nil {
		t.Fatal("published patch could be applied twice")
	}
}

func writeArenaFixtureTool(t *testing.T, w http.ResponseWriter, name string, args map[string]any) {
	t.Helper()
	response := Doc{"done": true, "done_reason": "stop", "message": Doc{"tool_calls": []Doc{{"function": Doc{"name": name, "arguments": args}}}}}
	if err := json.NewEncoder(w).Encode(response); err != nil {
		t.Error(err)
	}
}

func TestArenaCancelCleansTheWorktrees(t *testing.T) {
	entered := make(chan struct{})
	h := newIntegrationHarness(t, func(_ http.ResponseWriter, r *http.Request, _ inference.ChatRequest) {
		close(entered)
		<-r.Context().Done()
	})
	arenaTestSource(t, h)
	started := callIntegration(t, h.core, "arena.start", Doc{"workspaceId": h.workID, "baselineAgentId": "default", "prompt": "Change sample.txt"})
	id := str(started, "id")
	select {
	case <-entered:
	case <-time.After(8 * time.Second):
		t.Fatalf("no model call: %+v", callIntegration(t, h.core, "arena.get", Doc{"id": id}))
	}
	callIntegration(t, h.core, "arena.cancel", Doc{"id": id})
	waitIntegration(t, func() bool { return !h.core.workspaceBusy(h.workID) })
	record := callIntegration(t, h.core, "arena.get", Doc{"id": id})
	if record["status"] != "cancelled" {
		t.Fatalf("unexpected cancelled trial: %+v", record)
	}
	if _, err := os.Stat(filepath.Join(h.core.DataDir, "arena-work", id)); !os.IsNotExist(err) {
		t.Fatalf("cancel left disposable worktrees: %v", err)
	}
}

func TestArenaRecoveryMarksInterruptedTrialsAndRemovesTheirWorktrees(t *testing.T) {
	h := newIntegrationHarness(t, func(_ http.ResponseWriter, _ *http.Request, _ inference.ChatRequest) {
		t.Error("startup recovery invoked the model")
	})
	id := store.ID()
	scratch := filepath.Join(h.dir, "arena-work", id)
	if err := os.MkdirAll(scratch, 0700); err != nil {
		t.Fatal(err)
	}
	if err := h.core.Store.Put("arena", Doc{"id": id, "status": "running", "workspaceId": h.workID}); err != nil {
		t.Fatal(err)
	}
	h.close()
	reopened, err := Open(h.dir)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	state := callIntegration(t, reopened, "arena.get", Doc{"id": id})
	if state["status"] != "interrupted" {
		t.Fatalf("unexpected recovery state: %v", state["status"])
	}
	if _, err := os.Stat(scratch); !os.IsNotExist(err) {
		t.Fatalf("startup left abandoned worktree data: %v", err)
	}
}
