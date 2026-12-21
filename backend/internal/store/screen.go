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
	Code      string `json:"code"`
	Sections  []int  `json:"sections"`
	StartTime string `json:"start_time"`
	EndTime   string `json:"end_time"`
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

type ScreenBuilding struct {
	SourceBuildingID   string `json:"-" db:"source_building_id"`
	CampusID           string `json:"campus_id" db:"campus_id"`
	CampusName         string `json:"campus_name" db:"campus_name"`
	BuildingName       string `json:"building_name" db:"building_name"`
	RoomsInScope       int64  `json:"rooms_in_scope" db:"rooms_in_scope"`
	Free               int64  `json:"free" db:"free"`
	Occupied           int64  `json:"occupied" db:"occupied"`
	Composite          int64  `json:"composite" db:"composite"`
	Unknown            int64  `json:"unknown" db:"unknown"`
	Missing            int64  `json:"missing" db:"missing"`
	DetailsUnavailable int64  `json:"details_unavailable" db:"details_unavailable"`
}

type ScreenHeatmapCell struct {
	Date          string      `json:"date"`
	Weekday       int         `json:"weekday"`
	Block         ScreenBlock `json:"block"`
	RoomsInScope  int64       `json:"rooms_in_scope"`
	Free          int64       `json:"free"`
	Occupied      int64       `json:"occupied"`
	Composite     int64       `json:"composite"`
	Unknown       int64       `json:"unknown"`
	Missing       int64       `json:"missing"`
	OccupancyRate *float64    `json:"occupancy_rate"`
}

type ScreenRunSummary struct {
	ID            string
	State         string
	Phase         string
	MatricesTotal int
	MatricesDone  int
	DetailsTotal  int64
	DetailsDone   int64
	StartedAt     time.Time
	UpdatedAt     time.Time
}

type ScreenQueryBuilding struct {
	SourceBuildingID string `json:"-" db:"source_building_id"`
	CampusID         string `json:"campus_id" db:"campus_id"`
	CampusName       string `json:"campus_name" db:"campus_name"`
	BuildingName     string `json:"building_name" db:"building_name"`
	QueryCount       int64  `json:"query_count" db:"query_count"`
}

type ScreenQueryTimeRange struct {
	StartBlock string `json:"start_block" db:"start_block"`
	EndBlock   string `json:"end_block" db:"end_block"`
	StartTime  string `json:"start_time" db:"start_time"`
	EndTime    string `json:"end_time" db:"end_time"`
	QueryCount int64  `json:"query_count" db:"query_count"`
}

type ScreenQueryInsights struct {
	WindowDays    int                    `json:"window_days"`
	TotalSearches int64                  `json:"total_searches"`
	TopBuildings  []ScreenQueryBuilding  `json:"top_buildings"`
	TopTimeRanges []ScreenQueryTimeRange `json:"top_time_ranges"`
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
	Buildings       []ScreenBuilding
	Heatmap         []ScreenHeatmapCell
	RunSummary      *ScreenRunSummary
	QueryInsights   ScreenQueryInsights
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

	summary.Buildings, err = readScreenBuildings(ctx, tx, q, date, weekday)
	if err != nil {
		return summary, err
	}
	summary.Heatmap, err = readScreenHeatmap(ctx, tx, q, coverageStart, coverageEnd)
	if err != nil {
		return summary, err
	}
	summary.RunSummary, err = readScreenRunSummary(ctx, tx)
	if err != nil {
		return summary, err
	}
	summary.QueryInsights, err = readScreenQueryInsights(ctx, tx)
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

func readScreenBuildings(ctx context.Context, tx pgx.Tx, q ScreenQuery, date pgtype.Date, weekday int16) ([]ScreenBuilding, error) {
	rows, err := tx.Query(ctx, `
		WITH scoped_observations AS (
			SELECT campus_id, building_id, room_id, state, detail_state
			FROM observations
			WHERE snapshot_id = $1
			  AND date = $2
			  AND weekday = $3
			  AND block_code = $4
			  AND ($5 = '' OR campus_id = $5)
		),
		building_counts AS (
			SELECT r.building_id AS source_building_id,
			       r.campus_id,
			       r.campus_name,
			       r.building_name,
			       count(*) AS rooms_in_scope,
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
			GROUP BY r.campus_id, r.building_id, r.campus_name, r.building_name
		)
		SELECT source_building_id, campus_id, campus_name, building_name,
		       rooms_in_scope, free, occupied, composite, unknown, missing, details_unavailable
		FROM building_counts
		ORDER BY free DESC, campus_id, source_building_id`,
		q.SnapshotID, date, weekday, q.Block, q.CampusID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByName[ScreenBuilding])
}

func readScreenHeatmap(ctx context.Context, tx pgx.Tx, q ScreenQuery, coverageStart, coverageEnd pgtype.Date) ([]ScreenHeatmapCell, error) {
	rows, err := tx.Query(ctx, `
		WITH bounds AS (
			SELECT GREATEST(date_trunc('week', $2::date)::date, $3::date) AS first_day,
			       LEAST(date_trunc('week', $2::date)::date + 6, $4::date) AS last_day
		),
		days AS (
			SELECT generate_series(first_day, last_day, interval '1 day')::date AS date
			FROM bounds
		),
		scope AS (
			SELECT count(*) AS rooms
			FROM snapshot_rooms
			WHERE snapshot_id = $1 AND ($5 = '' OR campus_id = $5)
		),
		observed AS (
			SELECT date,
			       block_code,
			       count(*) AS observed,
			       count(*) FILTER (WHERE state = 'free') AS free,
			       count(*) FILTER (WHERE state IN (
			           'teaching', 'borrowed', 'locked', 'exam',
			           'fixed_change', 'temporary_change', 'cross_mode'
			       )) AS occupied,
			       count(*) FILTER (WHERE state = 'compound') AS composite,
			       count(*) FILTER (WHERE state = 'unknown') AS unknown
			FROM observations
			WHERE snapshot_id = $1
			  AND date BETWEEN (SELECT first_day FROM bounds) AND (SELECT last_day FROM bounds)
			  AND ($5 = '' OR campus_id = $5)
			GROUP BY date, block_code
		)
		SELECT d.date,
		       b.weekday,
		       b.code,
		       b.sections,
		       b.start_time,
		       b.end_time,
		       scope.rooms,
		       COALESCE(o.free, 0),
		       COALESCE(o.occupied, 0),
		       COALESCE(o.composite, 0),
		       COALESCE(o.unknown, 0),
		       GREATEST(scope.rooms - COALESCE(o.observed, 0), 0)
		FROM days d
		JOIN snapshot_blocks b
		  ON b.snapshot_id = $1 AND b.weekday = EXTRACT(ISODOW FROM d.date)::smallint
		CROSS JOIN scope
		LEFT JOIN observed o ON o.date = d.date AND o.block_code = b.code
		ORDER BY d.date, b.start_time, b.code`,
		q.SnapshotID, q.Date, coverageStart, coverageEnd, q.CampusID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	cells := make([]ScreenHeatmapCell, 0)
	for rows.Next() {
		var cell ScreenHeatmapCell
		var date pgtype.Date
		if err := rows.Scan(
			&date,
			&cell.Weekday,
			&cell.Block.Code,
			&cell.Block.Sections,
			&cell.Block.StartTime,
			&cell.Block.EndTime,
			&cell.RoomsInScope,
			&cell.Free,
			&cell.Occupied,
			&cell.Composite,
			&cell.Unknown,
			&cell.Missing,
		); err != nil {
			return nil, err
		}
		cell.Date = date.Time.Format(time.DateOnly)
		denominator := cell.Free + cell.Occupied + cell.Composite
		if denominator > 0 {
			rate := float64(cell.Occupied+cell.Composite) / float64(denominator)
			cell.OccupancyRate = &rate
		}
		cells = append(cells, cell)
	}
	return cells, rows.Err()
}

func readScreenRunSummary(ctx context.Context, tx pgx.Tx) (*ScreenRunSummary, error) {
	var run ScreenRunSummary
	err := tx.QueryRow(ctx, `
		SELECT id::text, state, phase,
		       matrices_total, matrices_done, details_total, details_done,
		       started_at, updated_at
		FROM sync_runs
		ORDER BY started_at DESC, id DESC
		LIMIT 1`).
		Scan(
			&run.ID, &run.State, &run.Phase,
			&run.MatricesTotal, &run.MatricesDone, &run.DetailsTotal, &run.DetailsDone,
			&run.StartedAt, &run.UpdatedAt,
		)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &run, nil
}

func readScreenQueryInsights(ctx context.Context, tx pgx.Tx) (ScreenQueryInsights, error) {
	insights := ScreenQueryInsights{
		WindowDays:    7,
		TopBuildings:  make([]ScreenQueryBuilding, 0),
		TopTimeRanges: make([]ScreenQueryTimeRange, 0),
	}
	if err := tx.QueryRow(ctx, `
		SELECT count(*)
		FROM room_query_events
		WHERE queried_at >= now() - interval '7 days'`).
		Scan(&insights.TotalSearches); err != nil {
		return insights, err
	}

	rows, err := tx.Query(ctx, `
		SELECT campus_id, campus_name, building_id AS source_building_id, building_name,
		       count(*) AS query_count
		FROM room_query_events
		WHERE queried_at >= now() - interval '7 days' AND building_id IS NOT NULL
		GROUP BY campus_id, campus_name, building_id, building_name
		ORDER BY query_count DESC, campus_id, building_id
		LIMIT 8`)
	if err != nil {
		return insights, err
	}
	insights.TopBuildings, err = pgx.CollectRows(rows, pgx.RowToStructByName[ScreenQueryBuilding])
	if err != nil {
		return insights, err
	}
	if insights.TopBuildings == nil {
		insights.TopBuildings = make([]ScreenQueryBuilding, 0)
	}

	rows, err = tx.Query(ctx, `
		SELECT start_block, end_block, start_time, end_time, count(*) AS query_count
		FROM room_query_events
		WHERE queried_at >= now() - interval '7 days'
		GROUP BY start_block, end_block, start_time, end_time
		ORDER BY query_count DESC, start_time, end_time, start_block, end_block
		LIMIT 6`)
	if err != nil {
		return insights, err
	}
	insights.TopTimeRanges, err = pgx.CollectRows(rows, pgx.RowToStructByName[ScreenQueryTimeRange])
	if err != nil {
		return insights, err
	}
	if insights.TopTimeRanges == nil {
		insights.TopTimeRanges = make([]ScreenQueryTimeRange, 0)
	}
	return insights, nil
}
