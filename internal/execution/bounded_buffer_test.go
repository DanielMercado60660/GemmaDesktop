package execution

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// Replacing invalid bytes with U+FFFD grows the text. When that growth pushes
// otherwise complete output past the limit, the cut must be reported: callers
// use the flag to decide whether output is complete enough to parse or trust.
func TestSnapshotReportsTruncationWhenInvalidBytesExpandPastLimit(t *testing.T) {
	raw := []byte("caf\xe9 cr\xe8me br\xfbl\xe9e END") // Latin-1, not UTF-8
	b := &BoundedBuffer{Limit: len(raw)}
	if n, err := b.Write(raw); n != len(raw) || err != nil {
		t.Fatal(n, err)
	}
	out, truncated := b.Snapshot()
	if len(out) > b.Limit || !utf8.ValidString(out) {
		t.Fatalf("invalid bounded output %q", out)
	}
	if !strings.HasSuffix(out, "END") && !truncated {
		t.Fatalf("output lost its tail without reporting truncation: %q truncated=%v", out, truncated)
	}
}

// Valid output that exactly fills the limit is complete and stays unflagged.
func TestSnapshotExactLimitValidOutputIsNotTruncated(t *testing.T) {
	raw := "café crème brûlée END"
	b := &BoundedBuffer{Limit: len(raw)}
	b.Write([]byte(raw))
	if out, truncated := b.Snapshot(); out != raw || truncated {
		t.Fatalf("got %q truncated=%v", out, truncated)
	}
}
