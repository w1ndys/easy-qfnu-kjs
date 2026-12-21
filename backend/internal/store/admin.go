package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

var ErrAdminSessionNotFound = errors.New("admin session not found")
var ErrAdminRunNotFound = errors.New("admin run not found")

type AdminSession struct {
	TokenHash   string
	CSRFHash    string
	Fingerprint string
	ExpiresAt   time.Time
}

type AdminSnapshot struct {
	ID              string
	Term            string
	CoverageStart   string
	CoverageEnd     string
	PublishedAt     time.Time
	DetailsComplete bool
}

type AdminRun struct {
	ID            string
	Trigger       string
	State         string
	Phase         string
	StartedAt     time.Time
	FinishedAt    *time.Time
	MatricesTotal int
	MatricesDone  int
	DetailsTotal  int64
	DetailsDone   int64
	DetailsFailed int64
	ErrorCode     *string
}

type AdminOverview struct {
	Snapshot  *AdminSnapshot
	LatestRun *AdminRun
}

type AdminRunDetail struct {
	AdminRun
	Term            *string
	Buildings       []string
	AllowPartial    bool
	CancelRequested bool
}

type AdminRunError struct {
	ID            int64
	Phase         string
	CampusID      *string
	BuildingID    *string
	Week          *int
	ObservationID *int64
	Code          string
	CreatedAt     time.Time
}

type AdminRunList struct {
	Items []AdminRun
	Total int64
}

type AdminRunErrorList struct {
	Items []AdminRunError
	Total int64
}

func (s *Store) CreateAdminSession(ctx context.Context, tokenHash, csrfHash, fingerprint string, expiresAt time.Time) error {
	if _, err := s.Pool.Exec(ctx, `DELETE FROM admin_sessions WHERE expires_at <= now()`); err != nil {
		return err
	}
	_, err := s.Pool.Exec(ctx, `
		INSERT INTO admin_sessions(token_hash, csrf_hash, fingerprint, expires_at)
		VALUES($1, $2, $3, $4)`, tokenHash, csrfHash, fingerprint, expiresAt)
	return err
}

func (s *Store) GetAdminSession(ctx context.Context, tokenHash string, now time.Time) (AdminSession, error) {
	var session AdminSession
	err := s.Pool.QueryRow(ctx, `
		SELECT token_hash, csrf_hash, fingerprint, expires_at
		FROM admin_sessions
		WHERE token_hash = $1 AND expires_at > $2`, tokenHash, now).
		Scan(&session.TokenHash, &session.CSRFHash, &session.Fingerprint, &session.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return AdminSession{}, ErrAdminSessionNotFound
	}
	return session, err
}

func (s *Store) DeleteAdminSession(ctx context.Context, tokenHash string) error {
	_, err := s.Pool.Exec(ctx, `DELETE FROM admin_sessions WHERE token_hash = $1`, tokenHash)
	return err
}

func (s *Store) ReadAdminOverview(ctx context.Context) (AdminOverview, error) {
	var overview AdminOverview
	tx, err := s.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return overview, err
	}
	defer tx.Rollback(context.Background())

	var snapshot AdminSnapshot
	var publishedAt pgtype.Timestamptz
	err = tx.QueryRow(ctx, `
		SELECT s.id::text, s.term, to_char(s.coverage_start, 'YYYY-MM-DD'), to_char(s.coverage_end, 'YYYY-MM-DD'),
		       s.published_at, s.details_complete
		FROM active_snapshot a
		JOIN snapshots s ON s.id = a.snapshot_id
		WHERE a.singleton`).
		Scan(&snapshot.ID, &snapshot.Term, &snapshot.CoverageStart, &snapshot.CoverageEnd, &publishedAt, &snapshot.DetailsComplete)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return overview, err
	}
	if err == nil {
		if publishedAt.Valid {
			snapshot.PublishedAt = publishedAt.Time
		}
		overview.Snapshot = &snapshot
	}

	run, err := scanAdminRun(tx.QueryRow(ctx, `
		SELECT id::text, trigger, state, phase, started_at, finished_at,
		       matrices_total, matrices_done, details_total, details_done, details_failed, error_code
		FROM sync_runs
		ORDER BY started_at DESC, id DESC
		LIMIT 1`))
	if err == nil {
		overview.LatestRun = &run
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return overview, err
	}
	return overview, tx.Commit(ctx)
}

func scanAdminRun(row pgx.Row) (AdminRun, error) {
	var run AdminRun
	var finishedAt pgtype.Timestamptz
	var errorCode pgtype.Text
	err := row.Scan(&run.ID, &run.Trigger, &run.State, &run.Phase, &run.StartedAt, &finishedAt,
		&run.MatricesTotal, &run.MatricesDone, &run.DetailsTotal, &run.DetailsDone, &run.DetailsFailed, &errorCode)
	if err != nil {
		return run, err
	}
	if finishedAt.Valid {
		finished := finishedAt.Time
		run.FinishedAt = &finished
	}
	if errorCode.Valid {
		code := errorCode.String
		run.ErrorCode = &code
	}
	return run, nil
}

func (s *Store) ListAdminRuns(ctx context.Context, page, pageSize int) (AdminRunList, error) {
	var list AdminRunList
	tx, err := s.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return list, err
	}
	defer tx.Rollback(context.Background())
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM sync_runs`).Scan(&list.Total); err != nil {
		return list, err
	}
	rows, err := tx.Query(ctx, `
		SELECT id::text, trigger, state, phase, started_at, finished_at,
		       matrices_total, matrices_done, details_total, details_done, details_failed, error_code
		FROM sync_runs
		ORDER BY started_at DESC, id DESC
		LIMIT $1 OFFSET $2`, pageSize, (page-1)*pageSize)
	if err != nil {
		return list, err
	}
	list.Items, err = pgx.AppendRows(make([]AdminRun, 0), rows, func(row pgx.CollectableRow) (AdminRun, error) {
		return scanAdminRun(row)
	})
	if err != nil {
		return list, err
	}
	return list, tx.Commit(ctx)
}

func (s *Store) ReadAdminRun(ctx context.Context, id string) (AdminRunDetail, error) {
	var detail AdminRunDetail
	var finishedAt pgtype.Timestamptz
	var errorCode, term pgtype.Text
	var scope []byte
	err := s.Pool.QueryRow(ctx, `
		SELECT id::text, trigger, state, phase, started_at, finished_at,
		       matrices_total, matrices_done, details_total, details_done, details_failed, error_code,
		       term, scope, cancel_requested
		FROM sync_runs WHERE id = $1::uuid`, id).
		Scan(&detail.ID, &detail.Trigger, &detail.State, &detail.Phase, &detail.StartedAt, &finishedAt,
			&detail.MatricesTotal, &detail.MatricesDone, &detail.DetailsTotal, &detail.DetailsDone,
			&detail.DetailsFailed, &errorCode, &term, &scope, &detail.CancelRequested)
	if errors.Is(err, pgx.ErrNoRows) {
		return detail, ErrAdminRunNotFound
	}
	if err != nil {
		return detail, err
	}
	if finishedAt.Valid {
		finished := finishedAt.Time
		detail.FinishedAt = &finished
	}
	if errorCode.Valid {
		code := errorCode.String
		detail.ErrorCode = &code
	}
	if term.Valid {
		value := term.String
		detail.Term = &value
	}
	var scopeValue struct {
		Buildings    []string `json:"buildings"`
		AllowPartial bool     `json:"allow_partial"`
	}
	if err := json.Unmarshal(scope, &scopeValue); err != nil {
		return detail, err
	}
	detail.Buildings = scopeValue.Buildings
	if detail.Buildings == nil {
		detail.Buildings = []string{}
	}
	detail.AllowPartial = scopeValue.AllowPartial
	return detail, nil
}

func (s *Store) ListAdminRunErrors(ctx context.Context, runID string, page, pageSize int) (AdminRunErrorList, error) {
	var list AdminRunErrorList
	tx, err := s.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return list, err
	}
	defer tx.Rollback(context.Background())
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM sync_runs WHERE id = $1::uuid)`, runID).Scan(&exists); err != nil {
		return list, err
	}
	if !exists {
		return list, ErrAdminRunNotFound
	}
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM sync_errors WHERE run_id = $1::uuid`, runID).Scan(&list.Total); err != nil {
		return list, err
	}
	rows, err := tx.Query(ctx, `
		SELECT id, phase, campus_id, building_id, week, observation_id, code, created_at
		FROM sync_errors WHERE run_id = $1::uuid
		ORDER BY id ASC LIMIT $2 OFFSET $3`, runID, pageSize, (page-1)*pageSize)
	if err != nil {
		return list, err
	}
	list.Items, err = pgx.AppendRows(make([]AdminRunError, 0), rows, func(row pgx.CollectableRow) (AdminRunError, error) {
		var item AdminRunError
		var campusID, buildingID pgtype.Text
		var week pgtype.Int4
		var observationID pgtype.Int8
		err := row.Scan(&item.ID, &item.Phase, &campusID, &buildingID, &week, &observationID, &item.Code, &item.CreatedAt)
		if err != nil {
			return item, err
		}
		if campusID.Valid {
			value := campusID.String
			item.CampusID = &value
		}
		if buildingID.Valid {
			value := buildingID.String
			item.BuildingID = &value
		}
		if week.Valid {
			value := int(week.Int32)
			item.Week = &value
		}
		if observationID.Valid {
			value := observationID.Int64
			item.ObservationID = &value
		}
		return item, nil
	})
	if err != nil {
		return list, err
	}
	return list, tx.Commit(ctx)
}
