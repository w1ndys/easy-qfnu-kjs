package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

type RoomQueryEvent struct {
	SnapshotID  pgtype.UUID
	Date        time.Time
	CampusID    string
	BuildingID  string
	StartBlock  string
	EndBlock    string
	ResultCount int64
	HasKeyword  bool
}

func (s *Store) RecordRoomQuery(ctx context.Context, event RoomQueryEvent) error {
	date := pgtype.Date{Time: event.Date, Valid: true}
	weekday := int16((int(event.Date.Weekday())+6)%7 + 1)
	_, err := s.Pool.Exec(ctx, `
		WITH day_blocks AS (
			SELECT code, start_time, end_time
			FROM snapshot_blocks
			WHERE snapshot_id = $1 AND weekday = $3
		),
		chosen AS (
			SELECT COALESCE(NULLIF($5, ''), (
			           SELECT code FROM day_blocks ORDER BY start_time, code LIMIT 1
			       )) AS start_code,
			       COALESCE(NULLIF($6, ''), (
			           SELECT code FROM day_blocks ORDER BY start_time DESC, code DESC LIMIT 1
			       )) AS end_code
		),
		resolved_blocks AS (
			SELECT start_block.code AS start_block,
			       start_block.start_time,
			       end_block.code AS end_block,
			       end_block.end_time
			FROM chosen
			JOIN day_blocks start_block ON start_block.code = chosen.start_code
			JOIN day_blocks end_block ON end_block.code = chosen.end_code
		),
		scope AS (
			SELECT campus_name
			FROM snapshot_rooms
			WHERE snapshot_id = $1 AND campus_id = $2
			ORDER BY campus_name
			LIMIT 1
		),
		building AS (
			SELECT building_id, building_name
			FROM snapshot_rooms
			WHERE snapshot_id = $1 AND campus_id = $2 AND $4 <> '' AND building_id = $4
			ORDER BY building_name
			LIMIT 1
		)
		INSERT INTO room_query_events (
			snapshot_id, campus_id, campus_name, building_id, building_name,
			date, weekday, start_block, end_block, start_time, end_time, result_count, has_keyword
		)
		SELECT $1, $2, scope.campus_name,
		       CASE WHEN $4 = '' THEN NULL ELSE building.building_id END,
		       CASE WHEN $4 = '' THEN NULL ELSE building.building_name END,
		       $7, $3, resolved_blocks.start_block, resolved_blocks.end_block,
		       resolved_blocks.start_time, resolved_blocks.end_time, $8, $9
		FROM resolved_blocks
		CROSS JOIN scope
		LEFT JOIN building ON true
		WHERE $4 = '' OR building.building_id IS NOT NULL`,
		event.SnapshotID, event.CampusID, weekday, event.BuildingID,
		event.StartBlock, event.EndBlock, date, event.ResultCount, event.HasKeyword)
	return err
}

func (s *Store) PruneRoomQueryEvents(ctx context.Context, retention time.Duration) (int64, error) {
	tag, err := s.Pool.Exec(ctx, `
		DELETE FROM room_query_events
		WHERE queried_at < now() - make_interval(secs => $1)`, retention.Seconds())
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}
