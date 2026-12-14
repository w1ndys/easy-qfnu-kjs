package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

var (
	ErrNoPublishedData   = errors.New("no published data")
	ErrSnapshotExpired   = errors.New("snapshot expired")
	ErrDateOutOfCoverage = errors.New("date out of coverage")
	ErrInvalidBlock      = errors.New("invalid block for date")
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
	Block      string
	CampusID   string
	BuildingID string // Empty selects all buildings in CampusID.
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
	var snapshotExists, covered, blockExists, locationExists bool
	err = tx.QueryRow(ctx, `
		SELECT s.id IS NOT NULL,
		       COALESCE($2::date BETWEEN s.coverage_start AND s.coverage_end, false),
		       EXISTS (SELECT 1 FROM snapshot_blocks b WHERE b.snapshot_id = s.id AND b.weekday = $3 AND b.code = $4),
		       EXISTS (SELECT 1 FROM snapshot_rooms r WHERE r.snapshot_id = s.id AND r.campus_id = $5 AND ($6 = '' OR r.building_id = $6))
		FROM active_snapshot a
		LEFT JOIN snapshots s ON s.id = $1 AND s.state IN ('published', 'superseded')
		WHERE a.singleton`, q.SnapshotID, date, weekday, q.Block, q.CampusID, q.BuildingID).
		Scan(&snapshotExists, &covered, &blockExists, &locationExists)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return nil, ErrNoPublishedData
	case err != nil:
		return nil, err
	case !snapshotExists:
		return nil, ErrSnapshotExpired
	case !covered:
		return nil, ErrDateOutOfCoverage
	case !blockExists:
		return nil, ErrInvalidBlock
	case !locationExists:
		return nil, ErrLocationNotFound
	}

	rows, err := tx.Query(ctx, `
		SELECT r.upstream_id, r.name, r.building_name, r.campus_name, r.building_id
		FROM observations o
		JOIN snapshot_rooms r ON (r.snapshot_id, r.campus_id, r.building_id, r.upstream_id) =
		                         (o.snapshot_id, o.campus_id, o.building_id, o.room_id)
		WHERE o.snapshot_id = $1 AND o.date = $2 AND o.weekday = $3 AND o.block_code = $4
		  AND o.campus_id = $5 AND ($6 = '' OR o.building_id = $6) AND o.state = 'free'
		ORDER BY o.building_id, o.room_id`, q.SnapshotID, date, weekday, q.Block, q.CampusID, q.BuildingID)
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
