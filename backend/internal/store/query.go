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

type CurrentSnapshot struct {
	ID              string
	PublishedAt     time.Time
	DetailsComplete bool
}

func (s *Store) ReadCurrentSnapshot(ctx context.Context) (CurrentSnapshot, error) {
	var current CurrentSnapshot
	var publishedAt pgtype.Timestamptz
	err := s.Pool.QueryRow(ctx, `
		SELECT a.snapshot_id::text, s.published_at, s.details_complete
		FROM active_snapshot a
		JOIN snapshots s ON s.id = a.snapshot_id
		WHERE a.singleton`).Scan(&current.ID, &publishedAt, &current.DetailsComplete)
	if errors.Is(err, pgx.ErrNoRows) {
		return CurrentSnapshot{}, nil
	}
	if publishedAt.Valid {
		current.PublishedAt = publishedAt.Time
	}
	return current, err
}

type AvailableRoomsQuery struct {
	SnapshotID pgtype.UUID
	Date       time.Time
	StartBlock string // Empty starts at the day's first block.
	EndBlock   string // Empty ends at the day's last block.
	CampusID   string
	BuildingID string // Empty selects all buildings in CampusID.
	Keyword    string // Empty matches all room names; otherwise a literal substring.
	Page       int
	PageSize   int
}

type AvailableRoom struct {
	SourceBuildingID string `json:"-"`
	UpstreamRoomID   string `json:"upstream_room_id"`
	RoomName         string `json:"room_name"`
	BuildingName     string `json:"building_name"`
	CampusName       string `json:"campus_name"`
}

type AvailableRoomsResult struct {
	Items []AvailableRoom
	Total int64
}

func (s *Store) ListAvailableRooms(ctx context.Context, q AvailableRoomsQuery) (AvailableRoomsResult, error) {
	var result AvailableRoomsResult
	// Keep validation and the room list on the same database view, even if a
	// concurrent publication and cleanup remove the requested snapshot.
	tx, err := s.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return result, err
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
		return result, ErrNoPublishedData
	case err != nil:
		return result, err
	case !snapshotExists:
		return result, ErrSnapshotExpired
	case !covered:
		return result, ErrDateOutOfCoverage
	}

	start, end := 0, len(dayBlocks)-1
	if q.StartBlock != "" {
		start = slices.Index(dayBlocks, q.StartBlock)
	}
	if q.EndBlock != "" {
		end = slices.Index(dayBlocks, q.EndBlock)
	}
	if start < 0 || end < 0 {
		return result, ErrInvalidBlock
	}
	if start > end {
		return result, ErrInvalidBlockRange
	}
	if !locationExists {
		return result, ErrLocationNotFound
	}
	blocks := dayBlocks[start : end+1]

	err = tx.QueryRow(ctx, `
		SELECT count(*)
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
		                     AND ($7 = '' OR strpos(lower(r.name), lower($7)) > 0)`,
		q.SnapshotID, date, weekday, blocks, q.CampusID, q.BuildingID, q.Keyword).Scan(&result.Total)
	if err != nil {
		return result, err
	}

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
		ORDER BY available.building_id, available.room_id
		LIMIT $8 OFFSET $9`, q.SnapshotID, date, weekday, blocks, q.CampusID, q.BuildingID, q.Keyword,
		q.PageSize, (q.Page-1)*q.PageSize)
	if err != nil {
		return result, err
	}
	result.Items, err = pgx.AppendRows(make([]AvailableRoom, 0), rows, func(row pgx.CollectableRow) (AvailableRoom, error) {
		var room AvailableRoom
		err := row.Scan(&room.UpstreamRoomID, &room.RoomName, &room.BuildingName, &room.CampusName, &room.SourceBuildingID)
		return room, err
	})
	if err != nil {
		return result, err
	}
	if err := tx.Commit(ctx); err != nil {
		return result, err
	}
	return result, nil
}
