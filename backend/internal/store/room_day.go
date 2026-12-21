package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type RoomDayQuery struct {
	SnapshotID     pgtype.UUID
	Date           time.Time
	CampusID       string
	BuildingID     string
	UpstreamRoomID string
}

type RoomDayBlock struct {
	Code      string `json:"code" db:"code"`
	Sections  []int  `json:"sections" db:"sections"`
	StartTime string `json:"start_time" db:"start_time"`
	EndTime   string `json:"end_time" db:"end_time"`
	State     string `json:"state" db:"state"`
}

type RoomDay struct {
	CampusName   string
	BuildingName string
	RoomName     string
	Blocks       []RoomDayBlock
}

func (s *Store) ReadRoomDay(ctx context.Context, q RoomDayQuery) (RoomDay, error) {
	var day RoomDay
	tx, err := s.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return day, err
	}
	defer tx.Rollback(context.Background())

	date := pgtype.Date{Time: q.Date, Valid: true}
	weekday := int16((int(q.Date.Weekday())+6)%7 + 1)
	var snapshotExists, covered bool
	var campusName, buildingName, roomName pgtype.Text
	err = tx.QueryRow(ctx, `
		SELECT s.id IS NOT NULL,
		       COALESCE($2::date BETWEEN s.coverage_start AND s.coverage_end, false),
		       r.campus_name, r.building_name, r.name
		FROM active_snapshot a
		LEFT JOIN snapshots s ON s.id = $1 AND s.state IN ('published', 'superseded')
		LEFT JOIN snapshot_rooms r ON r.snapshot_id = s.id
		       AND r.campus_id = $3 AND r.building_id = $4 AND r.upstream_id = $5
		WHERE a.singleton`, q.SnapshotID, date, q.CampusID, q.BuildingID, q.UpstreamRoomID).
		Scan(&snapshotExists, &covered, &campusName, &buildingName, &roomName)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return day, ErrNoPublishedData
	case err != nil:
		return day, err
	case !snapshotExists:
		return day, ErrSnapshotExpired
	case !covered:
		return day, ErrDateOutOfCoverage
	case !roomName.Valid:
		return day, ErrLocationNotFound
	}
	day.CampusName, day.BuildingName, day.RoomName = campusName.String, buildingName.String, roomName.String

	// The day list follows the weekday catalog, so blocks without a stored
	// observation remain visible as missing rather than disappearing.
	rows, err := tx.Query(ctx, `
		SELECT b.code, b.sections, b.start_time, b.end_time, COALESCE(o.state, 'missing') AS state
		FROM snapshot_blocks b
		LEFT JOIN observations o ON o.snapshot_id = b.snapshot_id AND o.weekday = b.weekday
		       AND o.campus_id = $2 AND o.building_id = $3 AND o.room_id = $4
		       AND o.date = $5 AND o.block_code = b.code
		WHERE b.snapshot_id = $1 AND b.weekday = $6
		ORDER BY b.start_time, b.code`, q.SnapshotID, q.CampusID, q.BuildingID, q.UpstreamRoomID, date, weekday)
	if err != nil {
		return day, err
	}
	day.Blocks, err = pgx.AppendRows(make([]RoomDayBlock, 0), rows, pgx.RowToStructByName[RoomDayBlock])
	if err != nil {
		return day, err
	}
	return day, tx.Commit(ctx)
}
