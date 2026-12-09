// Package v1test monta el servidor real de aisched para pruebas del contrato.
package v1test

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/eldodas/aisched/api/v1"
	"github.com/eldodas/aisched/internal/model"
	"github.com/eldodas/aisched/internal/server"
	"github.com/eldodas/aisched/internal/store"
)

// Server mantiene el reloj, el estado observado y una base temporal por prueba.
type Server struct {
	t      testing.TB
	db     *store.Store
	dbPath string

	// Cada petición ve un solo estado y una sola hora, incluso durante una escritura.
	mu      sync.RWMutex
	now     time.Time
	state   State
	handler http.Handler
}

// New crea un servidor sin sockets. La prueba es dueña de sus recursos.
func New(t testing.TB, state State) *Server {
	t.Helper()
	if state.Now.IsZero() {
		t.Fatal("v1test: State.Now is required")
	}
	path := filepath.Join(t.TempDir(), "aisched.db")
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	state.Now = state.Now.UTC()
	s := &Server{t: t, db: db, dbPath: path, now: state.Now}
	s.setState(state.clone())
	return s
}

// Client devuelve un cliente que usa HTTP en memoria con una autoridad de loopback.
func (s *Server) Client() v1.Client {
	return v1.Client{
		BaseURL:    "http://127.0.0.1:8742",
		HTTPClient: &http.Client{Transport: memoryTransport{s.serveHTTP}},
	}
}

// Start abre un puerto de loopback para las pruebas que necesitan un socket real.
// Omite la prueba si el entorno deniega el bind.
func (s *Server) Start() v1.Client {
	s.t.Helper()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EACCES) {
		s.t.Skipf("loopback bind unavailable: %v", err)
	}
	if err != nil {
		s.t.Fatal(err)
	}
	httpServer := httptest.NewUnstartedServer(http.HandlerFunc(s.serveHTTP))
	httpServer.Listener = listener
	httpServer.Start()
	s.t.Cleanup(httpServer.Close)
	return v1.Client{BaseURL: httpServer.URL, HTTPClient: httpServer.Client()}
}

// Now devuelve la hora del servidor en UTC.
func (s *Server) Now() time.Time {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.now
}

// Advance mueve el reloj. Las lecturas dejan de contar las reservas caducadas.
func (s *Server) Advance(d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.now = s.now.Add(d)
	s.state.Now = s.now
}

// Update sustituye el estado observado e invalida el caché del plan. Conserva
// las reservas y el consumo de la misma base. Para mover el reloj, usa Advance.
// El callback opera sobre la copia del estado y se ejecuta con el servidor bloqueado.
func (s *Server) Update(change func(*State)) {
	s.t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	state := s.state.clone()
	change(&state)
	state.Now = s.now
	s.setState(state.clone())
}

func (s *Server) setState(state State) {
	inputs, err := state.planInputs()
	if err != nil {
		s.t.Fatal(err)
	}
	accounts := make([]model.Account, 0, len(inputs))
	for _, input := range inputs {
		accounts = append(accounts, input.Account)
	}
	build := func(context.Context) ([]server.AccountPlan, error) {
		plans := make([]server.AccountPlan, 0, len(inputs))
		for _, input := range inputs {
			plans = append(plans, server.BuildAccountPlan(s.now, time.UTC, input))
		}
		server.SortByPriority(plans)
		return plans, nil
	}
	s.state = state
	s.handler = server.New(s.db, build, server.Options{
		Accounts: accounts, Now: func() time.Time { return s.now }, Refresh: 5 * time.Minute,
	}).Handler()
}

func (s *Server) serveHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	s.handler.ServeHTTP(w, r)
}

type memoryTransport struct {
	handler http.HandlerFunc
}

func (m memoryTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Body != nil {
		defer req.Body.Close()
	}
	r := req.Clone(req.Context())
	r.RequestURI = r.URL.RequestURI()
	recorder := httptest.NewRecorder()
	m.handler.ServeHTTP(recorder, r)
	return recorder.Result(), nil
}
