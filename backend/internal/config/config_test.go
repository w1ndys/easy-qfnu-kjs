package config

import (
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
)

func TestSchedulingRequiresCredentialsAndOCR(t *testing.T) {
	for _, key := range []string{"SYNC_BUILDINGS", "JW_USERNAME", "JW_PASSWORD", "OCR_BASE_URL", "SYNC_ENABLED", "SYNC_CRON", "UPSTREAM_INTERVAL", "UPSTREAM_TIMEOUT", "OCR_TIMEOUT", "SYNC_TIMEOUT", "SNAPSHOT_RETENTION", "ROOM_QUERY_RETENTION", "SYNC_ALLOW_PARTIAL", "PUBLIC_RATE_LIMIT_PER_MINUTE", "PUBLIC_RATE_LIMIT_BURST", "PUBLIC_TRUSTED_PROXIES", "PUBLIC_STALE_AFTER", "ADMIN_USERNAME", "ADMIN_PASSWORD_HASH", "SESSION_SECRET", "ADMIN_COOKIE_SECURE"} {
		t.Setenv(key, "")
	}
	for key, value := range map[string]string{"DATABASE_URL": "postgres://example.invalid/test", "SYNC_ENABLED": "false", "SYNC_CRON": "0 3 * * *", "UPSTREAM_INTERVAL": "1s", "UPSTREAM_TIMEOUT": "30s", "OCR_TIMEOUT": "15s", "SYNC_TIMEOUT": "24h", "SNAPSHOT_RETENTION": "24h", "ROOM_QUERY_RETENTION": "2160h", "SYNC_ALLOW_PARTIAL": "false", "PUBLIC_RATE_LIMIT_PER_MINUTE": "60", "PUBLIC_RATE_LIMIT_BURST": "10", "PUBLIC_TRUSTED_PROXIES": "", "PUBLIC_STALE_AFTER": "168h", "ADMIN_USERNAME": "", "ADMIN_PASSWORD_HASH": "", "SESSION_SECRET": "", "ADMIN_COOKIE_SECURE": "false"} {
		t.Setenv(key, value)
	}
	c, e := Load()
	if e != nil || c.Enabled {
		t.Fatal(c, e)
	}
	t.Setenv("SYNC_ENABLED", "true")
	if _, e = Load(); e == nil {
		t.Fatal("automatic sync enabled without credentials")
	}
	t.Setenv("JW_USERNAME", "synthetic")
	t.Setenv("JW_PASSWORD", "test")
	if _, e = Load(); e == nil || e.Error() != "OCR_BASE_URL required" {
		t.Fatalf("expected a missing OCR_BASE_URL error, got %v", e)
	}
	t.Setenv("OCR_BASE_URL", "http://ocr:8000")
	if _, e = Load(); e != nil {
		t.Fatalf("valid OCR_BASE_URL was rejected: %v", e)
	}
	t.Setenv("OCR_BASE_URL", "http://ocr:8000/?secret=test")
	if _, e = Load(); e == nil {
		t.Fatal("OCR URL containing a query was accepted")
	}
	t.Setenv("SYNC_ENABLED", "false")
	t.Setenv("SYNC_CRON", "CRON_TZ=UTC 0 3 * * *")
	if _, e = Load(); e == nil {
		t.Fatal("business timezone override allowed")
	}
	t.Setenv("SYNC_CRON", "0 3 * * *")
	c, e = Load()
	if e != nil || c.RoomQueryRetention != 90*24*time.Hour || c.PublicRateLimitPerMinute != 60 || c.PublicRateLimitBurst != 10 || len(c.PublicTrustedProxies) != 0 || c.PublicStaleAfter != 7*24*time.Hour {
		t.Fatalf("public rate limit defaults = %+v, %v", c, e)
	}
	for key, value := range map[string]string{"PUBLIC_RATE_LIMIT_PER_MINUTE": "0", "PUBLIC_RATE_LIMIT_BURST": "bad", "PUBLIC_TRUSTED_PROXIES": "not-an-ip", "PUBLIC_STALE_AFTER": "bad"} {
		t.Setenv(key, value)
		if _, e = Load(); e == nil {
			t.Fatalf("invalid %s was accepted", key)
		}
		t.Setenv(key, map[string]string{"PUBLIC_RATE_LIMIT_PER_MINUTE": "60", "PUBLIC_RATE_LIMIT_BURST": "10", "PUBLIC_TRUSTED_PROXIES": "", "PUBLIC_STALE_AFTER": "168h"}[key])
	}
	t.Setenv("PUBLIC_TRUSTED_PROXIES", "127.0.0.1,10.0.0.0/8")
	if c, e = Load(); e != nil || len(c.PublicTrustedProxies) != 2 {
		t.Fatalf("trusted proxies = %+v, %v", c.PublicTrustedProxies, e)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte("local-test"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("ADMIN_USERNAME", "admin")
	t.Setenv("ADMIN_PASSWORD_HASH", string(hash))
	t.Setenv("SESSION_SECRET", strings.Repeat("s", 32))
	if c, e = Load(); e != nil || c.AdminUsername != "admin" || c.AdminCookieSecure {
		t.Fatalf("admin config = %+v, %v", c, e)
	}
	t.Setenv("SESSION_SECRET", "short")
	if _, e = Load(); e == nil {
		t.Fatal("short SESSION_SECRET was accepted")
	}
	t.Setenv("SESSION_SECRET", strings.Repeat("s", 32))
	t.Setenv("ADMIN_PASSWORD_HASH", "not-bcrypt")
	if _, e = Load(); e == nil {
		t.Fatal("invalid ADMIN_PASSWORD_HASH was accepted")
	}
	t.Setenv("ADMIN_PASSWORD_HASH", string(hash))
	t.Setenv("ADMIN_COOKIE_SECURE", "true")
	if c, e = Load(); e != nil || !c.AdminCookieSecure {
		t.Fatalf("secure cookie config = %+v, %v", c.AdminCookieSecure, e)
	}
}
