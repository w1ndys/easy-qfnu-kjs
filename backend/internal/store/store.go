package store

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/w1ndys/easy-qfnu-kjs/backend/internal/upstream"
	"sort"
	"sync"
	"time"
)

//go:embed migrations/*.sql
var migrations embed.FS

const syncLock int64 = 749801205
const (
	cleanupBatchSize  = 2000
	cleanupBatchPause = 10 * time.Millisecond
)

var ErrBusy = errors.New("sync already running")
var ErrFinished = errors.New("run not active")
var ErrCancelled = errors.New("sync cancelled")

type Failure string

func (f Failure) Error() string { return string(f) }

type Store struct{ Pool *pgxpool.Pool }

func Open(ctx context.Context, dsn string) (*Store, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, errors.New("invalid DATABASE_URL")
	}
	if cfg.MaxConns < 4 {
		cfg.MaxConns = 4
	}
	cfg.ConnConfig.ConnectTimeout = 5 * time.Second
	p, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, errors.New("database pool unavailable")
	}
	s := &Store{p}
	if err = p.Ping(ctx); err != nil {
		p.Close()
		return nil, errors.New("database connection unavailable")
	}
	if err = s.Migrate(ctx); err != nil {
		p.Close()
		return nil, err
	}
	return s, nil
}
func (s *Store) Migrate(ctx context.Context) error {
	tx, e := s.Pool.Begin(ctx)
	if e != nil {
		return e
	}
	defer tx.Rollback(context.Background())
	if _, e = tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", syncLock+1); e != nil {
		return e
	}
	if _, e = tx.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations(version text PRIMARY KEY,checksum text NOT NULL,applied_at timestamptz NOT NULL DEFAULT now())`); e != nil {
		return e
	}
	entries, e := migrations.ReadDir("migrations")
	if e != nil {
		return e
	}
	for _, entry := range entries {
		b, e := migrations.ReadFile("migrations/" + entry.Name())
		if e != nil {
			return e
		}
		hash := sha256.Sum256(b)
		checksum := hex.EncodeToString(hash[:])
		var old string
		e = tx.QueryRow(ctx, "SELECT checksum FROM schema_migrations WHERE version=$1", entry.Name()).Scan(&old)
		if e == nil {
			if old != checksum {
				return fmt.Errorf("migration checksum mismatch: %s", entry.Name())
			}
			continue
		}
		if !errors.Is(e, pgx.ErrNoRows) {
			return e
		}
		if _, e = tx.Exec(ctx, string(b)); e != nil {
			return fmt.Errorf("migration %s failed", entry.Name())
		}
		if _, e = tx.Exec(ctx, "INSERT INTO schema_migrations(version,checksum) VALUES($1,$2)", entry.Name(), checksum); e != nil {
			return e
		}
	}
	return tx.Commit(ctx)
}

// Lease keeps the exact session that owns the PostgreSQL advisory lock through publication.
// A health query on this session also detects connection loss and cancellation from another process.
type Lease struct {
	store *Store
	conn  *pgxpool.Conn
	mu    sync.Mutex
}

func (s *Store) Acquire(ctx context.Context) (*Lease, error) {
	c, e := s.Pool.Acquire(ctx)
	if e != nil {
		return nil, e
	}
	var ok bool
	if e = c.QueryRow(ctx, "SELECT pg_try_advisory_lock($1)", syncLock).Scan(&ok); e != nil {
		c.Release()
		return nil, e
	}
	if !ok {
		c.Release()
		return nil, ErrBusy
	}
	return &Lease{conn: c, store: s}, nil
}
func (l *Lease) Close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var ok bool
	e := l.conn.QueryRow(ctx, "SELECT pg_advisory_unlock($1)", syncLock).Scan(&ok)
	if e != nil || !ok {
		l.conn.Conn().Close(ctx)
	}
	l.conn.Release()
}
func (l *Lease) Check(ctx context.Context, run string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	var cancelled bool
	if e := l.conn.QueryRow(ctx, "SELECT cancel_requested FROM sync_runs WHERE id=$1 AND state='running'", run).Scan(&cancelled); e != nil {
		return e
	}
	if cancelled {
		return ErrCancelled
	}
	return nil
}
func (l *Lease) Start(ctx context.Context, trigger string, scope any) (string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	tx, e := l.conn.Begin(ctx)
	if e != nil {
		return "", e
	}
	defer tx.Rollback(context.Background())
	if _, e = tx.Exec(ctx, "UPDATE sync_runs SET state='interrupted',finished_at=now(),updated_at=now(),error_code='process_interrupted' WHERE state='running'"); e != nil {
		return "", e
	}
	var id string
	e = tx.QueryRow(ctx, "INSERT INTO sync_runs(trigger,state,scope) VALUES($1,'running',$2) RETURNING id::text", trigger, scope).Scan(&id)
	if e != nil {
		return "", e
	}
	return id, tx.Commit(ctx)
}
func (s *Store) InitSnapshot(ctx context.Context, id string, t upstream.Term, c upstream.Calendar, total int) error {
	tx, e := s.Pool.Begin(ctx)
	if e != nil {
		return e
	}
	defer tx.Rollback(context.Background())
	if _, e = tx.Exec(ctx, `INSERT INTO snapshots(id,term,mode,first_monday,coverage_start,coverage_end) VALUES($1,$2,$3,$4,$5,$6)`, id, t.ID, t.Mode, c.FirstMonday, c.Start(), c.End()); e != nil {
		return e
	}
	if _, e = tx.Exec(ctx, "UPDATE sync_runs SET term=$2,calendar=$3,matrices_total=$4,phase='matrices',updated_at=now() WHERE id=$1", id, t.ID, c, total); e != nil {
		return e
	}
	return tx.Commit(ctx)
}
func (s *Store) Phase(ctx context.Context, id, phase string) error {
	_, e := s.Pool.Exec(ctx, "UPDATE sync_runs SET phase=$2,updated_at=now() WHERE id=$1 AND state='running'", id, phase)
	return e
}
func (s *Store) SaveMatrix(ctx context.Context, id string, c upstream.Calendar, campus, building upstream.Option, m upstream.Matrix) error {
	tx, e := s.Pool.Begin(ctx)
	if e != nil {
		return e
	}
	defer tx.Rollback(context.Background())
	for _, b := range m.Blocks {
		tag, e := tx.Exec(ctx, `INSERT INTO snapshot_blocks VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT(snapshot_id,weekday,code) DO UPDATE SET code=EXCLUDED.code WHERE snapshot_blocks.sections=EXCLUDED.sections AND snapshot_blocks.start_time=EXCLUDED.start_time AND snapshot_blocks.end_time=EXCLUDED.end_time`, id, b.Weekday, b.Code, b.Sections, b.Start, b.End)
		if e != nil {
			return e
		}
		if tag.RowsAffected() != 1 {
			return Failure("inconsistent_block_definition")
		}
	}
	// Store just the matrix context once, not the original HTML or a duplicate room grid.
	saved := upstream.Matrix{Request: m.Request, Bounds: m.Bounds}
	var matrixID int64
	if e = tx.QueryRow(ctx, `INSERT INTO matrix_jobs(snapshot_id,campus_id,building_id,week,context) VALUES($1,$2,$3,$4,$5) RETURNING id`, id, campus.ID, building.ID, m.Request.Week, saved).Scan(&matrixID); e != nil {
		return e
	}
	rows := make([][]any, 0, len(m.Rooms)*len(m.Blocks))
	var details int64
	for _, room := range m.Rooms {
		if _, e = tx.Exec(ctx, `INSERT INTO snapshot_rooms VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT(snapshot_id,campus_id,building_id,upstream_id) DO NOTHING`, id, campus.ID, building.ID, room.ID, campus.Name, building.Name, room.Name); e != nil {
			return e
		}
		for i, cell := range room.Cells {
			b := m.Blocks[i]
			date := c.FirstMonday.AddDate(0, 0, (m.Request.Week-1)*7+b.Weekday-1)
			ds := "pending"
			if cell.State == "free" {
				ds = "not_applicable"
			} else {
				details++
			}
			rows = append(rows, []any{id, campus.ID, building.ID, room.ID, matrixID, date, b.Weekday, b.Code, cell.Raw, cell.State, ds})
		}
	}
	_, e = tx.CopyFrom(ctx, pgx.Identifier{"observations"}, []string{"snapshot_id", "campus_id", "building_id", "room_id", "matrix_id", "date", "weekday", "block_code", "raw", "state", "detail_state"}, pgx.CopyFromRows(rows))
	if e != nil {
		return e
	}
	if _, e = tx.Exec(ctx, `UPDATE sync_runs SET matrices_done=matrices_done+1,details_total=details_total+$2,updated_at=now() WHERE id=$1`, id, details); e != nil {
		return e
	}
	return tx.Commit(ctx)
}

type DetailTask struct {
	ID     int64
	Room   string
	Matrix upstream.Matrix
	Block  upstream.Block
}

func (s *Store) Pending(ctx context.Context, id string, after int64) ([]DetailTask, error) {
	rows, e := s.Pool.Query(ctx, `SELECT o.id,o.room_id,j.context,b.weekday,b.code,b.sections,b.start_time,b.end_time FROM observations o JOIN matrix_jobs j ON j.id=o.matrix_id JOIN snapshot_blocks b ON b.snapshot_id=o.snapshot_id AND b.weekday=o.weekday AND b.code=o.block_code WHERE o.snapshot_id=$1 AND o.detail_state='pending' AND o.id>$2 ORDER BY o.id LIMIT 100`, id, after)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var tasks []DetailTask
	for rows.Next() {
		var t DetailTask
		var data []byte
		if e = rows.Scan(&t.ID, &t.Room, &data, &t.Block.Weekday, &t.Block.Code, &t.Block.Sections, &t.Block.Start, &t.Block.End); e != nil {
			return nil, e
		}
		if e = json.Unmarshal(data, &t.Matrix); e != nil {
			return nil, e
		}
		tasks = append(tasks, t)
	}
	return tasks, rows.Err()
}
func (s *Store) SaveDetails(ctx context.Context, id string, t DetailTask, records []upstream.Detail, code string) error {
	tx, e := s.Pool.Begin(ctx)
	if e != nil {
		return e
	}
	defer tx.Rollback(context.Background())
	state := "ready"
	if len(records) == 0 {
		state = "empty"
	}
	if code != "" {
		state = "unavailable"
	}
	tag, e := tx.Exec(ctx, "UPDATE observations SET detail_state=$2 WHERE id=$1 AND snapshot_id=$3 AND detail_state='pending'", t.ID, state, id)
	if e != nil {
		return e
	}
	if tag.RowsAffected() != 1 {
		return Failure("detail_task_not_pending")
	}
	for i, record := range records {
		if _, e = tx.Exec(ctx, "INSERT INTO cell_details VALUES($1,$2,$3)", t.ID, i, record); e != nil {
			return e
		}
	}
	var failed int
	if code != "" {
		failed = 1
		if _, e = tx.Exec(ctx, `INSERT INTO sync_errors(run_id,phase,campus_id,building_id,week,observation_id,code) VALUES($1,'details',$2,$3,$4,$5,$6)`, id, t.Matrix.Request.Campus, t.Matrix.Request.Building, t.Matrix.Request.Week, t.ID, code); e != nil {
			return e
		}
	}
	if _, e = tx.Exec(ctx, "UPDATE sync_runs SET details_done=details_done+1,details_failed=details_failed+$2,updated_at=now() WHERE id=$1", id, failed); e != nil {
		return e
	}
	return tx.Commit(ctx)
}
func (l *Lease) Publish(ctx context.Context, id string, today time.Time, allowPartial bool, stats upstream.Stats) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	tx, e := l.conn.Begin(ctx)
	if e != nil {
		return e
	}
	defer tx.Rollback(context.Background())
	var cancelled bool
	var done, total int
	var dd, dt, failed int64
	var state string
	e = tx.QueryRow(ctx, `SELECT cancel_requested,matrices_done,matrices_total,details_done,details_total,details_failed,state FROM sync_runs WHERE id=$1 FOR UPDATE`, id).Scan(&cancelled, &done, &total, &dd, &dt, &failed, &state)
	if e != nil {
		return e
	}
	if cancelled {
		return ErrCancelled
	}
	if state != "running" || total == 0 || done != total || dd != dt || failed > 0 && !allowPartial {
		return Failure("candidate_incomplete")
	}
	var valid bool
	e = tx.QueryRow(ctx, `SELECT $2::date BETWEEN coverage_start AND coverage_end FROM snapshots WHERE id=$1 AND state='candidate'`, id, today).Scan(&valid)
	if e != nil {
		return e
	}
	if !valid {
		return Failure("candidate_expired")
	}
	var pending int64
	if e = tx.QueryRow(ctx, "SELECT count(*) FROM observations WHERE snapshot_id=$1 AND detail_state='pending'", id).Scan(&pending); e != nil {
		return e
	}
	if pending != 0 {
		return Failure("candidate_pending")
	}
	if _, e = tx.Exec(ctx, `UPDATE snapshots SET state='superseded',replaced_at=now() WHERE id IN (SELECT snapshot_id FROM active_snapshot)`); e != nil {
		return e
	}
	if _, e = tx.Exec(ctx, "UPDATE snapshots SET state='published',published_at=now(),details_complete=$2 WHERE id=$1", id, failed == 0); e != nil {
		return e
	}
	if _, e = tx.Exec(ctx, `INSERT INTO active_snapshot VALUES(true,$1) ON CONFLICT(singleton) DO UPDATE SET snapshot_id=EXCLUDED.snapshot_id`, id); e != nil {
		return e
	}
	result := "succeeded"
	if failed > 0 {
		result = "partial"
	}
	if _, e = tx.Exec(ctx, "UPDATE sync_runs SET state=$2,phase='published',finished_at=now(),updated_at=now(),stats=$3 WHERE id=$1", id, result, stats); e != nil {
		return e
	}
	if e = ctx.Err(); e != nil {
		return e
	}
	e = tx.Commit(ctx)
	if e == nil {
		return nil
	}
	checkCtx, stop := context.WithTimeout(context.Background(), 3*time.Second)
	defer stop()
	var committed bool
	checkErr := l.store.Pool.QueryRow(checkCtx, `SELECT EXISTS(SELECT 1 FROM sync_runs r JOIN snapshots s ON s.id=r.id WHERE r.id=$1 AND r.state IN ('succeeded','partial') AND s.published_at IS NOT NULL)`, id).Scan(&committed)
	if checkErr == nil && committed {
		return nil
	}
	return e
}
func (s *Store) Finish(ctx context.Context, id, state, code string, stats upstream.Stats) error {
	_, e := s.Pool.Exec(ctx, `UPDATE sync_runs SET state=CASE WHEN cancel_requested THEN 'cancelled' ELSE $2 END,error_code=$3,finished_at=now(),updated_at=now(),stats=$4 WHERE id=$1 AND state='running'`, id, state, code, stats)
	return e
}
func (s *Store) Cancel(ctx context.Context, id string) error {
	tx, e := s.Pool.Begin(ctx)
	if e != nil {
		return e
	}
	defer tx.Rollback(context.Background())
	var state string
	e = tx.QueryRow(ctx, "SELECT state FROM sync_runs WHERE id=$1 FOR UPDATE", id).Scan(&state)
	if e != nil {
		return e
	}
	if state != "running" {
		return ErrFinished
	}
	if _, e = tx.Exec(ctx, "UPDATE sync_runs SET cancel_requested=true,updated_at=now() WHERE id=$1", id); e != nil {
		return e
	}
	return tx.Commit(ctx)
}
func (s *Store) Status(ctx context.Context) (json.RawMessage, error) {
	var b []byte
	e := s.Pool.QueryRow(ctx, `SELECT jsonb_build_object('active_snapshot',(SELECT snapshot_id FROM active_snapshot),'runs',COALESCE((SELECT jsonb_agg(r) FROM (SELECT * FROM sync_runs ORDER BY started_at DESC LIMIT 20) r),'[]'::jsonb))`).Scan(&b)
	return b, e
}
func (s *Store) Cleanup(ctx context.Context, retention time.Duration) error {
	retentionSeconds := fmt.Sprintf("%f seconds", retention.Seconds())
	if _, err := s.Pool.Exec(ctx, `
		UPDATE snapshots s
		SET state='deleting'
		WHERE s.id NOT IN (SELECT snapshot_id FROM active_snapshot)
		  AND (
		      (s.state='superseded' AND s.replaced_at<now()-$1::interval)
		      OR (s.state='candidate' AND s.created_at<now()-$1::interval)
		  )
		  AND NOT EXISTS (
		      SELECT 1 FROM sync_runs r WHERE r.id=s.id AND r.state='running'
		  )`, retentionSeconds); err != nil {
		return err
	}

	rows, err := s.Pool.Query(ctx, `
		SELECT id::text FROM snapshots
		WHERE state='deleting'
		ORDER BY created_at`)
	if err != nil {
		return err
	}
	var snapshotIDs []string
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		snapshotIDs = append(snapshotIDs, id)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	for _, id := range snapshotIDs {
		for {
			tag, err := s.Pool.Exec(ctx, `
				WITH victims AS (
				    SELECT id FROM observations
				    WHERE snapshot_id=$1::uuid
				    ORDER BY id
				    LIMIT $2
				)
				DELETE FROM observations
				WHERE id IN (SELECT id FROM victims)`, id, cleanupBatchSize)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				break
			}
			if tag.RowsAffected() == cleanupBatchSize {
				timer := time.NewTimer(cleanupBatchPause)
				select {
				case <-ctx.Done():
					timer.Stop()
					return ctx.Err()
				case <-timer.C:
				}
			}
			if err = ctx.Err(); err != nil {
				return err
			}
		}
		if _, err = s.Pool.Exec(ctx, `
			DELETE FROM snapshots
			WHERE id=$1::uuid AND state='deleting'`, id); err != nil {
			return err
		}
	}
	return nil
}
func SortedOptions(options []upstream.Option) []upstream.Option {
	out := append([]upstream.Option(nil), options...)
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (s *Store) Reconcile(ctx context.Context) error {
	lease, e := s.Acquire(ctx)
	if errors.Is(e, ErrBusy) {
		return nil
	}
	if e != nil {
		return e
	}
	defer lease.Close()
	_, e = lease.conn.Exec(ctx, "UPDATE sync_runs SET state='interrupted',finished_at=now(),updated_at=now(),error_code='process_interrupted' WHERE state='running'")
	return e
}
func (s *Store) UpdateStats(ctx context.Context, id string, stats upstream.Stats) error {
	_, e := s.Pool.Exec(ctx, "UPDATE sync_runs SET stats=$2,updated_at=now() WHERE id=$1 AND state='running'", id, stats)
	return e
}
