package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/robfig/cron/v3"
	"github.com/w1ndys/easy-qfnu-kjs/backend/internal/api"
	"github.com/w1ndys/easy-qfnu-kjs/backend/internal/buildinfo"
	"github.com/w1ndys/easy-qfnu-kjs/backend/internal/config"
	"github.com/w1ndys/easy-qfnu-kjs/backend/internal/runtimeconfig"
	"github.com/w1ndys/easy-qfnu-kjs/backend/internal/store"
	"github.com/w1ndys/easy-qfnu-kjs/backend/internal/syncer"
	"github.com/w1ndys/easy-qfnu-kjs/backend/internal/upstream"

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
	if len(args) > 0 && args[0] == "version" {
		if len(args) != 1 {
			return errors.New("version does not accept arguments")
		}
		return json.NewEncoder(os.Stdout).Encode(buildinfo.Current())
	}
	if len(args) > 0 && args[0] == "probe" {
		if len(args) != 2 {
			return errors.New("probe requires one HTTP(S) URL")
		}
		return runProbe(args[1])
	}
	if len(args) > 0 && args[0] == "admin-hash" {
		return runAdminHash()
	}
	cmd := "serve"
	if len(args) > 0 {
		cmd = args[0]
	}
	if cmd != "serve" && cmd != "migrate" && cmd != "sync" {
		return errors.New("usage: kjs [serve|migrate|sync once|sync status|sync cancel <run-id>|version|probe <url>|admin-hash]")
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
	rt := &runtimeconfig.Service{Store: s, Base: c}
	if cmd == "sync" {
		if len(args) < 2 {
			return errors.New("sync subcommand required")
		}
		switch args[1] {
		case "once":
			ctx, cancel := context.WithTimeout(root, c.RunTimeout)
			defer cancel()
			view, err := rt.Read(ctx)
			if err != nil {
				return err
			}
			if err = runtimeconfig.ValidateSync(c, view.Settings); err != nil {
				fmt.Fprintln(os.Stderr, err)
				return err
			}
			svc, err := buildSyncService(s, c, view.Settings)
			if err != nil {
				return err
			}
			id, e := svc.Run(ctx, "cli")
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
	startSync := func(trigger string) (string, error) {
		ctx, cancel := context.WithTimeout(root, 5*time.Second)
		view, err := rt.Read(ctx)
		cancel()
		if err != nil {
			return "", err
		}
		if err := runtimeconfig.ValidateSync(c, view.Settings); err != nil {
			return "", err
		}
		svc, err := buildSyncService(s, c, view.Settings)
		if err != nil {
			return "", err
		}
		return svc.StartManual(root, trigger)
	}
	validateSync := func() error {
		ctx, cancel := context.WithTimeout(root, 5*time.Second)
		defer cancel()
		view, err := rt.Read(ctx)
		if err != nil {
			return err
		}
		return runtimeconfig.ValidateSync(c, view.Settings)
	}
	cronSvc := cron.New(cron.WithLocation(upstream.Shanghai), cron.WithChain(cron.SkipIfStillRunning(cron.DefaultLogger), cron.Recover(cron.DefaultLogger)))
	pruneRoomQueries := func() {
		ctx, cancel := context.WithTimeout(root, 10*time.Second)
		defer cancel()
		removed, err := s.PruneRoomQueryEvents(ctx, c.RoomQueryRetention)
		if err != nil {
			slog.Warn("room query analytics cleanup failed")
		} else if removed > 0 {
			slog.Info("room query analytics pruned", "rows", removed)
		}
	}
	pruneRoomQueries()
	if _, err := cronSvc.AddFunc("20 4 * * *", pruneRoomQueries); err != nil {
		slog.Warn("room query analytics cleanup not scheduled")
	}
	var cronMu sync.Mutex
	var cronEntry cron.EntryID
	var hasCron bool
	reloadSchedule := func(settings runtimeconfig.Settings) {
		cronMu.Lock()
		defer cronMu.Unlock()
		if hasCron {
			cronSvc.Remove(cronEntry)
			hasCron = false
		}
		if !settings.SyncEnabled {
			return
		}
		entry, err := cronSvc.AddFunc(settings.SyncCron, func() {
			runID, err := startSync("cron")
			if errors.Is(err, store.ErrBusy) {
				slog.Info("scheduled sync skipped: busy")
			} else if err != nil {
				slog.Error("scheduled sync failed", "code", safeError(err))
			} else {
				slog.Info("scheduled sync started", "run_id", runID)
			}
		})
		if err != nil {
			slog.Error("scheduled sync not scheduled", "reason", "invalid cron")
			return
		}
		cronEntry, hasCron = entry, true
	}
	scheduleCtx, cancelSchedule := context.WithTimeout(root, 10*time.Second)
	scheduleView, scheduleErr := rt.Read(scheduleCtx)
	cancelSchedule()
	effectiveSyncEnabled := false
	if scheduleErr != nil {
		slog.Error("runtime configuration load failed")
	} else if scheduleView.Valid {
		effectiveSyncEnabled = scheduleView.Settings.SyncEnabled
		reloadSchedule(scheduleView.Settings)
	} else {
		slog.Warn("runtime configuration incomplete; schedule not loaded")
	}
	cronSvc.Start()
	mux := http.NewServeMux()
	api.RegisterQueryRoutes(mux, s, c.PublicStaleAfter)
	api.RegisterAdminRoutes(mux, s, api.AdminConfig{
		Username:       c.AdminUsername,
		PasswordHash:   c.AdminPasswordHash,
		SessionSecret:  c.SessionSecret,
		CookieSecure:   c.AdminCookieSecure,
		TrustedProxies: c.PublicTrustedProxies,
		SyncEnabled:    scheduleView.Settings.SyncEnabled,
		SyncCron:       scheduleView.Settings.SyncCron,
		StartRun:       startSync,
		ValidateSync:   validateSync,
		RuntimeConfig:  rt,
		OnConfigUpdated: func(view runtimeconfig.View) {
			if view.Valid {
				reloadSchedule(view.Settings)
			}
		},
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
	info := buildinfo.Current()
	slog.Info("backend started", "sync_enabled", effectiveSyncEnabled,
		"version", info.Version, "revision", info.Revision, "build_time", info.BuildTime)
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

func runProbe(target string) error {
	parsed, err := url.Parse(target)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.User != nil {
		return errors.New("invalid probe URL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return errors.New("invalid probe URL")
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return errors.New("probe request failed")
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("probe returned HTTP %d", response.StatusCode)
	}
	return nil
}

func buildSyncService(s *store.Store, base config.Config, settings runtimeconfig.Settings) (*syncer.Service, error) {
	cfg, err := settings.Apply(base)
	if err != nil {
		return nil, err
	}
	solver, err := cfg.OCRSolver()
	if err != nil {
		return nil, err
	}
	return &syncer.Service{
		Store: s,
		Config: syncer.Config{
			Buildings: cfg.Buildings, AllowPartial: base.AllowPartial, Retention: base.Retention,
		},
		NewSource: func() (upstream.Source, error) {
			return upstream.NewClient(upstream.ClientConfig{
				BaseURL: cfg.UpstreamURL, Username: cfg.Username, Password: cfg.Password,
				Interval: cfg.Interval, Timeout: cfg.RequestTimeout, RecoveryLimit: 3, Solver: solver,
			})
		},
	}, nil
}
