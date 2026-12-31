package server

import (
	"context"
	"encoding/json"
	"io/fs"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/eldodas/aisched/internal/model"
	"github.com/eldodas/aisched/internal/store"
)

// requireLoopbackHost comprueba la autoridad HTTP antes de servir datos locales.
func requireLoopbackHost(next http.Handler, allowedHosts []string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, valid := authorityHost(r.Host)
		allowed := slices.ContainsFunc(allowedHosts, func(authority string) bool {
			// Un cliente HTTPS omite el puerto 443 en Host por ser el puerto por omisión.
			return strings.EqualFold(authority, r.Host) || strings.EqualFold(authority, r.Host+":443")
		})
		if !allowed && (!valid || !isLoopbackAuthorityHost(host)) {
			http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func authorityHost(authority string) (string, bool) {
	host, port, err := net.SplitHostPort(authority)
	number, portErr := strconv.ParseUint(port, 10, 16)
	return host, err == nil && portErr == nil && number != 0 && net.JoinHostPort(host, port) == authority
}

func isLoopbackAuthorityHost(host string) bool {
	return host == "127.0.0.1" || host == "localhost" || host == "::1"
}

// requireLoopbackWriteHost limita las escrituras locales a las autoridades de loopback.
func requireLoopbackWriteHost(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		host, valid := authorityHost(r.Host)
		if !valid || !isLoopbackAuthorityHost(host) {
			writeV1Error(w, http.StatusForbidden)
			return
		}
		next(w, r)
	}
}

type Server struct {
	web          fs.FS
	allowedHosts []string
	db           *store.Store
	accounts     []model.Account
	mu           sync.Mutex
	build        func(ctx context.Context) ([]AccountPlan, error)
	now          func() time.Time
	refresh      time.Duration
	cached       []byte
	cachedPlans  []AccountPlan
	cachedAt     time.Time
	// tried y lastErr: el último intento, haya salido bien o no. Un fallo también cuenta
	// para el refresco; si no, cada petición volvía a consultar las API (y a provocar 429).
	tried   time.Time
	lastErr error
}

// Options reúne las dependencias de la capa HTTP.
type Options struct {
	Web          fs.FS // Incluye web/index.html cuando se sirve la interfaz.
	Now          func() time.Time
	Refresh      time.Duration
	Accounts     []model.Account
	AllowedHosts []string
}

// New recibe el almacén, el constructor de planes y los recursos de la web.
func New(db *store.Store, build func(context.Context) ([]AccountPlan, error), options Options) *Server {
	return &Server{
		db: db, build: build, web: options.Web, now: options.Now, refresh: options.Refresh,
		accounts: options.Accounts, allowedHosts: options.AllowedHosts,
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		if s.web == nil {
			http.NotFound(w, r)
			return
		}
		html, err := fs.ReadFile(s.web, "web/index.html")
		if err != nil {
			http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(html)
	})
	mux.HandleFunc("GET /api/plan", s.handlePlan)
	s.registerV1(mux)
	return requireLoopbackHost(mux, s.allowedHosts)
}

// handlePlan sirve la instantánea del plan y comparte el refresco con /v1.
func (s *Server) handlePlan(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if status := s.refreshPlan(r.Context()); status != http.StatusOK {
		w.WriteHeader(status)
		if status == http.StatusBadGateway {
			msg := "plan not available yet"
			if s.lastErr != nil {
				msg = s.lastErr.Error()
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
		}
		return
	}
	_, _ = w.Write(s.cached)
}

// refreshPlan comparte el mismo intento y la misma instantánea entre ambas APIs.
// Se llama con s.mu adquirido.
func (s *Server) refreshPlan(ctx context.Context) int {
	// Sin ningún plan bueno todavía se reintenta antes: la primera carga no debe quedarse
	// cinco minutos en error por un fallo pasajero.
	every := s.refresh
	if s.cached == nil {
		every = min(every, 30*time.Second)
	}
	if s.tried.IsZero() || s.now().Sub(s.tried) >= every {
		ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
		defer cancel()
		s.tried = s.now()
		plans, err := s.build(ctx)
		s.lastErr = err
		if err == nil {
			body, err := json.Marshal(map[string]any{"generated_at": s.now(), "accounts": plans})
			if err != nil {
				return http.StatusInternalServerError
			}
			s.cached, s.cachedAt, s.cachedPlans = body, s.now(), plans
		}
		// Si falla la recogida, se conserva la última instantánea válida.
	}
	if s.cached == nil {
		return http.StatusBadGateway
	}
	return http.StatusOK
}
