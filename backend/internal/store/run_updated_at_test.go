package store_test

import (
	"testing"
	"time"

	"github.com/w1ndys/easy-qfnu-kjs/backend/internal/testdb"
	"github.com/w1ndys/easy-qfnu-kjs/backend/internal/upstream"
)

func TestSyncRunUpdatedAtTracksLifecycle(t *testing.T) {
	s := testdb.Open(t)
	var id string
	if err := s.Pool.QueryRow(t.Context(), `
		INSERT INTO sync_runs(trigger, state, scope)
		VALUES('test', 'running', '{}')
		RETURNING id::text`).Scan(&id); err != nil {
		t.Fatal(err)
	}

	readUpdated := func() time.Time {
		t.Helper()
		var updated time.Time
		if err := s.Pool.QueryRow(t.Context(), `SELECT updated_at FROM sync_runs WHERE id=$1`, id).Scan(&updated); err != nil {
			t.Fatal(err)
		}
		return updated
	}
	if readUpdated().IsZero() {
		t.Fatal("new run has no updated_at")
	}

	if _, err := s.Pool.Exec(t.Context(),
		`UPDATE sync_runs SET updated_at=now()-interval '1 minute' WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	before := readUpdated()
	if err := s.Phase(t.Context(), id, "details"); err != nil {
		t.Fatal(err)
	}
	if after := readUpdated(); !after.After(before) {
		t.Fatalf("phase did not update timestamp: before=%v after=%v", before, after)
	}

	if _, err := s.Pool.Exec(t.Context(),
		`UPDATE sync_runs SET updated_at=now()-interval '1 minute' WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	before = readUpdated()
	if err := s.Finish(t.Context(), id, "failed", "test", upstream.Stats{}); err != nil {
		t.Fatal(err)
	}
	if after := readUpdated(); !after.After(before) {
		t.Fatalf("finish did not update timestamp: before=%v after=%v", before, after)
	}
}
