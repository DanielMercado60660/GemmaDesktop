package sharedruntime

import (
	"context"
	"encoding/json"
	"errors"
	"mime"
	"net"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"gemmadesktop.local/app/internal/store"
)

type Backend interface {
	Context() context.Context
	SharedRuntimeStatus() store.Doc
	SharedRuntimeReview(context.Context, string) (any, error)
	PendingSharedApprovals() ([]store.Doc, error)
	RespondSharedApproval(id, owner string, allow bool) (any, error)
}

type Server struct {
	Addr string
	Done <-chan error
	http *http.Server
}

// Start binds an authenticated service to a literal loopback address. It uses
// the supplied Core, whose data lock gives the desktop or daemon one owner.
func Start(addr string, credentials Credentials, backend Backend) (*Server, error) {
	host, _, err := net.SplitHostPort(addr)
	if err != nil || !net.ParseIP(host).IsLoopback() {
		return nil, errors.New("Shared runtime must bind a loopback IP address")
	}
	if len(credentials.entries) == 0 {
		return nil, errors.New("Shared runtime credentials are required")
	}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	bound := listener.Addr().String()
	httpServer := &http.Server{
		Handler:           newHandler(bound, credentials, backend),
		BaseContext:       func(net.Listener) context.Context { return backend.Context() },
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      135 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}
	done := make(chan error, 1)
	go func() {
		err := httpServer.Serve(listener)
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		done <- err
		close(done)
	}()
	return &Server{Addr: bound, Done: done, http: httpServer}, nil
}

func (s *Server) Close() error { return s.http.Close() }

func newHandler(host string, credentials Credentials, backend Backend) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		peer, _, peerErr := net.SplitHostPort(r.RemoteAddr)
		if r.Host != host || r.Header.Get("Origin") != "" || peerErr != nil || !net.ParseIP(peer).IsLoopback() {
			writeError(w, http.StatusForbidden, "Only direct loopback clients are admitted")
			return
		}
		principal, ok := credentials.authenticate(r.Header.Get("Authorization"))
		if !ok || len(r.Header.Values("Authorization")) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="GemmaDesktop"`)
			writeError(w, http.StatusUnauthorized, "Bearer authentication required")
			return
		}
		switch r.URL.Path {
		case "/v1/status":
			if !requireMethod(w, r, http.MethodGet) {
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"client": principal, "runtime": backend.SharedRuntimeStatus()})
		case "/v1/review":
			if !requireMethod(w, r, http.MethodPost) {
				return
			}
			review(w, r, backend)
		case "/v1/approvals":
			if !principal.Owner {
				writeError(w, http.StatusForbidden, "Only the local runtime owner can read approvals")
				return
			}
			approvals(w, r, backend, principal.ID)
		default:
			writeError(w, http.StatusNotFound, "Unknown shared runtime operation")
		}
	})
}

func review(w http.ResponseWriter, r *http.Request, backend Backend) {
	var input struct {
		Text string `json:"text"`
	}
	if !readJSON(w, r, 256<<10, &input) {
		return
	}
	if len(input.Text) > 32<<10 || !utf8.ValidString(input.Text) || strings.ContainsRune(input.Text, 0) || strings.TrimSpace(input.Text) == "" {
		writeError(w, http.StatusBadRequest, "Supply between 1 byte and 32 KiB of readable review text")
		return
	}
	result, err := backend.SharedRuntimeReview(r.Context(), input.Text)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "Local review could not complete")
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func approvals(w http.ResponseWriter, r *http.Request, backend Backend, owner string) {
	switch r.Method {
	case http.MethodGet:
		pending, err := backend.PendingSharedApprovals()
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, "The approval inbox could not be loaded")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"approvals": pending})
	case http.MethodPost:
		var input struct {
			ID    string `json:"id"`
			Allow *bool  `json:"allow"`
		}
		if !readJSON(w, r, 8<<10, &input) {
			return
		}
		if !validIdentity(input.ID) || input.Allow == nil {
			writeError(w, http.StatusBadRequest, "An approval ID and explicit allow decision are required")
			return
		}
		result, err := backend.RespondSharedApproval(input.ID, owner, *input.Allow)
		if err != nil {
			writeError(w, http.StatusConflict, "This approval is no longer pending")
			return
		}
		writeJSON(w, http.StatusOK, result)
	default:
		w.Header().Set("Allow", "GET, POST")
		writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

func requireMethod(w http.ResponseWriter, r *http.Request, method string) bool {
	if r.Method == method {
		return true
	}
	w.Header().Set("Allow", method)
	writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
	return false
}

func readJSON(w http.ResponseWriter, r *http.Request, limit int64, value any) bool {
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		writeError(w, http.StatusUnsupportedMediaType, "A JSON body is required")
		return false
	}
	if err := decodeOne(http.MaxBytesReader(w, r.Body, limit), value); err != nil {
		var sizeErr *http.MaxBytesError
		if errors.As(err, &sizeErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "Request is too large")
		} else {
			writeError(w, http.StatusBadRequest, "Invalid JSON request")
		}
		return false
	}
	return true
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
