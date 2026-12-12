package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type CatalogBuilding struct {
	CampusID     string `json:"campus_id" db:"campus_id"`
	CampusName   string `json:"campus_name" db:"campus_name"`
	BuildingName string `json:"building_name" db:"building_name"`
	SourceID     string `json:"-" db:"source_id"`
}

type CatalogBlock struct {
	Weekday   int16  `json:"weekday" db:"weekday"`
	Code      string `json:"code" db:"code"`
	Sections  []int  `json:"sections" db:"sections"`
	StartTime string `json:"start_time" db:"start_time"`
	EndTime   string `json:"end_time" db:"end_time"`
}

type Catalog struct {
	CoverageStart string
	CoverageEnd   string
	Buildings     []CatalogBuilding
	Blocks        []CatalogBlock
}

func (s *Store) ReadCatalog(ctx context.Context, id pgtype.UUID) (Catalog, error) {
	var catalog Catalog
	tx, err := s.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return catalog, err
	}
	defer tx.Rollback(context.Background())

	var start, end pgtype.Date
	err = tx.QueryRow(ctx, `
		SELECT s.coverage_start, s.coverage_end
		FROM active_snapshot a
		LEFT JOIN snapshots s ON s.id = $1 AND s.state IN ('published', 'superseded')
		WHERE a.singleton`, id).Scan(&start, &end)
	if errors.Is(err, pgx.ErrNoRows) {
		return catalog, ErrNoPublishedData
	}
	if err != nil {
		return catalog, err
	}
	if !start.Valid {
		return catalog, ErrSnapshotExpired
	}
	catalog.CoverageStart, catalog.CoverageEnd = start.Time.Format(time.DateOnly), end.Time.Format(time.DateOnly)

	rows, err := tx.Query(ctx, `
		SELECT DISTINCT ON (campus_id, building_id) campus_id, campus_name, building_id AS source_id, building_name
		FROM snapshot_rooms WHERE snapshot_id = $1
		ORDER BY campus_id, building_id, upstream_id`, id)
	if err != nil {
		return catalog, err
	}
	catalog.Buildings, err = pgx.AppendRows(make([]CatalogBuilding, 0), rows, pgx.RowToStructByName[CatalogBuilding])
	if err != nil {
		return catalog, err
	}

	rows, err = tx.Query(ctx, `
		SELECT weekday, code, sections, start_time, end_time FROM snapshot_blocks
		WHERE snapshot_id = $1 ORDER BY weekday, start_time, code`, id)
	if err != nil {
		return catalog, err
	}
	catalog.Blocks, err = pgx.AppendRows(make([]CatalogBlock, 0), rows, pgx.RowToStructByName[CatalogBlock])
	if err != nil {
		return catalog, err
	}
	return catalog, tx.Commit(ctx)
}
