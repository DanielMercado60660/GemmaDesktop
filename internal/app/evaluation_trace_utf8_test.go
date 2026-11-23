package app

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"gemmadesktop.local/app/internal/inference"
)

// The comparison trace keeps a bounded copy of each tool result. Clipping it
// inside a multi-byte character stores a broken sequence, which the JSON store
// rewrites to U+FFFD: the saved trace then shows text the tool never returned.
func TestIntegrationEvaluationTraceTruncatesOnRuneBoundary(t *testing.T) {
	h := newIntegrationHarness(t, func(w http.ResponseWriter, r *http.Request, req inference.ChatRequest) {
		path := ""
		for _, m := range req.Messages {
			if m.Role == "tool" {
				fmt.Fprintln(w, `{"message":{"content":"done"},"done":true}`)
				return
			}
			for i := range 3 {
				if name := fmt.Sprintf("input%d.txt", i); m.Role == "user" && strings.Contains(m.Content, name) {
					path = name
				}
			}
		}
		fmt.Fprintf(w, `{"message":{"tool_calls":[{"id":"read_input","function":{"name":"read_file","arguments":{"path":%q}}}]},"done":true}`+"\n", path)
	})
	// Three alignments of a three-byte character: whatever precedes the text in
	// the tool result, at least two of them straddle the 32768-byte cut.
	tasks := []string{}
	for i := range 3 {
		name := fmt.Sprintf("input%d.txt", i)
		if err := os.WriteFile(filepath.Join(h.workspace, name), []byte(strings.Repeat("x", i)+strings.Repeat("✓", 13400)), 0600); err != nil {
			t.Fatal(err)
		}
		tasks = append(tasks, "Read "+name)
	}
	a := callIntegration(t, h.core, "agent.save", Doc{"name": "Candidate", "mode": "approval", "maxSteps": 3})
	experiment := callIntegration(t, h.core, "eval.start", Doc{"workspaceId": h.workID, "baselineAgentId": "default", "candidateAgentId": a["id"], "tasks": tasks})
	var completed Doc
	waitIntegration(t, func() bool {
		var err error
		completed, err = h.core.Store.Get("experiment", str(experiment, "id"))
		if err != nil {
			t.Fatal(err)
		}
		return completed["status"] != "running"
	})
	results, _ := completed["results"].([]any)
	if completed["status"] != "completed" || len(results) != 6 {
		t.Fatalf("evaluation status=%v results=%d", completed["status"], len(results))
	}
	for _, raw := range results {
		r := obj(raw)
		trace, _ := r["toolTrace"].([]any)
		if len(trace) != 1 {
			t.Fatalf("%v: tool trace has %d entries: %v", r["task"], len(trace), r["error"])
		}
		content := str(obj(trace[0]), "content")
		if strings.ContainsRune(content, utf8.RuneError) {
			t.Errorf("%v: saved trace ends in a split character: %q", r["task"], content[len(content)-12:])
			continue
		}
		if len(content) < 32000 || len(content) > 32768 {
			t.Errorf("%v: trace content was not clipped at the bound: %d bytes", r["task"], len(content))
		}
	}
}
