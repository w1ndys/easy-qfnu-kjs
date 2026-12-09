package config

import (
	"errors"
	"fmt"
	"github.com/robfig/cron/v3"
	"github.com/w1ndys/easy-qfnu-kjs/backend/internal/upstream"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	DatabaseURL, HTTPAddr, UpstreamURL, Username, Password, OCRBaseURL, Cron string
	Buildings                                                                []string
	Enabled, AllowPartial                                                    bool
	Interval, RequestTimeout, OCRTimeout, RunTimeout, Retention              time.Duration
}

func Load() (Config, error) {
	c := Config{DatabaseURL: os.Getenv("DATABASE_URL"), HTTPAddr: env("HTTP_ADDR", "127.0.0.1:8080"), UpstreamURL: env("UPSTREAM_URL", "http://zhjw.qfnu.edu.cn"), Username: os.Getenv("JW_USERNAME"), Password: os.Getenv("JW_PASSWORD"), OCRBaseURL: strings.TrimSpace(os.Getenv("OCR_BASE_URL")), Cron: env("SYNC_CRON", "0 3 * * *"), Buildings: list(os.Getenv("SYNC_BUILDINGS"))}
	if c.DatabaseURL == "" {
		return c, errors.New("DATABASE_URL required")
	}
	var e error
	for _, v := range []struct {
		key, def string
		out      *time.Duration
	}{{"UPSTREAM_INTERVAL", "1s", &c.Interval}, {"UPSTREAM_TIMEOUT", "30s", &c.RequestTimeout}, {"OCR_TIMEOUT", "15s", &c.OCRTimeout}, {"SYNC_TIMEOUT", "24h", &c.RunTimeout}, {"SNAPSHOT_RETENTION", "24h", &c.Retention}} {
		*v.out, e = time.ParseDuration(env(v.key, v.def))
		if e != nil || *v.out <= 0 {
			return c, fmt.Errorf("invalid %s", v.key)
		}
	}
	for _, v := range []struct {
		key string
		out *bool
	}{{"SYNC_ENABLED", &c.Enabled}, {"SYNC_ALLOW_PARTIAL", &c.AllowPartial}} {
		*v.out, e = strconv.ParseBool(env(v.key, "false"))
		if e != nil {
			return c, fmt.Errorf("invalid %s", v.key)
		}
	}
	// Scheduling cannot override the application's fixed business timezone.
	if strings.Contains(c.Cron, "TZ=") {
		return c, errors.New("SYNC_CRON must use Asia/Shanghai without TZ override")
	}
	if _, e = cron.ParseStandard(c.Cron); e != nil {
		return c, errors.New("invalid SYNC_CRON")
	}
	if c.Enabled {
		if e = c.ValidateSync(); e != nil {
			return c, e
		}
	}
	return c, nil
}
func (c Config) ValidateSync() error {
	if c.Username == "" || c.Password == "" {
		return errors.New("JW_USERNAME and JW_PASSWORD required")
	}
	if _, err := c.OCRSolver(); err != nil {
		return err
	}
	_, err := upstream.NewClient(upstream.ClientConfig{BaseURL: c.UpstreamURL, Interval: c.Interval, Timeout: c.RequestTimeout, RecoveryLimit: 3})
	return err
}

func (c Config) OCRSolver() (upstream.Solver, error) {
	if c.OCRBaseURL == "" {
		return nil, errors.New("OCR_BASE_URL required")
	}
	return upstream.NewHTTPSolver(c.OCRBaseURL, c.OCRTimeout)
}

func env(k, d string) string {
	if v, ok := os.LookupEnv(k); ok {
		return v
	}
	return d
}
func list(s string) []string {
	var r []string
	for _, v := range strings.Split(s, ",") {
		if v = strings.TrimSpace(v); v != "" {
			r = append(r, v)
		}
	}
	return r
}
