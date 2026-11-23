package mcp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"gemmadesktop.local/app/internal/execution"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestReconnectReplacesSessionWhoseServerIsGone(t *testing.T) {
	fixture := func() *httptest.Server {
		s := sdk.NewServer(&sdk.Implementation{Name: "Gemma fixture", Version: "1"}, nil)
		s.AddTool(&sdk.Tool{Name: "echo", Description: "Fixture echo", InputSchema: map[string]any{"type": "object"}}, func(context.Context, *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
			return &sdk.CallToolResult{}, nil
		})
		return httptest.NewServer(sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return s }, nil))
	}
	approve := func(context.Context, execution.Approval) error { return nil }
	m := NewManager()
	defer m.Close()
	root := t.TempDir()
	first := fixture()
	config := Config{ID: "fixture", Name: "Fixture", Transport: "streamable-http", URL: first.URL, Enabled: true}
	if _, err := m.Connect(context.Background(), config, root, approve); err != nil {
		first.Close()
		t.Fatal(err)
	}
	// The server behind the existing session goes away, so that session can no
	// longer be closed cleanly.
	first.CloseClientConnections()
	first.Close()
	second := fixture()
	defer second.Close()
	defer m.Close() // Sessions end before the fixture waits for their streams.
	config.URL = second.URL
	server, err := m.Connect(context.Background(), config, root, approve)
	if err != nil {
		t.Fatalf("reconnect refused because the dead session could not be closed: %v", err)
	}
	if len(server.Tools) != 1 {
		t.Fatalf("reconnect discovery %+v", server)
	}
	if listed := m.List(); len(listed) != 1 || listed[0].URL != second.URL {
		t.Fatalf("replacement connection not registered: %+v", listed)
	}
}
