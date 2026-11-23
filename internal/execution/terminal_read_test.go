package execution

import (
	"strings"
	"testing"
)

// An exited terminal's retained scrollback is still read in 64 KiB pages. A
// page boundary inside a multibyte character must not split that character,
// because the bytes that complete it are already buffered.
func TestTerminalReadDoesNotSplitRuneAtPageBoundaryAfterExit(t *testing.T) {
	const page = 64 << 10
	want := strings.Repeat("a", page-1) + "é" + "tail"
	m := NewTerminalManager(nil)
	m.sessions["t"] = &terminalSession{info: TerminalInfo{ID: "t", Running: false, ExitCode: 0}, output: []byte(want), done: make(chan struct{})}
	var got strings.Builder
	offset := int64(0)
	for range 4 {
		out, err := m.Read("t", offset)
		if err != nil {
			t.Fatal(err)
		}
		if out.Offset == offset {
			break
		}
		got.WriteString(out.Data)
		offset = out.Offset
	}
	if offset != int64(len(want)) {
		t.Fatalf("read stopped at offset %d, want %d", offset, len(want))
	}
	if got.String() != want {
		t.Fatalf("paged output corrupted a multibyte character at the page boundary: got tail %q, want tail %q", got.String()[page-3:], want[page-3:])
	}
}

// The last bytes of an exited terminal can be a genuinely incomplete character;
// those must still be delivered (as a replacement) rather than withheld forever.
func TestTerminalReadDeliversTrailingIncompleteRuneAfterExit(t *testing.T) {
	raw := append([]byte("ok"), 0xc3)
	m := NewTerminalManager(nil)
	m.sessions["t"] = &terminalSession{info: TerminalInfo{ID: "t", Running: false}, output: raw, done: make(chan struct{})}
	out, err := m.Read("t", 0)
	if err != nil {
		t.Fatal(err)
	}
	if out.Offset != int64(len(raw)) || out.Data != "ok�" {
		t.Fatalf("got offset %d data %q", out.Offset, out.Data)
	}
}
