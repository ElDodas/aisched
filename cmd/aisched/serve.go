package main

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/eldodas/aisched/internal/config"
	"github.com/eldodas/aisched/internal/server"
	"github.com/eldodas/aisched/internal/store"
)

//go:embed web/index.html
var web embed.FS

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
			handler, db, err := newServeHandler(c, now, refresh, options{restarts: restarts, restartsExplicit: cmd.Flags().Changed("redeem-restarts-week"), mode: mode})
			if err != nil {
				return err
			}
			defer db.Close()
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
			srv := &http.Server{Addr: addr, Handler: handler, ReadHeaderTimeout: 5 * time.Second}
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

func newServeHandler(c config.Config, now func() time.Time, refresh time.Duration, o options) (http.Handler, *store.Store, error) {
	db, err := store.Open(c.DB)
	if err != nil {
		return nil, nil, err
	}
	accounts := c.EffectiveAccounts()
	s := server.New(db, func(ctx context.Context) ([]server.AccountPlan, error) {
		var warning string
		if availability, err := config.ReadAvailability(c.File); err != nil {
			warning = fmt.Sprintf("Se conserva la última disponibilidad válida. Revisa config.toml (%v).", err)
		} else if c.File != "" {
			c.Availability = availability
		}
		plans, err := buildPlansWithStore(ctx, db, c, now, accounts, o)
		if warning != "" {
			for i := range plans {
				plans[i].Warnings = append(plans[i].Warnings, warning)
			}
		}
		return plans, err
	}, server.Options{Web: web, Now: now, Refresh: min(refresh, 5*time.Minute), AllowedHosts: c.ServeAllowedHosts, Accounts: accounts})
	return s.Handler(), db, nil
}
