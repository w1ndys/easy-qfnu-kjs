package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/w1ndys/easy-qfnu-kjs/backend/internal/testdb"
)

func TestStaleThreshold(t *testing.T) {
	published := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	threshold := 7 * 24 * time.Hour
	if isStale(published, published.Add(threshold), threshold) {
		t.Fatal("exactly one week should not be stale")
	}
	if !isStale(published, published.Add(threshold+time.Second), threshold) {
		t.Fatal("more than one week should be stale")
	}
	if isStale(time.Time{}, published.Add(threshold+time.Second), threshold) {
		t.Fatal("missing published time should not be marked stale")
	}
}

func TestContextMetadataPostgres(t *testing.T) {
	s := testdb.Open(t)
	mux := http.NewServeMux()
	RegisterQueryRoutes(mux, s, 7*24*time.Hour)
	if _, err := s.Pool.Exec(t.Context(), availableRoomsFixture); err != nil {
		t.Fatal(err)
	}
	readContext := func() map[string]any {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/context", nil))
		body, _ := readResponse(t, w, http.StatusOK)
		data, _ := body["data"].(map[string]any)
		return data
	}
	data := readContext()
	if data["has_data"] != true || data["details_complete"] != true || data["is_stale"] != false {
		t.Fatalf("fresh context = %v", data)
	}
	if _, err := time.Parse(time.RFC3339, data["synced_at"].(string)); err != nil {
		t.Fatalf("synced_at = %v: %v", data["synced_at"], err)
	}
	if _, err := s.Pool.Exec(t.Context(), `
		UPDATE snapshots SET published_at = now() - interval '8 days', details_complete = false WHERE id = $1`, fixtureID); err != nil {
		t.Fatal(err)
	}
	data = readContext()
	if data["details_complete"] != false || data["is_stale"] != true {
		t.Fatalf("stale incomplete context = %v", data)
	}
	if _, err := s.Pool.Exec(t.Context(), `
		UPDATE snapshots SET published_at = now() - interval '6 days', details_complete = true WHERE id = $1`, fixtureID); err != nil {
		t.Fatal(err)
	}
	data = readContext()
	if data["details_complete"] != true || data["is_stale"] != false {
		t.Fatalf("six-day context = %v", data)
	}
}
