package workflow

import (
	"encoding/json"
	"testing"

	"gemmadesktop.local/app/internal/engine"
)

// A checkpoint that carries no definition hash proves nothing about which
// graph it was taken from, so resuming it against an edited graph must be
// refused exactly like a checkpoint whose hash differs.
func TestResumeRefusesChangedGraphWhenCheckpointLacksDefinitionHash(t *testing.T) {
	r := actionRuntime(t)
	nodes := func(finish string) []Node {
		return []Node{{ID: "prepare", Type: "output", Prompt: "draft"}, {ID: "approve", Type: "approval", Prompt: "Accept draft?"}, {ID: "finish", Type: "output", Prompt: finish}}
	}
	edges := []Edge{{Source: "prepare", Target: "approve"}, {Source: "approve", Target: "finish"}}
	req := engine.Request{Model: "not-used", Prompt: "input"}
	first, err := r.Run(t.Context(), Definition{ID: "review", Nodes: nodes("accepted"), Edges: edges}, req, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Pending) != 1 {
		t.Fatalf("pending=%+v", first.Pending)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(first.Snapshot, &raw); err != nil {
		t.Fatal(err)
	}
	if _, ok := raw["definitionHash"]; !ok {
		t.Fatalf("checkpoint has no definitionHash field: %s", first.Snapshot)
	}
	delete(raw, "definitionHash")
	stripped, err := json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	req.Snapshot = stripped
	req.Resume = map[string]any{first.Pending[0].ID: true}
	changed := Definition{ID: "review", Nodes: nodes("different"), Edges: edges}
	if got, err := r.Run(t.Context(), changed, req, nil, nil, nil); err == nil {
		t.Fatalf("changed graph resumed from a checkpoint without a definition hash: content=%q", got.Content)
	}
}
