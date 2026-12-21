package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type ScreenQuery struct {
	SnapshotID pgtype.UUID
	Date       time.Time
	Block      string
	CampusID   string
}

type ScreenBlock struct {
	Code      string
	Sections  []int
	StartTime string
	EndTime   string
}

type ScreenTotals struct {
	SnapshotRooms      int64 `json:"snapshot_rooms"`
	RoomsInScope       int64 `json:"rooms_in_scope"`
	Free               int64 `json:"free"`
	Occupied           int64 `json:"occupied"`
	Composite          int64 `json:"composite"`
	Unknown            int64 `json:"unknown"`
	Missing            int64 `json:"missing"`
	DetailsUnavailable int64 `json:"details_unavailable"`
}

type ScreenSummary struct {
	SnapshotID      string
	Term            string
	PublishedAt     time.Time
	CoverageStart   string
	CoverageEnd     string
	DetailsComplete bool
	Weekday         int
	Block           ScreenBlock
	CampusID        string
	CampusName      string
	Totals          ScreenTotals
}

func (s *Store) ReadScreenSummary(ctx context.Context, q ScreenQuery) (ScreenSummary, error) {
	var summary ScreenSummary
	tx, err := s.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return summary, err
	}
	defer tx.Rollback(context.Background())

	date := pgtype.Date{Time: q.Date, Valid: true}
	weekday := int16((int(q.Date.Weekday())+6)%7 + 1)
	var snapshotExists, covered bool
	var term pgtype.Text
	var publishedAt pgtype.Timestamptz
	var coverageStart, coverageEnd pgtype.Date
	err = tx.QueryRow(ctx, `
		SELECT s.id IS NOT NULL,
		       s.term,
		       s.published_at,
		       s.coverage_start,
		       s.coverage_end,
		       COALESCE(s.details_complete, false),
		       COALESCE($2::date BETWEEN s.coverage_start AND s.coverage_end, false)
		FROM active_snapshot a
		LEFT JOIN snapshots s ON s.id = $1 AND s.state IN ('published', 'superseded')
		WHERE a.singleton`, q.SnapshotID, date).
		Scan(&snapshotExists, &term, &publishedAt, &coverageStart, &coverageEnd,
			&summary.DetailsComplete, &covered)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return summary, ErrNoPublishedData
	case err != nil:
		return summary, err
	case !snapshotExists:
		return summary, ErrSnapshotExpired
	case !covered:
		return summary, ErrDateOutOfCoverage
	}

	err = tx.QueryRow(ctx, `
		SELECT code, sections, start_time, end_time
		FROM snapshot_blocks
		WHERE snapshot_id = $1 AND weekday = $2 AND code = $3`,
		q.SnapshotID, weekday, q.Block).
		Scan(&summary.Block.Code, &summary.Block.Sections, &summary.Block.StartTime, &summary.Block.EndTime)
	if errors.Is(err, pgx.ErrNoRows) {
		return summary, ErrInvalidBlock
	}
	if err != nil {
		return summary, err
	}

	if q.CampusID != "" {
		err = tx.QueryRow(ctx, `
			SELECT campus_name
			FROM snapshot_rooms
			WHERE snapshot_id = $1 AND campus_id = $2
			ORDER BY campus_name
			LIMIT 1`, q.SnapshotID, q.CampusID).Scan(&summary.CampusName)
		if errors.Is(err, pgx.ErrNoRows) {
			return summary, ErrLocationNotFound
		}
		if err != nil {
			return summary, err
		}
		summary.CampusID = q.CampusID
	}

	err = tx.QueryRow(ctx, `
		WITH scoped_observations AS (
			SELECT campus_id, building_id, room_id, state, detail_state
			FROM observations
			WHERE snapshot_id = $1
			  AND date = $2
			  AND weekday = $3
			  AND block_code = $4
			  AND ($5 = '' OR campus_id = $5)
		),
		counts AS (
			SELECT count(*) AS rooms_in_scope,
			       count(*) FILTER (WHERE o.state = 'free') AS free,
			       count(*) FILTER (WHERE o.state IN (
			           'teaching', 'borrowed', 'locked', 'exam',
			           'fixed_change', 'temporary_change', 'cross_mode'
			       )) AS occupied,
			       count(*) FILTER (WHERE o.state = 'compound') AS composite,
			       count(*) FILTER (WHERE o.state = 'unknown') AS unknown,
			       count(*) FILTER (WHERE o.room_id IS NULL) AS missing,
			       count(*) FILTER (WHERE o.detail_state = 'unavailable') AS details_unavailable
			FROM snapshot_rooms r
			LEFT JOIN scoped_observations o
			       ON o.campus_id = r.campus_id
			      AND o.building_id = r.building_id
			      AND o.room_id = r.upstream_id
			WHERE r.snapshot_id = $1 AND ($5 = '' OR r.campus_id = $5)
		)
		SELECT
			(SELECT count(*) FROM snapshot_rooms WHERE snapshot_id = $1),
			counts.rooms_in_scope,
			counts.free,
			counts.occupied,
			counts.composite,
			counts.unknown,
			counts.missing,
			counts.details_unavailable
		FROM counts`,
		q.SnapshotID, date, weekday, q.Block, q.CampusID).
		Scan(
			&summary.Totals.SnapshotRooms,
			&summary.Totals.RoomsInScope,
			&summary.Totals.Free,
			&summary.Totals.Occupied,
			&summary.Totals.Composite,
			&summary.Totals.Unknown,
			&summary.Totals.Missing,
			&summary.Totals.DetailsUnavailable,
		)
	if err != nil {
		return summary, err
	}
	if err := tx.Commit(ctx); err != nil {
		return summary, err
	}

	summary.SnapshotID = q.SnapshotID.String()
	summary.Term = term.String
	summary.Weekday = int(weekday)
	if publishedAt.Valid {
		summary.PublishedAt = publishedAt.Time
	}
	summary.CoverageStart = coverageStart.Time.Format(time.DateOnly)
	summary.CoverageEnd = coverageEnd.Time.Format(time.DateOnly)
	return summary, nil
}
