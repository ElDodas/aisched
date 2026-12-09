package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/eldodas/aisched/internal/config"
	"github.com/eldodas/aisched/internal/model"
	"github.com/eldodas/aisched/internal/store"
)

//go:embed web/index.html
var indexHTML []byte

func serveCommand(now func() time.Time) *cobra.Command {
	var addr string
	var refresh time.Duration
	var restarts bool
	var mode string
	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Servir la interfaz web en este equipo (solo loopback)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := loopbackOnly(addr); err != nil {
				return err
			}
			if err := validMode(mode); err != nil {
				return err
			}
			c, err := config.Load()
			if err != nil {
				return err
			}
			server, err := newServer(c, now, refresh, options{restarts: restarts, restartsExplicit: cmd.Flags().Changed("redeem-restarts-week"), mode: mode})
			if err != nil {
				return err
			}
			defer server.db.Close()
			listener, err := listenWithBackoff(func() (net.Listener, error) {
				return net.Listen("tcp", addr)
			}, cmd.ErrOrStderr(), time.Sleep)
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "aisched en http://%s\n", addr)
			if len(c.ServeAllowedHosts) > 0 {
				fmt.Fprintf(cmd.OutOrStdout(), "aisched admite autoridades Host adicionales: %q\n", c.ServeAllowedHosts)
			}
			srv := &http.Server{Addr: addr, Handler: server.handler(), ReadHeaderTimeout: 5 * time.Second}
			if cmd.Flags().Changed("log-file") {
				srv.ErrorLog = log.New(cmd.ErrOrStderr(), "", log.LstdFlags)
			}
			return srv.Serve(listener)
		},
	}
	cmd.Flags().StringVar(&addr, "addr", "127.0.0.1:8742", "Dirección de escucha; solo se admite loopback")
	// Cinco minutos: con un minuto, la API de Claude devolvía HTTP 429 por exceso de consultas.
	cmd.Flags().DurationVar(&refresh, "refresh", 5*time.Minute, "Antigüedad máxima de los datos servidos")
	cmd.Flags().BoolVar(&restarts, "redeem-restarts-week", false, "Suponer que canjear arranca una semana nueva (sin verificar)")
	cmd.Flags().StringVar(&mode, "mode", "adaptativo", "Ritmo: adaptativo, intensivo o equilibrado")
	return cmd
}

func listenWithBackoff(listen func() (net.Listener, error), out io.Writer, wait func(time.Duration)) (net.Listener, error) {
	delay := time.Second
	for {
		listener, err := listen()
		if !errors.Is(err, syscall.EADDRINUSE) {
			return listener, err
		}
		fmt.Fprintf(out, "%v; reintentando en %s\n", err, delay)
		wait(delay)
		delay = min(2*delay, time.Minute)
	}
}

// loopbackOnly impide exponer datos de las cuentas fuera de este equipo.
func loopbackOnly(addr string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("addr must be host:port: %w", err)
	}
	if host == "localhost" {
		return nil
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("refusing to listen on %q: account data must stay on this machine; use 127.0.0.1", host)
	}
	return nil
}

// requireLoopbackHost comprueba la autoridad HTTP antes de servir datos locales.
func requireLoopbackHost(next http.Handler, allowedHosts []string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, valid := authorityHost(r.Host)
		if !valid || (!isLoopbackAuthorityHost(host) &&
			!slices.ContainsFunc(allowedHosts, func(authority string) bool { return strings.EqualFold(authority, r.Host) })) {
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

type planServer struct {
	allowedHosts []string
	db           *store.Store
	accounts     []model.Account
	mu           sync.Mutex
	build        func(ctx context.Context) ([]accountPlan, error)
	now          func() time.Time
	refresh      time.Duration
	cached       []byte
	cachedPlans  []accountPlan
	cachedAt     time.Time
	// tried y lastErr: el último intento, haya salido bien o no. Un fallo también cuenta
	// para el refresco; si no, cada petición volvía a consultar las API (y a provocar 429).
	tried   time.Time
	lastErr error
}

func newServer(c config.Config, now func() time.Time, refresh time.Duration, o options) (*planServer, error) {
	db, err := store.Open(c.DB)
	if err != nil {
		return nil, err
	}
	accounts := c.EffectiveAccounts()
	return &planServer{now: now, refresh: refresh, allowedHosts: c.ServeAllowedHosts, db: db, accounts: accounts, build: func(ctx context.Context) ([]accountPlan, error) {
		return buildPlansWithStore(ctx, db, c, now, accounts, o)
	}}, nil
}

func (s *planServer) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(indexHTML)
	})
	mux.HandleFunc("GET /api/plan", s.handlePlan)
	s.registerV1(mux)
	return requireLoopbackHost(mux, s.allowedHosts)
}

// handlePlan sirve el plan, recalculado como mucho una vez por refresh: cada cálculo
// consulta las API de los proveedores y guarda una muestra.
func (s *planServer) handlePlan(w http.ResponseWriter, r *http.Request) {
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
func (s *planServer) refreshPlan(ctx context.Context) int {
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
