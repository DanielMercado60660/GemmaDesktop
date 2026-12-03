package desktop

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"gemmadesktop.local/app/internal/app"
)

func TestDesktopServiceCallAndBoundaries(t *testing.T) {
	core, err := app.Open(filepath.Join(t.TempDir(), "desktop-data"))
	if err != nil {
		t.Fatal(err)
	}
	defer core.Close()

	svc := New(core)

	// Empty payload fetches state cleanly.
	raw, err := svc.Call("state", "")
	if err != nil {
		t.Fatal(err)
	}
	var state map[string]any
	if err := json.Unmarshal([]byte(raw), &state); err != nil {
		t.Fatal(err)
	}
	if _, ok := state["settings"]; !ok {
		t.Fatalf("expected settings in state payload: %+v", state)
	}

	// Valid settings roundtrip.
	savedRaw, err := svc.Call("settings.save", `{"ollamaUrl":"http://127.0.0.1:11434","defaultModel":"gemma4:12b-mlx","contextSize":32768,"maxSteps":40,"mode":"approval","theme":"light"}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(savedRaw, `"light"`) {
		t.Fatalf("unexpected settings response: %s", savedRaw)
	}

	// Invalid JSON fails explicitly.
	if _, err := svc.Call("state", `{bad json`); err == nil {
		t.Fatal("expected JSON syntax error")
	}

	// Oversized payload > 4 MiB is rejected before unmarshaling.
	oversized := strings.Repeat("a", (4<<20)+1)
	if _, err := svc.Call("state", oversized); err == nil || !strings.Contains(err.Error(), "4 MiB") {
		t.Fatalf("expected 4 MiB limit error, got %v", err)
	}

	// Cancelled context is respected via CallContext.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := svc.CallContext(ctx, "execution.images", `{}`); err == nil {
		t.Fatal("expected cancelled context error")
	}

	// Nil service returns clean error instead of panicking.
	var nilSvc *Service
	if _, err := nilSvc.Call("state", ""); err == nil {
		t.Fatal("expected nil service error")
	}
}
