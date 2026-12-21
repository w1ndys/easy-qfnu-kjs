package store

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

var (
	ErrNoPublishedData   = errors.New("no published data")
	ErrSnapshotExpired   = errors.New("snapshot expired")
	ErrDateOutOfCoverage = errors.New("date out of coverage")
	ErrInvalidBlock      = errors.New("invalid block for date")
	ErrInvalidBlockRange = errors.New("invalid block range")
	ErrLocationNotFound  = errors.New("campus or building not found")
)

func (s *Store) CurrentSnapshotID(ctx context.Context) (string, error) {
	var id string
	err := s.Pool.QueryRow(ctx, `SELECT snapshot_id::text FROM active_snapshot`).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return id, err
}

type AvailableRoomsQuery struct {
	SnapshotID pgtype.UUID
	Date       time.Time
	StartBlock string // Empty starts at the day's first block.
	EndBlock   string // Empty ends at the day's last block.
	CampusID   string
	BuildingID string // Empty selects all buildings in CampusID.
	Keyword    string // Empty matches all room names; otherwise a literal substring.
}

type AvailableRoom struct {
	SourceBuildingID string `json:"-"`
	UpstreamRoomID   string `json:"upstream_room_id"`
	RoomName         string `json:"room_name"`
	BuildingName     string `json:"building_name"`
	CampusName       string `json:"campus_name"`
}

func (s *Store) ListAvailableRooms(ctx context.Context, q AvailableRoomsQuery) ([]AvailableRoom, error) {
	// Keep validation and the room list on the same database view, even if a
	// concurrent publication and cleanup remove the requested snapshot.
	tx, err := s.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(context.Background())

	date := pgtype.Date{Time: q.Date, Valid: true}
	weekday := int16((int(q.Date.Weekday())+6)%7 + 1)
	var snapshotExists, covered, locationExists bool
	var dayBlocks []string
	err = tx.QueryRow(ctx, `
		SELECT s.id IS NOT NULL,
		       COALESCE($2::date BETWEEN s.coverage_start AND s.coverage_end, false),
		       ARRAY(SELECT b.code FROM snapshot_blocks b WHERE b.snapshot_id = s.id AND b.weekday = $3 ORDER BY b.start_time, b.code),
		       EXISTS (SELECT 1 FROM snapshot_rooms r WHERE r.snapshot_id = s.id AND r.campus_id = $4 AND ($5 = '' OR r.building_id = $5))
		FROM active_snapshot a
		LEFT JOIN snapshots s ON s.id = $1 AND s.state IN ('published', 'superseded')
		WHERE a.singleton`, q.SnapshotID, date, weekday, q.CampusID, q.BuildingID).
		Scan(&snapshotExists, &covered, &dayBlocks, &locationExists)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return nil, ErrNoPublishedData
	case err != nil:
		return nil, err
	case !snapshotExists:
		return nil, ErrSnapshotExpired
	case !covered:
		return nil, ErrDateOutOfCoverage
	}

	start, end := 0, len(dayBlocks)-1
	if q.StartBlock != "" {
		start = slices.Index(dayBlocks, q.StartBlock)
	}
	if q.EndBlock != "" {
		end = slices.Index(dayBlocks, q.EndBlock)
	}
	if start < 0 || end < 0 {
		return nil, ErrInvalidBlock
	}
	if start > end {
		return nil, ErrInvalidBlockRange
	}
	if !locationExists {
		return nil, ErrLocationNotFound
	}
	blocks := dayBlocks[start : end+1]

	// Each room has at most one observation per date and block. Matching the
	// range's block count excludes both occupied and missing observations.
	rows, err := tx.Query(ctx, `
		SELECT r.upstream_id, r.name, r.building_name, r.campus_name, r.building_id
		FROM (
			SELECT o.building_id, o.room_id
			FROM observations o
			WHERE o.snapshot_id = $1 AND o.date = $2 AND o.weekday = $3 AND o.block_code = ANY($4::text[])
			  AND o.campus_id = $5 AND ($6 = '' OR o.building_id = $6) AND o.state = 'free'
			GROUP BY o.building_id, o.room_id
			HAVING count(*) = cardinality($4::text[])
		) available
		JOIN snapshot_rooms r ON r.snapshot_id = $1 AND r.campus_id = $5
		                     AND r.building_id = available.building_id AND r.upstream_id = available.room_id
			                     AND ($7 = '' OR strpos(lower(r.name), lower($7)) > 0)
			ORDER BY available.building_id, available.room_id`, q.SnapshotID, date, weekday, blocks, q.CampusID, q.BuildingID, q.Keyword)
	if err != nil {
		return nil, err
	}
	rooms, err := pgx.AppendRows(make([]AvailableRoom, 0), rows, func(row pgx.CollectableRow) (AvailableRoom, error) {
		var room AvailableRoom
		err := row.Scan(&room.UpstreamRoomID, &room.RoomName, &room.BuildingName, &room.CampusName, &room.SourceBuildingID)
		return room, err
	})
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return rooms, nil
}
