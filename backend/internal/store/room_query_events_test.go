package store_test

import (
	"testing"
	"time"

	"github.com/w1ndys/easy-qfnu-kjs/backend/internal/testdb"
)

func TestPruneRoomQueryEvents(t *testing.T) {
	s := testdb.Open(t)
	snapshotID := "11111111-1111-4111-8111-111111111111"
	if _, err := s.Pool.Exec(t.Context(), `
		INSERT INTO room_query_events (
			queried_at, snapshot_id, campus_id, campus_name, building_id, building_name,
			date, weekday, start_block, end_block, start_time, end_time, result_count
		) VALUES
		  (now() - interval '91 days', $1, 'A', '样本校区', 'B1', '测试教学楼',
		   '2026-12-07', 1, '0102', '0102', '08:00', '09:30', 1),
		  (now() - interval '89 days', $1, 'A', '样本校区', 'B1', '测试教学楼',
		   '2026-12-07', 1, '0102', '0102', '08:00', '09:30', 2)`,
		snapshotID); err != nil {
		t.Fatal(err)
	}
	removed, err := s.PruneRoomQueryEvents(t.Context(), 90*24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	var remaining int64
	if err := s.Pool.QueryRow(t.Context(), `SELECT count(*) FROM room_query_events`).Scan(&remaining); err != nil {
		t.Fatal(err)
	}
	if removed != 1 || remaining != 1 {
		t.Fatalf("removed = %d, remaining = %d", removed, remaining)
	}
}
