package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type RoomDetailsQuery struct {
	SnapshotID     pgtype.UUID
	Date           time.Time
	CampusID       string
	BuildingID     string
	UpstreamRoomID string
	BlockCode      string
}

type RoomDetailRecord struct {
	Course   string `json:"course,omitempty"`
	RawWeeks string `json:"raw_weeks,omitempty"`
	TimeFlag string `json:"time_flag,omitempty"`
}

type RoomDetails struct {
	CampusName   string
	BuildingName string
	RoomName     string
	State        string
	DetailStatus string
	Records      []RoomDetailRecord
}

func (s *Store) ReadRoomDetails(ctx context.Context, q RoomDetailsQuery) (RoomDetails, error) {
	var details RoomDetails
	tx, err := s.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return details, err
	}
	defer tx.Rollback(context.Background())

	date := pgtype.Date{Time: q.Date, Valid: true}
	weekday := int16((int(q.Date.Weekday())+6)%7 + 1)
	var snapshotExists, covered, blockExists, roomExists bool
	var campusName, buildingName, roomName pgtype.Text
	err = tx.QueryRow(ctx, `
		SELECT s.id IS NOT NULL,
		       COALESCE($2::date BETWEEN s.coverage_start AND s.coverage_end, false),
		       EXISTS (SELECT 1 FROM snapshot_blocks b
		               WHERE b.snapshot_id = s.id AND b.weekday = $6 AND b.code = $7),
		       r.name IS NOT NULL,
		       r.campus_name, r.building_name, r.name
		FROM active_snapshot a
		LEFT JOIN snapshots s ON s.id = $1 AND s.state IN ('published', 'superseded')
		LEFT JOIN snapshot_rooms r ON r.snapshot_id = s.id
		       AND r.campus_id = $3 AND r.building_id = $4 AND r.upstream_id = $5
		WHERE a.singleton`, q.SnapshotID, date, q.CampusID, q.BuildingID, q.UpstreamRoomID, weekday, q.BlockCode).
		Scan(&snapshotExists, &covered, &blockExists, &roomExists, &campusName, &buildingName, &roomName)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return details, ErrNoPublishedData
	case err != nil:
		return details, err
	case !snapshotExists:
		return details, ErrSnapshotExpired
	case !covered:
		return details, ErrDateOutOfCoverage
	case !blockExists:
		return details, ErrInvalidBlock
	case !roomExists:
		return details, ErrLocationNotFound
	}
	details.CampusName, details.BuildingName, details.RoomName = campusName.String, buildingName.String, roomName.String

	// Only the confirmed public projection is selected from stored fields;
	// personal and source-only fields never leave the database.
	var recordsJSON []byte
	err = tx.QueryRow(ctx, `
		SELECT o.state, o.detail_state,
		       COALESCE((
		           SELECT jsonb_agg(jsonb_build_object(
		               'course', d.fields->>'课程',
		               'raw_weeks', d.fields->>'周次',
		               'time_flag', d.fields->>'时间标志'
		           ) ORDER BY d.ordinal)
		           FROM cell_details d
		           WHERE d.observation_id = o.id
		       ), '[]'::jsonb)
		FROM observations o
		WHERE o.snapshot_id = $1 AND o.campus_id = $2 AND o.building_id = $3 AND o.room_id = $4
		  AND o.date = $5 AND o.weekday = $6 AND o.block_code = $7`,
		q.SnapshotID, q.CampusID, q.BuildingID, q.UpstreamRoomID, date, weekday, q.BlockCode).
		Scan(&details.State, &details.DetailStatus, &recordsJSON)
	if errors.Is(err, pgx.ErrNoRows) {
		return details, ErrLocationNotFound
	}
	if err != nil {
		return details, err
	}
	details.Records = make([]RoomDetailRecord, 0)
	if err := json.Unmarshal(recordsJSON, &details.Records); err != nil {
		return details, err
	}
	return details, tx.Commit(ctx)
}
