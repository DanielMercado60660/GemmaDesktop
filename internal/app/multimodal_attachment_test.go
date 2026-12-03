package app

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWorkspaceImageAttachmentsReachChatAndRejectNonImagesAndNonVision(t *testing.T) {
	// 1x1 transparent PNG bytes
	pngBytes, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNkYAAAAAYAAjCB0C8AAAAASUVORK5CYII=")
	if err != nil {
		t.Fatal(err)
	}

	wsDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(wsDir, "diagram.png"), pngBytes, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wsDir, "blob.bin"), []byte{0x00, 0x01, 0x02, 0x03, 0xff}, 0600); err != nil {
		t.Fatal(err)
	}

	var visionMode = true
	var capturedImages []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/version":
			_, _ = w.Write([]byte(`{"version":"0.32.3"}`))
		case "/api/tags":
			_, _ = w.Write([]byte(`{"models":[{"name":"gemma4:vision","digest":"sha256:` + strings.Repeat("a", 64) + `","size":1024}]}`))
		case "/api/show":
			caps := `["completion","vision"]`
			if !visionMode {
				caps = `["completion","tools"]`
			}
			_, _ = w.Write([]byte(`{"capabilities":` + caps + `,"parameters":"temperature 0.2"}`))
		case "/api/chat":
			var req struct {
				Messages []struct {
					Role    string   `json:"role"`
					Content string   `json:"content"`
					Images  []string `json:"images"`
				} `json:"messages"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			for _, m := range req.Messages {
				if len(m.Images) > 0 {
					capturedImages = append(capturedImages, m.Images...)
				}
			}
			_, _ = w.Write([]byte(`{"model":"gemma4:vision","message":{"role":"assistant","content":"Saw the image."},"done":true,"done_reason":"stop","prompt_eval_count":10,"eval_count":5}` + "\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c, err := Open(filepath.Join(t.TempDir(), "data"))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := c.Call(t.Context(), "settings.save", Doc{"ollamaUrl": srv.URL, "defaultModel": "gemma4:vision"}); err != nil {
		t.Fatal(err)
	}
	c.RefreshModels()
	ws := callIntegration(t, c, "workspace.add", Doc{"path": wsDir})
	sess := callIntegration(t, c, "session.create", Doc{"workspaceId": ws["id"], "title": "Image test"})

	// Valid PNG image attachment succeeds and delivers base64 payload to /api/chat.
	res := callIntegration(t, c, "run.start", Doc{
		"sessionId":   sess["id"],
		"prompt":      "Describe the image",
		"attachments": []any{"diagram.png"},
	})
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		r, err := c.Store.Get("run", str(res, "id"))
		if err == nil && !active(str(r, "status")) {
			if r["status"] != "completed" {
				t.Fatalf("run failed: %+v", r)
			}
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if len(capturedImages) != 1 || capturedImages[0] != base64.StdEncoding.EncodeToString(pngBytes) {
		t.Fatalf("unexpected image payload delivered to Ollama: %v", capturedImages)
	}

	// Non-image binary file is still rejected cleanly.
	if _, err := c.Call(t.Context(), "run.start", Doc{
		"sessionId":   sess["id"],
		"prompt":      "Inspect blob",
		"attachments": []any{"blob.bin"},
	}); err == nil {
		t.Fatal("expected binary non-image attachment to fail")
	}

	// Model that advertises capabilities without "vision" rejects image attachments.
	visionMode = false
	c.RefreshModels()
	if _, err := c.Call(t.Context(), "run.start", Doc{
		"sessionId":   sess["id"],
		"prompt":      "Inspect png without vision",
		"attachments": []any{"diagram.png"},
	}); err == nil || !strings.Contains(err.Error(), "vision") {
		t.Fatalf("expected non-vision model rejection, got %v", err)
	}
}
