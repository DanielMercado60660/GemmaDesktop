package app

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"gemmadesktop.local/app/internal/harness"
)

// A multi-byte character straddling the observation limit must not be split:
// the clipped text is persisted as JSON, which rewrites a broken sequence to
// U+FFFD, so the stored observation would no longer match the recorded one.
func TestHarnessObservationTruncatesOnRuneBoundary(t *testing.T) {
	for _, tc := range []struct {
		name   string
		prefix int
		char   string
	}{
		{"two-byte", harnessObservationTextLimit - 1, "é"},
		{"three-byte", harnessObservationTextLimit - 2, "✓"},
		{"four-byte", harnessObservationTextLimit - 1, "😀"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lead := strings.Repeat("x", tc.prefix)
			entry := harness.ToolObservation{Tool: "read_file", Content: lead + tc.char + " passed\n"}
			saved := boundHarnessObservation(entry)
			if !utf8.ValidString(saved.Content) {
				t.Fatalf("truncated observation is not valid UTF-8: tail %q", saved.Content[tc.prefix:])
			}
			if saved.Content != lead+"\n[Observation truncated]" {
				t.Fatalf("truncated observation tail = %q", saved.Content[tc.prefix:])
			}
			b, err := json.Marshal(saved)
			if err != nil {
				t.Fatal(err)
			}
			var stored harness.ToolObservation
			if err = json.Unmarshal(b, &stored); err != nil {
				t.Fatal(err)
			}
			if stored.Content != saved.Content || harness.Hash(stored) != harness.Hash(saved) {
				t.Fatalf("persisted observation differs from the recorded one: tail %q", stored.Content[tc.prefix:])
			}
		})
	}
	// A character that ends exactly at the limit is kept whole.
	whole := strings.Repeat("x", harnessObservationTextLimit-2) + "é"
	if saved := boundHarnessObservation(harness.ToolObservation{Tool: "read_file", Content: whole + "tail"}); saved.Content != whole+"\n[Observation truncated]" {
		t.Fatalf("complete character at the limit was dropped: tail %q", saved.Content[harnessObservationTextLimit-2:])
	}
}
