// Package api expõe o núcleo do Open Turkey como HTTP/JSON num socket Unix.
//
// Quem consome é a GUI, que roda como usuário comum e não pode mexer em
// /etc/hosts, iptables etc. O daemon (root) recebe os pedidos e executa as
// mesmas regras do CLI via internal/core.
//
// Permissões: o socket é criado com modo 0666, espelhando a política atual do
// projeto — a regra em /etc/sudoers.d/open-turkey já permite que QUALQUER
// usuário rode open-turkey-bin como root. O UID de quem chama é registrado no
// log (via SO_PEERCRED) em toda operação que altera estado.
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

	"github.com/brunodcdo/open-turkey/internal/core"
	"github.com/brunodcdo/open-turkey/pkg/model"
)

// ChallengeTTL é a validade de um desafio de desbloqueio emitido.
const ChallengeTTL = 15 * time.Minute

// maxBody limita o tamanho dos corpos de requisição.
const maxBody = 1 << 20

// Server atende a API.
type Server struct {
	svc *core.Service
	now func() time.Time

	mu         sync.Mutex
	challenges map[string]pending // por nome de bloco: um desafio por vez
	httpSrv    *http.Server
}

type pending struct {
	id      string
	text    string
	expires time.Time
}

// New cria o servidor da API sobre o serviço do núcleo.
func New(svc *core.Service) *Server {
	return &Server{svc: svc, now: time.Now, challenges: map[string]pending{}}
}

// Listen cria o socket Unix em path (removendo um socket antigo, se houver).
func Listen(path string) (net.Listener, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return nil, fmt.Errorf("erro ao criar diretório do socket: %w", err)
	}
	if fi, err := os.Lstat(path); err == nil {
		if fi.Mode()&os.ModeSocket == 0 {
			return nil, fmt.Errorf("'%s' existe e não é um socket", path)
		}
		os.Remove(path)
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, fmt.Errorf("erro ao escutar em '%s': %w", path, err)
	}
	if err := os.Chmod(path, 0666); err != nil {
		ln.Close()
		return nil, fmt.Errorf("erro ao ajustar permissões do socket: %w", err)
	}
	return ln, nil
}

// Serve atende conexões até Shutdown ser chamado.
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

// Shutdown encerra o servidor graciosamente.
func (s *Server) Shutdown(ctx context.Context) error {
	if s.httpSrv == nil {
		return nil
	}
	return s.httpSrv.Shutdown(ctx)
}

// Handler devolve o roteador HTTP (exposto para testes com httptest).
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
			writeJSON(w, http.StatusBadRequest, model.APIError{Code: model.ErrInvalid, Message: "ID inválido"})
			return
		}
		respondNoContent(w, s.svc.DeleteSchedule(id))
	})

	return logMutations(mux)
}

// handleChallenge gera e guarda (em memória) um desafio para o bloco.
// Um novo pedido substitui o desafio anterior do mesmo bloco.
func (s *Server) handleChallenge(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	text, err := s.svc.NewChallenge(name)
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
	s.challenges[name] = pending{id: id, text: text, expires: exp}
	s.mu.Unlock()

	writeJSON(w, http.StatusOK, model.Challenge{ID: id, Text: text, Length: len(text), ExpiresAt: exp})
}

// handleUnlock verifica o texto digitado contra o desafio guardado.
// O desafio é consumido em qualquer tentativa (uso único), como no CLI.
func (s *Server) handleUnlock(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	var req model.UnlockRequest
	if !decode(w, r, &req) {
		return
	}

	s.mu.Lock()
	p, ok := s.challenges[name]
	valid := ok && p.id == req.ID && s.now().Before(p.expires)
	if ok && p.id == req.ID {
		delete(s.challenges, name)
	}
	s.mu.Unlock()

	if !valid {
		writeJSON(w, http.StatusForbidden, model.APIError{
			Code:    model.ErrChallengeFailed,
			Message: "desafio expirado ou inválido; peça um novo",
		})
		return
	}

	res, err := s.svc.Unlock(name, p.text, req.Input)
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
// Respostas
// ============================================================================

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		writeJSON(w, http.StatusBadRequest, model.APIError{
			Code: model.ErrInvalid, Message: "JSON inválido: " + err.Error(),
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
		log.Printf("api: erro interno: %v", err)
	}
	writeJSON(w, status, model.APIError{Code: code, Message: err.Error()})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

// ============================================================================
// Log com UID de quem chamou (SO_PEERCRED)
// ============================================================================

type ctxKey struct{}

// withPeerUID lê as credenciais do processo do outro lado do socket Unix.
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

// logMutations registra no journal toda operação que altera estado.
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
