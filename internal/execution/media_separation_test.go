package execution

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestMediaOutputMustBeSeparateFromInputReachedThroughSymlink(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS sandbox")
	}
	if _, e := os.Stat("/opt/homebrew/bin/ffprobe"); e != nil {
		t.Skip("ffprobe unavailable")
	}
	real, e := filepath.EvalSymlinks(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	link := filepath.Join(t.TempDir(), "link")
	if e = os.Symlink(real, link); e != nil {
		t.Fatal(e)
	}
	input := filepath.Join(link, "input.mp4")
	if e = os.WriteFile(input, []byte("fixture"), 0600); e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	// The output directory is the input's own directory, named through a symlink.
	_, e = RunMedia(ctx, MediaRequest{Program: "ffprobe", Input: input, OutputDir: link, Args: []string{"-version"}})
	if e == nil || !strings.Contains(e.Error(), "separate from the immutable input") {
		t.Fatalf("output directory containing the input was accepted: err=%v", e)
	}
}
