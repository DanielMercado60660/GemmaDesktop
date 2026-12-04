package app

import (
	"testing"

	"gemmadesktop.local/app/internal/store"
)

func TestSessionModelCreateSaveAndReopen(t *testing.T) {
	c := milestoneCore(t)
	for _, workspaceID := range []string{"workspace", "other-workspace"} {
		if err := c.Store.Put("workspace", Doc{"id": workspaceID}); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.Store.Put("session", Doc{"id": "existing", "workspaceId": "workspace", "title": "Older chat"}); err != nil {
		t.Fatal(err)
	}

	call := func(core *Core, method string, params Doc) Doc {
		t.Helper()
		result, err := core.Call(t.Context(), method, params)
		if err != nil {
			t.Fatalf("%s: %v", method, err)
		}
		return obj(result)
	}
	read := func(core *Core, id string) Doc {
		t.Helper()
		return obj(call(core, "session.get", Doc{"id": id})["session"])
	}
	checkChoice := func(session Doc, model, runtimeID string) {
		t.Helper()
		choice := obj(session["chatModel"])
		if str(choice, "model") != model || str(choice, "runtimeId") != runtimeID {
			t.Fatalf("chat %q model = %v, want %s on %s", str(session, "id"), session["chatModel"], model, runtimeID)
		}
	}
	checkDefault := func(session Doc) {
		t.Helper()
		if _, ok := session["chatModel"]; ok {
			t.Fatalf("chat %q has a stored override: %v", str(session, "id"), session["chatModel"])
		}
	}

	checkDefault(read(c, "existing"))
	blank := call(c, "session.create", Doc{"workspaceId": "workspace"})
	checkDefault(blank)
	created := call(c, "session.create", Doc{
		"workspaceId": "workspace",
		"chatModel":   Doc{"model": "gemma4:26b-mlx", "runtimeId": "ollama-default"},
	})
	checkChoice(created, "gemma4:26b-mlx", "ollama-default")
	updated := call(c, "session.model.save", Doc{
		"sessionId":   "existing",
		"workspaceId": "workspace",
		"chatModel":   Doc{"model": "gemma-4-e4b", "runtimeId": "managed-test"},
	})
	checkChoice(updated, "gemma-4-e4b", "managed-test")
	if str(updated, "title") != "Older chat" {
		t.Fatalf("saving the model changed the session title: %v", updated)
	}

	for _, test := range []struct {
		name   string
		params Doc
	}{
		{"missing choice", Doc{"sessionId": "existing", "workspaceId": "workspace"}},
		{"blank model", Doc{"sessionId": "existing", "workspaceId": "workspace", "chatModel": Doc{"model": "", "runtimeId": "ollama-default"}}},
		{"wrong workspace", Doc{"sessionId": "existing", "workspaceId": "other-workspace", "chatModel": nil}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := c.Call(t.Context(), "session.model.save", test.params); err == nil {
				t.Fatal("accepted an invalid model update")
			}
		})
	}

	storePath := c.Store.Path
	if err := c.Store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := store.Open(storePath)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	reader := &Core{Store: reopened}
	checkDefault(read(reader, str(blank, "id")))
	checkChoice(read(reader, str(created, "id")), "gemma4:26b-mlx", "ollama-default")
	checkChoice(read(reader, "existing"), "gemma-4-e4b", "managed-test")
	reset := call(reader, "session.model.save", Doc{"sessionId": "existing", "workspaceId": "workspace", "chatModel": nil})
	checkDefault(reset)
	checkDefault(read(reader, "existing"))
	checkChoice(read(reader, str(created, "id")), "gemma4:26b-mlx", "ollama-default")
}
