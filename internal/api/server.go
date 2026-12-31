// Package api exposes Open Turkey's core as HTTP/JSON over a Unix socket.
//
// The consumer is the GUI, which runs as a regular user and cannot touch
// /etc/hosts, iptables, etc. The daemon (root) receives the requests and runs
// the same rules as the CLI via internal/core.
//
// Permissions: the socket is created with mode 0666, mirroring the project's
// current policy — the rule in /etc/sudoers.d/open-turkey already lets ANY
// user run open-turkey-bin as root. The caller's UID is logged (via
// SO_PEERCRED) on every state-changing operation.
package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/achrafthegeek/open-turkey-gui/internal/core"
	"github.com/achrafthegeek/open-turkey-gui/pkg/model"
)

// ChallengeTTL is how long an issued unlock challenge stays valid.
const ChallengeTTL = 15 * time.Minute

// maxBody caps the size of request bodies.
const maxBody = 1 << 20

// Server serves the API.
type Server struct {
	svc *core.Service
	now func() time.Time

	mu         sync.Mutex
	challenges map[string]pending // keyed by block name: one challenge at a time
	httpSrv    *http.Server
}

type pending struct {
	id      string
	text    string
	expires time.Time
}

// New creates the API server on top of the core service.
func New(svc *core.Service) *Server {
	return &Server{svc: svc, now: time.Now, challenges: map[string]pending{}}
}

// Listen creates the Unix socket at path (removing a stale socket, if any).
func Listen(path string) (net.Listener, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return nil, fmt.Errorf("failed to create socket directory: %w", err)
	}
	if fi, err := os.Lstat(path); err == nil {
		if fi.Mode()&os.ModeSocket == 0 {
			return nil, fmt.Errorf("'%s' exists and is not a socket", path)
		}
		os.Remove(path)
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, fmt.Errorf("failed to listen on '%s': %w", path, err)
	}
	if err := os.Chmod(path, 0666); err != nil {
		ln.Close()
		return nil, fmt.Errorf("failed to set socket permissions: %w", err)
	}
	return ln, nil
}

// Serve handles connections until Shutdown is called.
func (s *Server) Serve(ln net.Listener) error {
	s.httpSrv = &http.Server{
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ConnContext:       withPeerUID,
	}
	err := s.httpSrv.Serve(ln)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// Shutdown stops the server gracefully.
func (s *Server) Shutdown(ctx context.Context) error {
	if s.httpSrv == nil {
		return nil
	}
	return s.httpSrv.Shutdown(ctx)
}

// Handler returns the HTTP router (exported for tests with httptest).
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /v1/status", func(w http.ResponseWriter, r *http.Request) {
		st, err := s.svc.Status()
		respond(w, st, err)
	})

	mux.HandleFunc("POST /v1/blocks", func(w http.ResponseWriter, r *http.Request) {
		var req model.CreateBlockRequest
		if !decode(w, r, &req) {
			return
		}
		respondCreated(w, s.svc.CreateBlock(req.Name))
	})
	mux.HandleFunc("GET /v1/blocks/{name}", func(w http.ResponseWriter, r *http.Request) {
		b, err := s.svc.GetBlock(r.PathValue("name"))
		respond(w, b, err)
	})
	mux.HandleFunc("DELETE /v1/blocks/{name}", func(w http.ResponseWriter, r *http.Request) {
		respondNoContent(w, s.svc.RemoveBlock(r.PathValue("name")))
	})

	listHandler := func(fn func(string, []string) error) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			var req model.ListRequest
			if !decode(w, r, &req) {
				return
			}
			respondNoContent(w, fn(r.PathValue("name"), req.Items))
		}
	}
	mux.HandleFunc("POST /v1/blocks/{name}/sites", listHandler(s.svc.AddSites))
	mux.HandleFunc("DELETE /v1/blocks/{name}/sites", listHandler(s.svc.RemoveSites))
	mux.HandleFunc("POST /v1/blocks/{name}/apps", listHandler(s.svc.AddApps))
	mux.HandleFunc("DELETE /v1/blocks/{name}/apps", listHandler(s.svc.RemoveApps))
	mux.HandleFunc("POST /v1/blocks/{name}/youtube", listHandler(s.svc.AddYouTube))
	mux.HandleFunc("DELETE /v1/blocks/{name}/youtube", listHandler(s.svc.RemoveYouTube))

	mux.HandleFunc("POST /v1/blocks/{name}/start", func(w http.ResponseWriter, r *http.Request) {
		var req model.StartRequest
		if !decode(w, r, &req) {
			return
		}
		respondNoContent(w, s.svc.Start(r.PathValue("name"), req))
	})
	mux.HandleFunc("POST /v1/blocks/{name}/stop", func(w http.ResponseWriter, r *http.Request) {
		respondNoContent(w, s.svc.Stop(r.PathValue("name")))
	})
	mux.HandleFunc("POST /v1/blocks/{name}/unlock/challenge", s.handleChallenge)
	mux.HandleFunc("POST /v1/blocks/{name}/unlock", s.handleUnlock)

	redirectURLs := func(fn func([]string) error) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			var req model.ListRequest
			if !decode(w, r, &req) {
				return
			}
			respondNoContent(w, fn(req.Items))
		}
	}
	mux.HandleFunc("POST /v1/redirect/urls", redirectURLs(s.svc.AddRedirectURLs))
	mux.HandleFunc("DELETE /v1/redirect/urls", redirectURLs(s.svc.RemoveRedirectURLs))
	mux.HandleFunc("PUT /v1/redirect/random", func(w http.ResponseWriter, r *http.Request) {
		var req model.RedirectRandomRequest
		if !decode(w, r, &req) {
			return
		}
		respondNoContent(w, s.svc.SetRedirectRandom(req.Random))
	})

	mux.HandleFunc("GET /v1/schedules", func(w http.ResponseWriter, r *http.Request) {
		list, err := s.svc.ListSchedules()
		if list == nil {
			list = []model.Schedule{}
		}
		respond(w, list, err)
	})
	mux.HandleFunc("POST /v1/schedules", func(w http.ResponseWriter, r *http.Request) {
		var req model.Schedule
		if !decode(w, r, &req) {
			return
		}
		id, err := s.svc.CreateSchedule(req)
		if err != nil {
			writeError(w, err)
			return
		}
		req.ID = id
		if !req.Locked {
			req.LockChars = 0
		}
		writeJSON(w, http.StatusCreated, req)
	})
	mux.HandleFunc("DELETE /v1/schedules/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, model.APIError{Code: model.ErrInvalid, Message: "invalid ID"})
			return
		}
		respondNoContent(w, s.svc.DeleteSchedule(id))
	})
	// A locked schedule is removed by completing a typing challenge.
	mux.HandleFunc("POST /v1/schedules/{id}/unlock/challenge", func(w http.ResponseWriter, r *http.Request) {
		id, ok := scheduleID(w, r)
		if !ok {
			return
		}
		s.issueChallenge(w, scheduleKey(id), func() (string, error) { return s.svc.NewScheduleChallenge(id) })
	})
	mux.HandleFunc("POST /v1/schedules/{id}/unlock", func(w http.ResponseWriter, r *http.Request) {
		id, ok := scheduleID(w, r)
		if !ok {
			return
		}
		s.checkChallenge(w, r, scheduleKey(id), func(text, input string) (model.UnlockResult, error) {
			return s.svc.UnlockSchedule(id, text, input)
		})
	})

	return logMutations(mux)
}

func scheduleID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, model.APIError{Code: model.ErrInvalid, Message: "invalid ID"})
		return 0, false
	}
	return id, true
}

// scheduleKey is the challenges map key of a schedule. Names starting with ':'
// are reserved, so it can't clash with a block's.
func scheduleKey(id int64) string {
	return ":schedule/" + strconv.FormatInt(id, 10)
}

// handleChallenge generates a challenge for the block and keeps it in memory.
// A new request replaces the previous challenge for the same block.
func (s *Server) handleChallenge(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	s.issueChallenge(w, name, func() (string, error) { return s.svc.NewChallenge(name) })
}

// issueChallenge generates a challenge and keeps it in memory under key.
func (s *Server) issueChallenge(w http.ResponseWriter, key string, gen func() (string, error)) {
	text, err := gen()
	if err != nil {
		writeError(w, err)
		return
	}
	id, err := randomID()
	if err != nil {
		writeError(w, err)
		return
	}
	exp := s.now().Add(ChallengeTTL)

	s.mu.Lock()
	s.gcLocked()
	s.challenges[key] = pending{id: id, text: text, expires: exp}
	s.mu.Unlock()

	writeJSON(w, http.StatusOK, model.Challenge{ID: id, Text: text, Length: len(text), ExpiresAt: exp})
}

// handleUnlock checks the typed text against the stored challenge.
// The challenge is consumed on any attempt (single use), as in the CLI.
func (s *Server) handleUnlock(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	s.checkChallenge(w, r, name, func(text, input string) (model.UnlockResult, error) {
		return s.svc.Unlock(name, text, input)
	})
}

// checkChallenge consumes the challenge stored under key and passes it, with
// the typed text, to verify.
func (s *Server) checkChallenge(w http.ResponseWriter, r *http.Request, key string,
	verify func(text, input string) (model.UnlockResult, error)) {
	var req model.UnlockRequest
	if !decode(w, r, &req) {
		return
	}

	s.mu.Lock()
	p, ok := s.challenges[key]
	valid := ok && p.id == req.ID && s.now().Before(p.expires)
	if ok && p.id == req.ID {
		delete(s.challenges, key)
	}
	s.mu.Unlock()

	if !valid {
		writeJSON(w, http.StatusForbidden, model.APIError{
			Code:    model.ErrChallengeFailed,
			Message: "challenge expired or invalid; request a new one",
		})
		return
	}

	res, err := verify(p.text, req.Input)
	respond(w, res, err)
}

func (s *Server) gcLocked() {
	now := s.now()
	for k, p := range s.challenges {
		if !now.Before(p.expires) {
			delete(s.challenges, k)
		}
	}
}

func randomID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// ============================================================================
// Responses
// ============================================================================

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		writeJSON(w, http.StatusBadRequest, model.APIError{
			Code: model.ErrInvalid, Message: "invalid JSON: " + err.Error(),
		})
		return false
	}
	return true
}

func respond(w http.ResponseWriter, v any, err error) {
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func respondNoContent(w http.ResponseWriter, err error) {
	if err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func respondCreated(w http.ResponseWriter, err error) {
	if err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusCreated)
}

func writeError(w http.ResponseWriter, err error) {
	code := core.CodeOf(err)
	status := http.StatusInternalServerError
	switch code {
	case model.ErrNotFound:
		status = http.StatusNotFound
	case model.ErrInvalid, model.ErrUnsafeAppName:
		status = http.StatusBadRequest
	case model.ErrChallengeFailed:
		status = http.StatusForbidden
	case model.ErrAlreadyExists, model.ErrAlreadyActive, model.ErrNotActive,
		model.ErrLocked, model.ErrNotLocked, model.ErrEmptyBlock, model.ErrBlockActive:
		status = http.StatusConflict
	}
	if status == http.StatusInternalServerError {
		log.Printf("api: internal error: %v", err)
	}
	writeJSON(w, status, model.APIError{Code: code, Message: err.Error()})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

// ============================================================================
// Logging with the caller's UID (SO_PEERCRED)
// ============================================================================

type ctxKey struct{}

// withPeerUID reads the credentials of the process on the other end of the Unix socket.
func withPeerUID(ctx context.Context, c net.Conn) context.Context {
	uc, ok := c.(*net.UnixConn)
	if !ok {
		return ctx
	}
	raw, err := uc.SyscallConn()
	if err != nil {
		return ctx
	}
	var cred *syscall.Ucred
	raw.Control(func(fd uintptr) {
		cred, _ = syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
	})
	if cred == nil {
		return ctx
	}
	return context.WithValue(ctx, ctxKey{}, *cred)
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

// logMutations logs every state-changing operation to the journal.
func logMutations(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			next.ServeHTTP(w, r)
			return
		}
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		who := "uid=?"
		if cred, ok := r.Context().Value(ctxKey{}).(syscall.Ucred); ok {
			who = fmt.Sprintf("uid=%d pid=%d", cred.Uid, cred.Pid)
		}
		log.Printf("api: %s %s %s -> %d", who, r.Method, r.URL.Path, rec.status)
	})
}
