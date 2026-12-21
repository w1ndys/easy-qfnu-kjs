package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/robfig/cron/v3"
	"github.com/w1ndys/easy-qfnu-kjs/backend/internal/api"
	"github.com/w1ndys/easy-qfnu-kjs/backend/internal/config"
	"github.com/w1ndys/easy-qfnu-kjs/backend/internal/store"
	"github.com/w1ndys/easy-qfnu-kjs/backend/internal/syncer"
	"github.com/w1ndys/easy-qfnu-kjs/backend/internal/upstream"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"golang.org/x/crypto/bcrypt"
	"golang.org/x/term"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, nil)))
	if e := run(); e != nil {
		slog.Error("command failed", "code", safeError(e))
		os.Exit(1)
	}
}
func safeError(e error) string {
	var ue *upstream.Error
	if errors.As(e, &ue) {
		return ue.Error()
	}
	if errors.Is(e, store.ErrBusy) || errors.Is(e, store.ErrFinished) {
		return e.Error()
	}
	return "operation_failed (check configuration and database availability)"
}
func run() error {
	args := os.Args[1:]
	if len(args) > 0 && args[0] == "admin-hash" {
		return runAdminHash()
	}
	cmd := "serve"
	if len(args) > 0 {
		cmd = args[0]
	}
	if cmd != "serve" && cmd != "migrate" && cmd != "sync" {
		return errors.New("usage: kjs [serve|migrate|sync once|sync status|sync cancel <run-id>|admin-hash]")
	}
	c, e := config.Load()
	if e != nil {
		fmt.Fprintln(os.Stderr, e)
		return e
	}
	root, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	setup, cancel := context.WithTimeout(root, 30*time.Second)
	s, e := store.Open(setup, c.DatabaseURL)
	cancel()
	if e != nil {
		return e
	}
	defer s.Pool.Close()
	if cmd == "migrate" {
		return nil
	}
	if cmd == "serve" {
		ctx, cancel := context.WithTimeout(root, 10*time.Second)
		e = s.Reconcile(ctx)
		cancel()
		if e != nil {
			return e
		}
	}
	service := &syncer.Service{Store: s, Config: syncer.Config{Buildings: c.Buildings, AllowPartial: c.AllowPartial, Retention: c.Retention}, NewSource: func() (upstream.Source, error) {
		solver, err := c.OCRSolver()
		if err != nil {
			return nil, err
		}
		return upstream.NewClient(upstream.ClientConfig{BaseURL: c.UpstreamURL, Username: c.Username, Password: c.Password, Interval: c.Interval, Timeout: c.RequestTimeout, RecoveryLimit: 3, Solver: solver})
	}}
	if cmd == "sync" {
		if len(args) < 2 {
			return errors.New("sync subcommand required")
		}
		switch args[1] {
		case "once":
			if e = c.ValidateSync(); e != nil {
				fmt.Fprintln(os.Stderr, e)
				return e
			}
			ctx, cancel := context.WithTimeout(root, c.RunTimeout)
			defer cancel()
			id, e := service.Run(ctx, "cli")
			if id != "" {
				fmt.Fprintln(os.Stdout, id)
			}
			return e
		case "status":
			ctx, cancel := context.WithTimeout(root, 10*time.Second)
			defer cancel()
			b, e := s.Status(ctx)
			if e != nil {
				return e
			}
			return json.NewEncoder(os.Stdout).Encode(b)
		case "cancel":
			if len(args) != 3 {
				return errors.New("run id required")
			}
			ctx, cancel := context.WithTimeout(root, 10*time.Second)
			defer cancel()
			return s.Cancel(ctx, args[2])
		}
		return errors.New("unknown sync subcommand")
	}
	cronSvc := cron.New(cron.WithLocation(upstream.Shanghai), cron.WithChain(cron.SkipIfStillRunning(cron.DefaultLogger), cron.Recover(cron.DefaultLogger)))
	if c.Enabled {
		_, e = cronSvc.AddFunc(c.Cron, func() {
			ctx, cancel := context.WithTimeout(root, c.RunTimeout)
			defer cancel()
			_, err := service.Run(ctx, "cron")
			if errors.Is(err, store.ErrBusy) {
				slog.Info("scheduled sync skipped: busy")
			} else if err != nil {
				slog.Error("scheduled sync failed", "code", safeError(err))
			}
		})
		if e != nil {
			return e
		}
		cronSvc.Start()
	}
	mux := http.NewServeMux()
	api.RegisterQueryRoutes(mux, s, c.PublicStaleAfter)
	api.RegisterAdminRoutes(mux, s, api.AdminConfig{
		Username:       c.AdminUsername,
		PasswordHash:   c.AdminPasswordHash,
		SessionSecret:  c.SessionSecret,
		CookieSecure:   c.AdminCookieSecure,
		TrustedProxies: c.PublicTrustedProxies,
		SyncEnabled:    c.Enabled,
		SyncCron:       c.Cron,
		StartRun:       func(trigger string) (string, error) { return service.StartManual(root, trigger) },
		ValidateSync:   c.ValidateSync,
	})
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintln(w, `{"status":"alive"}`)
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		w.Header().Set("Content-Type", "application/json")
		if e := s.Pool.Ping(ctx); e != nil {
			w.WriteHeader(503)
			fmt.Fprintln(w, `{"status":"unavailable"}`)
			return
		}
		fmt.Fprintln(w, `{"status":"ready"}`)
	})
	limiter := api.NewPublicRateLimiter(api.PublicRateLimitConfig{
		PerMinute:      c.PublicRateLimitPerMinute,
		Burst:          c.PublicRateLimitBurst,
		TrustedProxies: c.PublicTrustedProxies,
	})
	server := &http.Server{Addr: c.HTTPAddr, Handler: limiter.Middleware(mux), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second}
	errCh := make(chan error, 1)
	go func() { errCh <- server.ListenAndServe() }()
	slog.Info("backend started", "sync_enabled", c.Enabled)
	select {
	case <-root.Done():
	case e = <-errCh:
		if !errors.Is(e, http.ErrServerClosed) {
			stop()
			<-cronSvc.Stop().Done()
			return e
		}
	}
	stop()
	jobs := cronSvc.Stop()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	e = server.Shutdown(ctx)
	<-jobs.Done()
	return e
}

func runAdminHash() error {
	var password []byte
	fd := int(os.Stdin.Fd())
	if term.IsTerminal(fd) {
		fmt.Fprint(os.Stderr, "管理员密码（输入不回显）：")
		value, err := term.ReadPassword(fd)
		fmt.Fprintln(os.Stderr)
		if err != nil {
			return err
		}
		password = value
	} else {
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil && len(line) == 0 {
			return err
		}
		password = []byte(strings.TrimRight(line, "\r\n"))
	}
	if len(password) == 0 || len(password) > 72 {
		return errors.New("password must be 1-72 bytes")
	}
	hash, err := bcrypt.GenerateFromPassword(password, 12)
	if err != nil {
		return err
	}
	fmt.Println(string(hash))
	return nil
}
