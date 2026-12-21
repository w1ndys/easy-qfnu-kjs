package store_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/w1ndys/easy-qfnu-kjs/backend/internal/store"
	"github.com/w1ndys/easy-qfnu-kjs/backend/internal/testdb"
)

const benchmarkSnapshotID = "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee"

const screenBenchmarkFixture = `
INSERT INTO sync_runs (id, trigger, state, phase, scope, term, started_at, finished_at, updated_at)
VALUES ('eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee', 'benchmark', 'succeeded', 'published', '{}', 'benchmark',
        '2026-12-21T00:00:00Z', '2026-12-21T00:05:00Z', '2026-12-21T00:05:00Z');
INSERT INTO snapshots (id, state, term, mode, first_monday, coverage_start, coverage_end,
                       published_at, details_complete)
VALUES ('eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee', 'published', 'benchmark', 'benchmark',
        '2026-12-21', '2026-12-21', '2026-12-27', '2026-12-21T00:05:00Z', true);
INSERT INTO snapshot_rooms (snapshot_id, campus_id, building_id, upstream_id,
                            campus_name, building_name, name)
SELECT 'eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee', 'A',
       'B' || lpad(((n / 100) + 1)::text, 3, '0'),
       'R' || lpad(((n % 100) + 1)::text, 3, '0'),
       '基准校区',
       '基准楼' || lpad(((n / 100) + 1)::text, 3, '0'),
       '房间' || lpad((n + 1)::text, 5, '0')
FROM generate_series(0, 9999) AS n;
INSERT INTO snapshot_blocks (snapshot_id, weekday, code, sections, start_time, end_time)
SELECT 'eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee', weekday,
       block.code, block.sections, block.start_time, block.end_time
FROM generate_series(1, 7) AS weekday
CROSS JOIN (VALUES
    ('0102', ARRAY[1, 2], '08:00', '09:30'),
    ('030405', ARRAY[3, 4, 5], '10:00', '12:15'),
    ('0607', ARRAY[6, 7], '14:00', '15:30'),
    ('0809', ARRAY[8, 9], '16:00', '17:30'),
    ('101112', ARRAY[10, 11, 12], '19:00', '21:15')
) AS block(code, sections, start_time, end_time);
INSERT INTO matrix_jobs (snapshot_id, campus_id, building_id, week, context)
SELECT DISTINCT snapshot_id, campus_id, building_id, 1, '{}'::jsonb
FROM snapshot_rooms
WHERE snapshot_id = 'eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee';
WITH numbered_rooms AS (
    SELECT row_number() OVER (ORDER BY building_id, upstream_id) AS n, *
    FROM snapshot_rooms
    WHERE snapshot_id = 'eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee'
),
numbered_blocks AS (
    SELECT *,
           CASE code
               WHEN '0102' THEN 1 WHEN '030405' THEN 2 WHEN '0607' THEN 3
               WHEN '0809' THEN 4 ELSE 5
           END AS block_no
    FROM snapshot_blocks
    WHERE snapshot_id = 'eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee'
),
computed AS (
    SELECT room.n, room.snapshot_id, room.campus_id, room.building_id, room.upstream_id,
           block.weekday, block.code,
           mod(room.n + block.weekday * 3 + block.block_no * 7, 10) AS bucket
    FROM numbered_rooms room
    CROSS JOIN numbered_blocks block
    WHERE mod(room.n + block.weekday * 2 + block.block_no * 3, 19) <> 0
)
INSERT INTO observations (snapshot_id, campus_id, building_id, room_id, matrix_id,
                          date, weekday, block_code, raw, state, detail_state)
SELECT computed.snapshot_id, computed.campus_id, computed.building_id, computed.upstream_id, matrix.id,
       DATE '2026-12-21' + computed.weekday - 1, computed.weekday, computed.code,
       CASE computed.bucket WHEN 7 THEN '◆' WHEN 8 THEN '◆Ｊ' WHEN 9 THEN '?' ELSE '' END,
       CASE computed.bucket
           WHEN 7 THEN 'teaching' WHEN 8 THEN 'compound' WHEN 9 THEN 'unknown' ELSE 'free'
       END,
       CASE
           WHEN computed.bucket < 7 THEN 'not_applicable'
           WHEN computed.bucket = 7 AND mod(computed.n, 20) = 0 THEN 'unavailable'
           ELSE 'empty'
       END
FROM computed
JOIN matrix_jobs matrix
  ON matrix.snapshot_id = computed.snapshot_id
 AND matrix.campus_id = computed.campus_id
 AND matrix.building_id = computed.building_id
 AND matrix.week = 1;
INSERT INTO room_query_events (
    queried_at, snapshot_id, campus_id, campus_name, building_id, building_name,
    date, weekday, start_block, end_block, start_time, end_time, result_count, has_keyword
)
SELECT now() - make_interval(mins => n % 10079),
       'eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee', 'A', '基准校区',
       CASE WHEN n % 5 = 0 THEN NULL ELSE 'B' || lpad(((n % 100) + 1)::text, 3, '0') END,
       CASE WHEN n % 5 = 0 THEN NULL ELSE '基准楼' || lpad(((n % 100) + 1)::text, 3, '0') END,
       DATE '2026-12-21', 1,
       CASE WHEN n % 2 = 0 THEN '0102' ELSE '030405' END,
       CASE WHEN n % 2 = 0 THEN '0102' ELSE '030405' END,
       CASE WHEN n % 2 = 0 THEN '08:00' ELSE '10:00' END,
       CASE WHEN n % 2 = 0 THEN '09:30' ELSE '12:15' END,
       n % 100, n % 3 = 0
FROM generate_series(1, 20000) AS n;
INSERT INTO active_snapshot (snapshot_id)
VALUES ('eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee');
ANALYZE snapshot_rooms;
ANALYZE snapshot_blocks;
ANALYZE matrix_jobs;
ANALYZE observations;
ANALYZE room_query_events;
`

func BenchmarkReadScreenSummary(b *testing.B) {
	s := testdb.Open(b)
	if _, err := s.Pool.Exec(b.Context(), screenBenchmarkFixture); err != nil {
		b.Fatal(err)
	}
	var snapshotID pgtype.UUID
	if err := snapshotID.Scan(benchmarkSnapshotID); err != nil {
		b.Fatal(err)
	}
	query := store.ScreenQuery{
		SnapshotID: snapshotID,
		Date:       time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC),
		Block:      "0102",
	}

	b.ResetTimer()
	for range b.N {
		summary, err := s.ReadScreenSummary(b.Context(), query)
		if err != nil {
			b.Fatal(err)
		}
		if summary.Totals.RoomsInScope != 10_000 || len(summary.Buildings) != 100 ||
			len(summary.Heatmap) != 35 || summary.QueryInsights.TotalSearches != 20_000 {
			b.Fatalf("unexpected benchmark result: %+v", summary.Totals)
		}
	}
}
