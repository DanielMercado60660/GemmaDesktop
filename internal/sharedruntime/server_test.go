package sharedruntime

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gemmadesktop.local/app/internal/store"
)

type runtimeFixture struct {
	ctx    context.Context
	review func(context.Context, string) (any, error)
	owner  string
}

func (b *runtimeFixture) Context() context.Context { return b.ctx }
func (*runtimeFixture) SharedRuntimeStatus() store.Doc {
	return store.Doc{"ollamaAvailable": true}
}
func (b *runtimeFixture) SharedRuntimeReview(ctx context.Context, text string) (any, error) {
	if b.review != nil {
		return b.review(ctx, text)
	}
	return store.Doc{"content": text}, nil
}
func (*runtimeFixture) PendingSharedApprovals() ([]store.Doc, error) {
	return []store.Doc{{"id": "pending", "status": "pending"}}, nil
}
func (b *runtimeFixture) RespondSharedApproval(id, owner string, allow bool) (any, error) {
	if b.owner != "" || id != "pending" || allow {
		return nil, errors.New("unexpected or duplicate decision")
	}
	b.owner = owner
	return store.Doc{"id": id, "status": "denied", "resolvedBy": owner}, nil
}

func testCredentials(t *testing.T) (Credentials, string, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "credentials.json")
	if err := CreateCredentials(path); err != nil {
		t.Fatal(err)
	}
	if err := CreateCredentials(path); !errors.Is(err, os.ErrExist) {
		t.Fatalf("credential creation must preserve an existing file: %v", err)
	}
	credentials, err := LoadCredentials(path)
	if err != nil {
		t.Fatal(err)
	}
	var entries []credentialEntry
	data, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(data, &entries) != nil || len(entries) != 2 {
		t.Fatalf("could not read fixture credentials: %v", err)
	}
	return credentials, entries[0].Token, entries[1].Token
}

func TestSharedRuntimeCredentialsRejectBroadPermissionsAndConflicts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "credentials.json")
	if err := CreateCredentials(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadCredentials(path); err == nil {
		t.Fatal("accepted public credential permissions")
	}
	if err := os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range [][]credentialEntry{
		{{identity: identity{ID: "owner-a", Owner: true}, Token: strings.Repeat("01", 32)}, {identity: identity{ID: "owner-b", Owner: true}, Token: strings.Repeat("02", 32)}},
		{{identity: identity{ID: "owner-a", Owner: true}, Token: strings.Repeat("01", 32)}, {identity: identity{ID: "client"}, Token: strings.Repeat("01", 32)}},
	} {
		encoded, err := json.Marshal(invalid)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, encoded, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadCredentials(path); err == nil {
			t.Fatal("accepted conflicting credentials")
		}
	}
}

func TestSharedRuntimeAuthenticatesAndLimitsClientAuthority(t *testing.T) {
	credentials, ownerToken, clientToken := testCredentials(t)
	backend := &runtimeFixture{ctx: t.Context()}
	handler := newHandler("127.0.0.1:8999", credentials, backend)
	request := func(method, path, token, body string) *http.Request {
		r := httptest.NewRequestWithContext(t.Context(), method, "http://127.0.0.1:8999"+path, strings.NewReader(body))
		r.RemoteAddr = "127.0.0.1:50000"
		r.Header.Set("Content-Type", "application/json")
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		return r
	}
	run := func(r *http.Request, status int, contains string) {
		t.Helper()
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != status || !strings.Contains(w.Body.String(), contains) {
			t.Fatalf("%s %s = %d %q, want %d and %q", r.Method, r.URL.Path, w.Code, w.Body.String(), status, contains)
		}
	}
	run(request(http.MethodGet, "/v1/status", "", ""), 401, "authentication")
	run(request(http.MethodGet, "/v1/status", clientToken, ""), 200, `"id":"client","owner":false`)
	run(request(http.MethodGet, "/v1/status", ownerToken, ""), 200, `"id":"owner","owner":true`)
	fromBrowser := request(http.MethodGet, "/v1/status", ownerToken, "")
	fromBrowser.Header.Set("Origin", "http://127.0.0.1:8999")
	run(fromBrowser, 403, "loopback")
	wrongHost := request(http.MethodGet, "/v1/status", ownerToken, "")
	wrongHost.Host = "localhost:8999"
	run(wrongHost, 403, "loopback")
	run(request(http.MethodGet, "/v1/approvals", clientToken, ""), 403, "owner")
	run(request(http.MethodPost, "/v1/approvals", clientToken, `{"id":"pending","allow":false}`), 403, "owner")
	run(request(http.MethodPost, "/v1/approvals", ownerToken, `{"id":"pending"}`), 400, "explicit allow")
	run(request(http.MethodPost, "/v1/approvals", ownerToken, `{"id":"pending","allow":false,"scope":"run_file"}`), 400, "Invalid JSON")
	run(request(http.MethodGet, "/v1/approvals", ownerToken, ""), 200, `"id":"pending"`)
	run(request(http.MethodPost, "/v1/approvals", ownerToken, `{"id":"pending","allow":false}`), 200, `"resolvedBy":"owner"`)
	run(request(http.MethodPost, "/v1/approvals", ownerToken, `{"id":"pending","allow":false}`), 409, "no longer pending")
	run(request(http.MethodPost, "/v1/review", clientToken, `{"text":"review this"}`), 200, "review this")
	run(request(http.MethodPost, "/v1/review", clientToken, `{"text":"x","sessionId":"other"}`), 400, "Invalid JSON")
	run(request(http.MethodPost, "/v1/review", clientToken, `{"text":"x"}{}`), 400, "Invalid JSON")
	run(request(http.MethodPost, "/v1/review", clientToken, `{"text":"x"}`+strings.Repeat(" ", 256<<10)), 413, "too large")
	run(request(http.MethodPost, "/api/call", ownerToken, `{"method":"state"}`), 404, "Unknown")
}

func TestSharedRuntimeLoopbackRestartAndCancellation(t *testing.T) {
	credentials, _, clientToken := testCredentials(t)
	backend := &runtimeFixture{ctx: t.Context()}
	started, canceled := make(chan struct{}), make(chan struct{})
	backend.review = func(ctx context.Context, _ string) (any, error) {
		close(started)
		<-ctx.Done()
		close(canceled)
		return nil, ctx.Err()
	}
	if unexpected, err := Start("0.0.0.0:0", credentials, backend); err == nil {
		unexpected.Close()
		t.Fatal("accepted a non-loopback listener")
	}
	server, err := Start("127.0.0.1:0", credentials, backend)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	client := &http.Client{Timeout: 5 * time.Second}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+server.Addr+"/v1/review", strings.NewReader(`{"text":"cancel this review"}`))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+clientToken)
	request.Header.Set("Content-Type", "application/json")
	done := make(chan error, 1)
	go func() {
		response, err := client.Do(request)
		if response != nil {
			response.Body.Close()
		}
		done <- err
	}()
	wait := func(message string, ch <-chan struct{}) {
		t.Helper()
		select {
		case <-ch:
		case <-time.After(5 * time.Second):
			t.Fatal(message)
		}
	}
	wait("review did not reach the backend", started)
	cancel()
	wait("client disconnect did not cancel the backend", canceled)
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("unexpected cancellation result: %v", err)
	}
	if err := server.Close(); err != nil {
		t.Fatal(err)
	}
	if err := <-server.Done; err != nil {
		t.Fatal(err)
	}
	restarted, err := Start(server.Addr, credentials, backend)
	if err != nil {
		t.Fatal(err)
	}
	defer restarted.Close()
	status, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+restarted.Addr+"/v1/status", nil)
	if err != nil {
		t.Fatal(err)
	}
	status.Header.Set("Authorization", "Bearer "+clientToken)
	response, err := client.Do(status)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("registered client could not connect after restart: %d", response.StatusCode)
	}
}
