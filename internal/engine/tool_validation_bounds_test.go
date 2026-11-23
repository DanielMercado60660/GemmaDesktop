package engine

import (
	"strings"
	"testing"
)

// The shipped read_file schema declares startLine as an integer from 1 to
// 2000000. Guidance must state that bound as the integer the model has to
// stay within, not in exponent notation.
func TestToolArgumentGuidanceStatesLargeIntegerBoundsExactly(t *testing.T) {
	const shipped = `{"type":"object","properties":{"startLine":{"type":"integer","minimum":1,"maximum":2000000},"lineCount":{"type":"integer","minimum":1,"maximum":500}}}`
	schema := feedbackSchema(t, shipped).Schema()
	for _, args := range []map[string]any{{"startLine": float64(0)}, {"startLine": float64(3000000)}, {"startLine": 1.5}} {
		guidance := toolArgumentGuidance("read_file", schema, args)
		if want := "startLine must be an integer from 1 to 2000000 (inclusive)"; !strings.Contains(guidance, want) {
			t.Fatalf("arguments %v: bound %q missing from %q", args, want, guidance)
		}
		if strings.Contains(guidance, "e+") {
			t.Fatalf("arguments %v: integer bound rendered in exponent notation: %q", args, guidance)
		}
	}
}
