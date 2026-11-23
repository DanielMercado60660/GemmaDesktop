package execution

import (
	"strings"
	"testing"
)

// pip never continues a comment line onto the next line, so a comment ending
// in a backslash must not hide the requirement that follows it.
func TestWheelLockCommentBackslashKeepsNextRequirement(t *testing.T) {
	hash := " --hash=sha256:" + strings.Repeat("a", 64)
	for _, newline := range []string{"\n", "\r\n"} {
		lock := "# pinned wheels \\" + newline + "six==1.17.0" + hash + newline + "idna==3.10" + hash + newline
		p, e := parseWheelLock(lock)
		if e != nil || len(p) != 2 || p[0].Name != "six" || p[1].Name != "idna" {
			t.Fatalf("newline %q: comment ending in a backslash swallowed a locked requirement: %+v, %v", newline, p, e)
		}
	}
}
