package config

import (
	"errors"
	"fmt"
	"github.com/robfig/cron/v3"
	"github.com/w1ndys/easy-qfnu-kjs/backend/internal/upstream"
	"golang.org/x/crypto/bcrypt"
	"net/netip"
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
	RoomQueryRetention                                                       time.Duration
	PublicStaleAfter                                                         time.Duration
	PublicRateLimitPerMinute, PublicRateLimitBurst                           int
	PublicTrustedProxies                                                     []netip.Prefix
	AdminUsername, AdminPasswordHash, SessionSecret                          string
	AdminCookieSecure                                                        bool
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
	}{{"UPSTREAM_INTERVAL", "1s", &c.Interval}, {"UPSTREAM_TIMEOUT", "30s", &c.RequestTimeout}, {"OCR_TIMEOUT", "15s", &c.OCRTimeout}, {"SYNC_TIMEOUT", "24h", &c.RunTimeout}, {"SNAPSHOT_RETENTION", "24h", &c.Retention}, {"ROOM_QUERY_RETENTION", "2160h", &c.RoomQueryRetention}, {"PUBLIC_STALE_AFTER", "168h", &c.PublicStaleAfter}} {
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
	for _, v := range []struct {
		key, def string
		out      *int
	}{{"PUBLIC_RATE_LIMIT_PER_MINUTE", "60", &c.PublicRateLimitPerMinute}, {"PUBLIC_RATE_LIMIT_BURST", "10", &c.PublicRateLimitBurst}} {
		*v.out, e = strconv.Atoi(env(v.key, v.def))
		if e != nil || *v.out <= 0 {
			return c, fmt.Errorf("invalid %s", v.key)
		}
	}
	c.PublicTrustedProxies, e = parseTrustedProxies(list(os.Getenv("PUBLIC_TRUSTED_PROXIES")))
	if e != nil {
		return c, e
	}
	c.AdminUsername = strings.TrimSpace(os.Getenv("ADMIN_USERNAME"))
	c.AdminPasswordHash = strings.TrimSpace(os.Getenv("ADMIN_PASSWORD_HASH"))
	c.SessionSecret = os.Getenv("SESSION_SECRET")
	if c.AdminUsername != "" || c.AdminPasswordHash != "" || c.SessionSecret != "" {
		if c.AdminUsername == "" || c.AdminPasswordHash == "" || c.SessionSecret == "" {
			return c, errors.New("ADMIN_USERNAME, ADMIN_PASSWORD_HASH and SESSION_SECRET required together")
		}
		if _, err := bcrypt.Cost([]byte(c.AdminPasswordHash)); err != nil {
			return c, errors.New("invalid ADMIN_PASSWORD_HASH")
		}
		if len(c.SessionSecret) < 32 {
			return c, errors.New("SESSION_SECRET must be at least 32 bytes")
		}
	}
	c.AdminCookieSecure, e = strconv.ParseBool(env("ADMIN_COOKIE_SECURE", "false"))
	if e != nil {
		return c, fmt.Errorf("invalid ADMIN_COOKIE_SECURE")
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

func parseTrustedProxies(values []string) ([]netip.Prefix, error) {
	prefixes := make([]netip.Prefix, 0, len(values))
	for _, value := range values {
		prefix, err := netip.ParsePrefix(value)
		if err == nil {
			prefixes = append(prefixes, prefix.Masked())
			continue
		}
		addr, err := netip.ParseAddr(value)
		if err != nil {
			return nil, errors.New("invalid PUBLIC_TRUSTED_PROXIES")
		}
		addr = addr.Unmap()
		prefixes = append(prefixes, netip.PrefixFrom(addr, addr.BitLen()))
	}
	return prefixes, nil
}
