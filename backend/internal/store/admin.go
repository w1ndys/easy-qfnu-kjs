package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

var ErrAdminSessionNotFound = errors.New("admin session not found")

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

	var run AdminRun
	var finishedAt pgtype.Timestamptz
	var errorCode pgtype.Text
	err = tx.QueryRow(ctx, `
		SELECT id::text, trigger, state, phase, started_at, finished_at,
		       matrices_total, matrices_done, details_total, details_done, details_failed, error_code
		FROM sync_runs
		ORDER BY started_at DESC, id DESC
		LIMIT 1`).
		Scan(&run.ID, &run.Trigger, &run.State, &run.Phase, &run.StartedAt, &finishedAt,
			&run.MatricesTotal, &run.MatricesDone, &run.DetailsTotal, &run.DetailsDone, &run.DetailsFailed, &errorCode)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return overview, err
	}
	if err == nil {
		if finishedAt.Valid {
			finished := finishedAt.Time
			run.FinishedAt = &finished
		}
		if errorCode.Valid {
			code := errorCode.String
			run.ErrorCode = &code
		}
		overview.LatestRun = &run
	}
	return overview, tx.Commit(ctx)
}
