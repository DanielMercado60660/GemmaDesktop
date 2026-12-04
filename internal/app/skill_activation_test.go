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
)

func TestTurnSkillKeepsWireSystemAndToolDeclarations(t *testing.T) {
	requests := make(chan inference.ChatRequest, 8)
	h := newIntegrationHarness(t, func(w http.ResponseWriter, _ *http.Request, request inference.ChatRequest) {
		requests <- request
		fmt.Fprintln(w, `{"done":true,"message":{"content":"Fixture answer."}}`)
	})
	pack := t.TempDir()
	if err := os.WriteFile(filepath.Join(pack, "SKILL.md"), []byte("---\nname: check-notes\ndescription: Check project notes\n---\n\nTURN_ONLY_GUIDANCE\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(pack, "references"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pack, "references", "sample.md"), []byte("LAZY_RESOURCE_MARKER"), 0600); err != nil {
		t.Fatal(err)
	}
	imported := callIntegration(t, h.core, "skill.import", Doc{"path": pack})
	skillID := str(imported, "id")
	profile := callIntegration(t, h.core, "capability.save", Doc{
		"name": "Notes", "executionProfile": "restricted", "tools": []string{"read_file"}, "skillIds": []string{skillID},
	})
	callIntegration(t, h.core, "agent.save", Doc{
		"id": "notes", "name": "Notes", "maxSteps": 4, "mode": "read-only", "capabilityProfileId": str(profile, "id"),
	})
	options := callIntegration(t, h.core, "skill.choices", Doc{"workspaceId": h.workID, "agentId": "notes"})
	if rows, ok := options["items"].([]any); !ok || len(rows) != 1 || str(obj(rows[0]), "id") != skillID {
		t.Fatalf("incorrect skill choices: %v", options)
	}
	if _, err := h.core.Call(t.Context(), "run.start", Doc{"sessionId": h.sessionID, "prompt": "Check notes", "agentId": "default", "skillId": skillID}); err == nil {
		t.Fatal("ungranted skill was admitted")
	}
	run := func(activate bool) inference.ChatRequest {
		t.Helper()
		p := Doc{"sessionId": h.sessionID, "prompt": "Check notes", "agentId": "notes"}
		if activate {
			p["skillId"] = skillID
		}
		id := str(callIntegration(t, h.core, "run.start", p), "id")
		waitIntegration(t, func() bool {
			r, err := h.core.Store.Get("run", id)
			return err == nil && !active(str(r, "status")) && !h.core.workspaceBusy(h.workID)
		})
		select {
		case request := <-requests:
			return request
		default:
			t.Fatal("no model request was received")
			return inference.ChatRequest{}
		}
	}
	ordinary, selected, following := run(false), run(true), run(false)
	system := func(r inference.ChatRequest) string {
		var out []inference.Message
		for _, message := range r.Messages {
			if message.Role == "system" {
				out = append(out, message)
			}
		}
		b, _ := json.Marshal(out)
		return string(b)
	}
	tools := func(r inference.ChatRequest) string {
		b, _ := json.Marshal(r.Tools)
		return string(b)
	}
	if system(ordinary) != system(selected) || tools(ordinary) != tools(selected) {
		t.Fatal("skill selection changed system text or tool declarations")
	}
	for _, test := range []struct {
		request inference.ChatRequest
		want    bool
	}{{ordinary, false}, {selected, true}, {following, false}} {
		present := false
		for _, m := range test.request.Messages {
			if strings.Contains(m.Content, "LAZY_RESOURCE_MARKER") {
				t.Fatal("unrequested resource was sent to the model")
			}
			if strings.Contains(m.Content, "TURN_ONLY_GUIDANCE") {
				if m.Role != "user" {
					t.Fatalf("skill was injected as %s", m.Role)
				}
				present = true
			}
		}
		if present != test.want {
			t.Fatalf("skill presence %v; expected %v", present, test.want)
		}
	}
	callIntegration(t, h.core, "skill.delete", Doc{"id": skillID})
	if _, err := h.core.Call(t.Context(), "run.start", Doc{"sessionId": h.sessionID, "prompt": "Check notes", "agentId": "notes", "skillId": skillID}); err == nil {
		t.Fatal("archived skill was admitted")
	}
}

// Set GEMMA_LIVE_HARNESS_MODEL to run both arms on the same installed
// Ollama checkpoint with disposable application data and a synthetic file.
func TestLiveTurnSkillFocusedToolProfile(t *testing.T) {
	model := os.Getenv("GEMMA_LIVE_HARNESS_MODEL")
	if model == "" {
		t.Skip("set GEMMA_LIVE_HARNESS_MODEL for the local harness smoke")
	}
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "gemma.db"))
	if err != nil {
		t.Fatal(err)
	}
	err = db.Put("settings", Doc{"id": "default", "ollamaUrl": "http://127.0.0.1:11434", "defaultModel": model, "contextSize": 4096, "maxSteps": 4, "mode": "approval", "theme": "dark"})
	if closeErr := db.Close(); err != nil || closeErr != nil {
		t.Fatalf("save disposable settings: %v %v", err, closeErr)
	}
	core, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := core.Close(); err != nil {
			t.Error(err)
		}
	})
	core.RefreshModels()
	workspace := t.TempDir()
	if err := os.WriteFile(filepath.Join(workspace, "readiness.txt"), []byte("Readiness code: HARBOR-4921\n"), 0600); err != nil {
		t.Fatal(err)
	}
	workspaceID := str(callIntegration(t, core, "workspace.add", Doc{"path": workspace}), "id")
	pack := t.TempDir()
	markdown := "---\nname: live-readiness\ndescription: A short test of tool evidence\n---\n\nAfter giving the readiness code, add the word AUDITED.\n"
	if err := os.WriteFile(filepath.Join(pack, "SKILL.md"), []byte(markdown), 0600); err != nil {
		t.Fatal(err)
	}
	skillID := callIntegration(t, core, "skill.import", Doc{"path": pack})["id"]
	profile := callIntegration(t, core, "capability.save", Doc{
		"name": "Readiness fixture", "executionProfile": "restricted", "skillIds": []any{skillID},
		"tools": []string{"read_file", "list_files", "outline_file", "search_files", "plan_update", "skill_resources"},
	})
	var declarationBytes []int
	for _, toolSet := range []string{"all", "inspect"} {
		callIntegration(t, core, "agent.save", Doc{"id": "live-readiness", "name": "Readiness fixture", "model": model, "mode": "approval",
			"maxSteps": 4, "thinking": "off", "maxOutputTokens": 256, "temperature": 0,
			"capabilityProfileId": profile["id"], "harnessMechanisms": Doc{"toolSet": toolSet}})
		sessionID := str(callIntegration(t, core, "session.create", Doc{"workspaceId": workspaceID}), "id")
		start := time.Now()
		id := str(callIntegration(t, core, "run.start", Doc{
			"sessionId": sessionID, "agentId": "live-readiness", "skillId": skillID, "budgetSeconds": 60,
			"prompt": "Use read_file to read readiness.txt. Answer with the exact readiness code and the marker requested by the selected skill.",
		}), "id")
		var row Doc
		for until := start.Add(75 * time.Second); time.Now().Before(until); {
			row, err = core.Store.Get("run", id)
			if err == nil && !active(str(row, "status")) && !core.workspaceBusy(workspaceID) {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		observed, err := core.Store.ToolSummary(id)
		if err != nil {
			t.Fatal(err)
		}
		audit, err := core.Store.ContextAudit(id)
		if err != nil {
			t.Fatal(err)
		}
		bytes := 0
		for _, ev := range audit.Events {
			if str(ev, "type") == "context_prepared" {
				bytes = number(obj(ev["data"]), "toolDeclarationBytes", 0)
				break
			}
		}
		declarationBytes = append(declarationBytes, bytes)
		reply := ""
		messages, err := core.Store.ListScoped("message", "sessionId", sessionID)
		if err != nil {
			t.Fatal(err)
		}
		for _, message := range messages {
			if str(message, "role") == "assistant" && str(message, "runId") == id {
				reply = str(message, "content")
			}
		}
		success := row["status"] == "completed" && strings.Contains(reply, "HARBOR-4921") &&
			strings.Contains(strings.ToUpper(reply), "AUDITED")
		t.Logf("model=%s profile=%s success=%t status=%s duration=%s declaration_bytes=%d tool_calls=%d tool_failures=%d usage=%v",
			model, toolSet, success, str(row, "status"), time.Since(start).Round(100*time.Millisecond), bytes, observed.ToolCalls, observed.FailedTools, row["usage"])
		if !success {
			t.Errorf("profile %s missed the expected answer: %q (%s)", toolSet, reply, str(row, "error"))
		}
	}
	if declarationBytes[1] <= 0 || declarationBytes[1] >= declarationBytes[0] {
		t.Fatalf("focused profile did not reduce declarations: %v", declarationBytes)
	}
}
