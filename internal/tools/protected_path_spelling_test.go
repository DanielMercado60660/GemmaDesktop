package tools

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gemmadesktop.local/app/internal/execution"
)

// A task-protected file stays protected however the model spells its path:
// the workspace cleans "./tests/x", "tests//x" and "tests/./x" to the same file.
func TestTaskProtectedPathCannotBeReachedByUncleanSpelling(t *testing.T) {
	for _, spelling := range []string{"./tests/test_public.py", "tests//test_public.py", "tests/./test_public.py", "tests/test_public.py/"} {
		for _, tool := range []string{"write_file", "edit_file", "delete_file", "move_file", "move_destination"} {
			t.Run(tool+" "+spelling, func(t *testing.T) {
				root := t.TempDir()
				if err := os.Mkdir(filepath.Join(root, "tests"), 0700); err != nil {
					t.Fatal(err)
				}
				protected := filepath.Join(root, "tests", "test_public.py")
				if err := os.WriteFile(protected, []byte("assert True\n"), 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(root, "notes.txt"), []byte("notes\n"), 0600); err != nil {
					t.Fatal(err)
				}
				approvals := 0
				m, err := New(root, Options{ArtifactDir: t.TempDir(), Verification: &execution.VerificationContract{Command: []string{"python3"}, ProtectedPaths: []string{"tests/test_public.py"}}, Approve: func(context.Context, Approval) error { approvals++; return nil }})
				if err != nil {
					t.Fatal(err)
				}
				defer m.Close()
				for _, name := range []string{"tests/test_public.py", "notes.txt"} {
					if _, err = m.Execute(t.Context(), "read_file", map[string]any{"path": name}); err != nil {
						t.Fatal(err)
					}
				}
				name, args := tool, map[string]any{"path": spelling}
				switch tool {
				case "write_file":
					args["content"] = "assert False\n"
				case "edit_file":
					args["oldText"], args["newText"] = "True", "False"
				case "move_file":
					args["destination"] = "tests/moved.py"
				case "move_destination":
					if err = os.Remove(protected); err != nil {
						t.Fatal(err)
					}
					name, args = "move_file", map[string]any{"path": "notes.txt", "destination": spelling}
				}
				_, err = m.Execute(t.Context(), name, args)
				got, readErr := os.ReadFile(protected)
				if tool == "move_destination" {
					if !os.IsNotExist(readErr) {
						t.Fatalf("protected path was created with %q (err=%v approvals=%d)", got, err, approvals)
					}
				} else if readErr != nil || string(got) != "assert True\n" {
					t.Fatalf("protected file changed to %q (read error %v; err=%v approvals=%d)", got, readErr, err, approvals)
				}
				if err == nil || !strings.Contains(err.Error(), "protected by the task contract") || approvals != 0 {
					t.Fatalf("err=%v approvals=%d", err, approvals)
				}
			})
		}
	}
}
