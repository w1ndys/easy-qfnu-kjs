package config

import "testing"

func TestSchedulingRequiresCredentialsAndOCR(t *testing.T) {
	for _, key := range []string{"SYNC_BUILDINGS", "JW_USERNAME", "JW_PASSWORD", "OCR_BASE_URL", "SYNC_ENABLED", "SYNC_CRON", "UPSTREAM_INTERVAL", "UPSTREAM_TIMEOUT", "OCR_TIMEOUT", "SYNC_TIMEOUT", "SNAPSHOT_RETENTION", "SYNC_ALLOW_PARTIAL"} {
		t.Setenv(key, "")
	}
	for key, value := range map[string]string{"DATABASE_URL": "postgres://example.invalid/test", "SYNC_ENABLED": "false", "SYNC_CRON": "0 3 * * *", "UPSTREAM_INTERVAL": "1s", "UPSTREAM_TIMEOUT": "30s", "OCR_TIMEOUT": "15s", "SYNC_TIMEOUT": "24h", "SNAPSHOT_RETENTION": "24h", "SYNC_ALLOW_PARTIAL": "false"} {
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
}
