package harness

import "testing"

// The export contract redacts the app data root from metadata and traces. Tool
// observations are free-form documents, so a path can sit inside a string
// array (for example an argv-style argument) as well as directly under a key.
func TestRedactExportRedactsAppRootInsideStringArrays(t *testing.T) {
	root := "/Users/someone/Library/Application Support/GemmaDesktop"
	journal := root + "/execution/commands/cmd-1/publication/journal.json"
	call := map[string]any{
		"content":   journal,
		"arguments": map[string]any{"command": []any{"cat", journal}},
		"data":      map[string]any{"nested": []any{[]any{journal}}},
	}
	doc := map[string]any{"trials": []any{map[string]any{"result": map[string]any{"toolCalls": []any{call}}}}}
	redactExport(doc, root)
	want := "[APP_DATA]/execution/commands/cmd-1/publication/journal.json"
	if got := call["content"]; got != want {
		t.Fatalf("keyed string was not redacted: %v", got)
	}
	argv := call["arguments"].(map[string]any)["command"].([]any)
	if argv[0] != "cat" || argv[1] != want {
		t.Fatalf("app data root leaked through a string array: %v", argv)
	}
	nested := call["data"].(map[string]any)["nested"].([]any)[0].([]any)
	if nested[0] != want {
		t.Fatalf("app data root leaked through a nested string array: %v", nested)
	}
}
