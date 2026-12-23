package syncer

import (
	"context"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"github.com/w1ndys/easy-qfnu-kjs/backend/internal/store"
	"github.com/w1ndys/easy-qfnu-kjs/backend/internal/testdb"
	"github.com/w1ndys/easy-qfnu-kjs/backend/internal/upstream"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"
)

var fixedNow = time.Date(2026, 12, 8, 12, 0, 0, 0, upstream.Shanghai)

type fakeSource struct {
	mu            sync.Mutex
	weeks         []int
	details       []int
	failWeek      int
	failDetails   bool
	expireDetails bool
	block         chan struct{}
	entered       chan struct{}
}

func (f *fakeSource) Login(context.Context) error { return nil }
func (f *fakeSource) Calendar(context.Context) (upstream.Calendar, error) {
	return upstream.NewCalendar(fixedNow, 12, 18)
}
func (f *fakeSource) Term(context.Context) (upstream.Term, error) {
	return upstream.Term{ID: "2026-2027-1", Mode: "mode", Campuses: []upstream.Option{{ID: "1", Name: "曲阜"}}}, nil
}
func (f *fakeSource) Buildings(context.Context, string) ([]upstream.Option, error) {
	return []upstream.Option{{ID: "B1", Name: "教学楼"}}, nil
}
func (f *fakeSource) InitSections(context.Context, upstream.Term) (int, error) { return 2, nil }
func (f *fakeSource) Matrix(ctx context.Context, r upstream.MatrixRequest) (upstream.Matrix, error) {
	f.mu.Lock()
	f.weeks = append(f.weeks, r.Week)
	first := len(f.weeks) == 1
	f.mu.Unlock()
	if f.block != nil && first {
		close(f.entered)
		select {
		case <-f.block:
		case <-ctx.Done():
			return upstream.Matrix{}, ctx.Err()
		}
	}
	if r.Week == f.failWeek {
		return upstream.Matrix{}, &upstream.Error{Kind: upstream.InvalidStructure, Operation: "matrix"}
	}
	m := upstream.Matrix{Request: r, Bounds: map[string]string{"startZc": fmt.Sprint(r.Week), "endZc": fmt.Sprint(r.Week), "startJc": "", "endJc": "", "startXq": "1", "endXq": "7"}}
	room := upstream.Room{ID: "R1", Name: "教学楼101(90/0)"}
	for day := 1; day <= 7; day++ {
		m.Blocks = append(m.Blocks, upstream.Block{Weekday: day, Code: "0102", Sections: []int{1, 2}, Start: "08:00", End: "09:30"})
		raw := ""
		if day == 1 {
			raw = "◆"
		}
		room.Cells = append(room.Cells, upstream.Cell{Raw: raw, State: upstream.Classify(raw)})
	}
	m.Rooms = []upstream.Room{room}
	return m, nil
}
func (f *fakeSource) Details(ctx context.Context, m upstream.Matrix, room string, b upstream.Block) ([]upstream.Detail, error) {
	f.mu.Lock()
	f.details = append(f.details, m.Request.Week)
	f.mu.Unlock()
	if m.Bounds["startZc"] != fmt.Sprint(m.Request.Week) || m.Bounds["endZc"] != fmt.Sprint(m.Request.Week) || b.Weekday != 1 {
		panic("detail context broken")
	}
	if f.expireDetails {
		return nil, &upstream.Error{Kind: upstream.SessionExpired, Operation: "recovery_exhausted"}
	}
	if f.failDetails {
		return nil, &upstream.Error{Kind: upstream.InvalidStructure, Operation: "details"}
	}
	if m.Request.Week == 17 {
		return []upstream.Detail{}, nil
	}
	return []upstream.Detail{{"教室状态": "正常上课", "课程": "Synthetic Course", "周次": "1-5,7-16", "时间标志": "单双周"}}, nil
}
func service(s *store.Store, f *fakeSource) *Service {
	return &Service{Store: s, Config: Config{Retention: 24 * time.Hour}, NewSource: func() (upstream.Source, error) { return f, nil }, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Now: func() time.Time { return fixedNow }}
}
func active(t *testing.T, s *store.Store) string {
	t.Helper()
	var id string
	e := s.Pool.QueryRow(context.Background(), "SELECT snapshot_id::text FROM active_snapshot").Scan(&id)
	if errors.Is(e, pgx.ErrNoRows) {
		return ""
	}
	if e != nil {
		t.Fatal(e)
	}
	return id
}
func state(t *testing.T, s *store.Store, id string) string {
	t.Helper()
	var v string
	if e := s.Pool.QueryRow(context.Background(), "SELECT state FROM sync_runs WHERE id=$1", id).Scan(&v); e != nil {
		t.Fatal(e)
	}
	return v
}
func scalar(t *testing.T, s *store.Store, sql string, args ...any) int {
	t.Helper()
	var n int
	if e := s.Pool.QueryRow(context.Background(), sql, args...).Scan(&n); e != nil {
		t.Fatal(e)
	}
	return n
}
func TestFullSyncPublicationAndFailureIsolation(t *testing.T) {
	s := testdb.Open(t)
	ctx := context.Background()
	f := &fakeSource{}
	id, e := service(s, f).Run(ctx, "test")
	if e != nil {
		t.Fatal(e)
	}
	if active(t, s) != id || state(t, s, id) != "succeeded" {
		t.Fatal("not published")
	}
	if fmt.Sprint(f.weeks) != "[12 13 14 15 16 17 18]" || fmt.Sprint(f.details) != "[12 13 14 15 16 17 18]" {
		t.Fatal(f.weeks, f.details)
	}
	if n := scalar(t, s, "SELECT count(*) FROM observations WHERE snapshot_id=$1", id); n != 49 {
		t.Fatal(n)
	}
	if n := scalar(t, s, "SELECT count(*) FROM cell_details d JOIN observations o ON o.id=d.observation_id WHERE o.snapshot_id=$1", id); n != 6 {
		t.Fatal(n)
	}
	if n := scalar(t, s, "SELECT count(*) FROM observations WHERE snapshot_id=$1 AND detail_state='empty' AND state='teaching'", id); n != 1 {
		t.Fatal("valid empty changed occupied state")
	}
	badID, e := service(s, &fakeSource{failWeek: 13}).Run(ctx, "test")
	if e == nil || state(t, s, badID) != "failed" || active(t, s) != id {
		t.Fatal("bad matrix replaced snapshot", e)
	}
	// A candidate cannot accidentally attach an earlier snapshot's matrix context.
	if _, err := s.Pool.Exec(ctx, `UPDATE observations SET matrix_id=(SELECT min(id) FROM matrix_jobs WHERE snapshot_id=$2) WHERE snapshot_id=$1`, badID, id); err == nil {
		t.Fatal("cross-snapshot matrix reference accepted")
	}
	detailID, e := service(s, &fakeSource{failDetails: true}).Run(ctx, "test")
	if e == nil || state(t, s, detailID) != "failed" || active(t, s) != id {
		t.Fatal("strict detail failure replaced snapshot")
	}
	partial := service(s, &fakeSource{failDetails: true})
	partial.Config.AllowPartial = true
	partialID, e := partial.Run(ctx, "test")
	if e != nil || state(t, s, partialID) != "partial" || active(t, s) != partialID {
		t.Fatal("partial publication", e)
	}
	if scalar(t, s, "SELECT count(*) FROM sync_errors WHERE run_id=$1", partialID) != 7 {
		t.Fatal("missing errors")
	}
	if scalar(t, s, "SELECT count(*) FROM observations WHERE snapshot_id=$1 AND detail_state='unavailable'", partialID) != 7 {
		t.Fatal("missing failure states")
	}
	exp := service(s, &fakeSource{expireDetails: true})
	exp.Config.AllowPartial = true
	expiredID, e := exp.Run(ctx, "test")
	if e == nil || state(t, s, expiredID) != "failed" || active(t, s) != partialID {
		t.Fatal("session exhaustion published")
	}
	// Only replaced/failed candidates are removed; the active result survives even with tiny retention.
	if e = s.Cleanup(ctx, time.Nanosecond); e != nil {
		t.Fatal(e)
	}
	if active(t, s) != partialID || scalar(t, s, "SELECT count(*) FROM observations WHERE snapshot_id=$1", partialID) != 49 {
		t.Fatal("cleanup damaged active snapshot")
	}
	if scalar(t, s, "SELECT count(*) FROM snapshots WHERE id<>$1", partialID) != 0 ||
		scalar(t, s, "SELECT count(*) FROM observations WHERE snapshot_id<>$1", partialID) != 0 {
		t.Fatal("cleanup retained expired snapshots")
	}
}
func TestCancelMutualExclusionAndRestart(t *testing.T) {
	s := testdb.Open(t)
	ctx := context.Background()
	old, e := service(s, &fakeSource{}).Run(ctx, "test")
	if e != nil {
		t.Fatal(e)
	}
	f := &fakeSource{block: make(chan struct{}), entered: make(chan struct{})}
	sv := service(s, f)
	type result struct {
		id  string
		err error
	}
	out := make(chan result, 1)
	go func() { id, e := sv.Run(ctx, "test"); out <- result{id, e} }()
	select {
	case <-f.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("sync did not start")
	}
	if active(t, s) != old {
		t.Fatal("candidate became visible")
	}
	if _, e = service(s, &fakeSource{}).Run(ctx, "test"); !errors.Is(e, store.ErrBusy) {
		t.Fatal("overlapping run", e)
	}
	var running string
	if e = s.Pool.QueryRow(ctx, "SELECT id::text FROM sync_runs WHERE state='running'").Scan(&running); e != nil {
		t.Fatal(e)
	}
	if e = s.Cancel(ctx, running); e != nil {
		t.Fatal(e)
	}
	select {
	case r := <-out:
		if r.err == nil || state(t, s, r.id) != "cancelled" || active(t, s) != old {
			t.Fatal("cancellation", r)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("cancel failed to stop request")
	}
	if e = s.Cancel(ctx, old); !errors.Is(e, store.ErrFinished) {
		t.Fatal("cancelled terminal run")
	}
	// Simulate process loss with a persisted running row and released lock.
	lease, e := s.Acquire(ctx)
	if e != nil {
		t.Fatal(e)
	}
	abandoned, e := lease.Start(ctx, "crash", map[string]string{})
	if e != nil {
		t.Fatal(e)
	}
	lease.Close()
	newID, e := service(s, &fakeSource{}).Run(ctx, "test")
	if e != nil {
		t.Fatal(e)
	}
	if state(t, s, abandoned) != "interrupted" || active(t, s) != newID {
		t.Fatal("restart reconciliation")
	}
}

func TestCleanupResumesDeletingSnapshot(t *testing.T) {
	s := testdb.Open(t)
	ctx := context.Background()
	first, e := service(s, &fakeSource{}).Run(ctx, "test")
	if e != nil {
		t.Fatal(e)
	}
	second, e := service(s, &fakeSource{}).Run(ctx, "test")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.Pool.Exec(ctx, `UPDATE snapshots SET state='deleting' WHERE id=$1`, first); e != nil {
		t.Fatal(e)
	}
	if e = s.Cleanup(ctx, time.Hour); e != nil {
		t.Fatal(e)
	}
	if scalar(t, s, "SELECT count(*) FROM snapshots WHERE id=$1", first) != 0 ||
		scalar(t, s, "SELECT count(*) FROM observations WHERE snapshot_id=$1", first) != 0 {
		t.Fatal("deleting snapshot was not resumed")
	}
	if active(t, s) != second || scalar(t, s, "SELECT count(*) FROM observations WHERE snapshot_id=$1", second) != 49 {
		t.Fatal("cleanup damaged active snapshot")
	}
}

func TestLostLockCannotPublish(t *testing.T) {
	s := testdb.Open(t)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	old, e := service(s, &fakeSource{}).Run(ctx, "test")
	if e != nil {
		t.Fatal(e)
	}
	f := &fakeSource{block: make(chan struct{}), entered: make(chan struct{})}
	out := make(chan error, 1)
	go func() { _, e := service(s, f).Run(ctx, "test"); out <- e }()
	<-f.entered
	// Terminate only this test schema's advisory-lock owner, never an unrelated database session.
	var killed bool
	e = s.Pool.QueryRow(ctx, `SELECT pg_terminate_backend(a.pid) FROM pg_stat_activity a JOIN pg_locks l ON l.pid=a.pid WHERE l.locktype='advisory' AND l.objid=$1 AND a.pid<>pg_backend_pid() AND a.application_name=current_setting('application_name') LIMIT 1`, int64(749801205)).Scan(&killed)
	if e != nil || !killed {
		t.Fatal("could not terminate test lock session", e)
	}
	select {
	case e := <-out:
		if e == nil || active(t, s) != old {
			t.Fatal("lost lock still published")
		}
	case <-time.After(6 * time.Second):
		t.Fatal("lost lock did not cancel")
	}
}
func TestSchemaConstraintsAndAtomicCommit(t *testing.T) {
	s := testdb.Open(t)
	ctx := context.Background()
	first, e := service(s, &fakeSource{}).Run(ctx, "test")
	if e != nil {
		t.Fatal(e)
	}
	// Raise on the final pointer update: earlier updates in the same transaction must roll back.
	_, e = s.Pool.Exec(ctx, `CREATE FUNCTION reject_publish() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'synthetic commit failure'; END $$; CREATE TRIGGER reject_pointer BEFORE UPDATE ON active_snapshot FOR EACH ROW EXECUTE FUNCTION reject_publish()`)
	if e != nil {
		t.Fatal(e)
	}
	id, e := service(s, &fakeSource{}).Run(ctx, "test")
	if e == nil || active(t, s) != first || state(t, s, id) != "failed" {
		t.Fatal("failed transaction was visible")
	}
	if scalar(t, s, "SELECT count(*) FROM snapshots WHERE id=$1 AND state='published'", first) != 1 {
		t.Fatal("old snapshot superseded by failed transaction")
	}
	// Re-running migrations validates checksums and leaves data intact.
	if e = s.Migrate(ctx); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Pool.Exec(ctx, "UPDATE schema_migrations SET checksum='changed'"); e != nil {
		t.Fatal(e)
	}
	if e = s.Migrate(ctx); e == nil || !strings.Contains(e.Error(), "checksum mismatch") {
		t.Fatal("changed migration accepted")
	}
}

func TestInvalidScopeAndExpiredCandidate(t *testing.T) {
	s := testdb.Open(t)
	ctx := context.Background()
	old, e := service(s, &fakeSource{}).Run(ctx, "test")
	if e != nil {
		t.Fatal(e)
	}
	missing := service(s, &fakeSource{})
	missing.Config.Buildings = []string{"不存在的楼"}
	id, e := missing.Run(ctx, "test")
	if e == nil || state(t, s, id) != "failed" || active(t, s) != old {
		t.Fatal("invalid scope state corrupted", id, e)
	}
	expired := service(s, &fakeSource{})
	samples := 0
	expired.Now = func() time.Time {
		samples++
		if samples >= 3 {
			return time.Date(2027, 1, 25, 0, 0, 0, 0, upstream.Shanghai)
		}
		return fixedNow
	}
	id, e = expired.Run(ctx, "test")
	if e == nil || state(t, s, id) != "failed" || active(t, s) != old {
		t.Fatal("expired candidate published")
	}
}

func TestStartManualBackgroundAndBusyConflict(t *testing.T) {
	s := testdb.Open(t)
	block := make(chan struct{})
	source := &fakeSource{block: block, entered: make(chan struct{})}
	svc := service(s, source)
	id, err := svc.StartManual(context.Background(), "manual")
	if err != nil || id == "" {
		t.Fatalf("StartManual = %q, %v", id, err)
	}
	<-source.entered
	if _, err := svc.StartManual(context.Background(), "manual"); !errors.Is(err, store.ErrBusy) {
		t.Fatalf("second StartManual error = %v, want busy", err)
	}
	close(block)
	deadline := time.Now().Add(5 * time.Second)
	for state(t, s, id) == "running" && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := state(t, s, id); got != "succeeded" {
		t.Fatalf("manual run state = %q", got)
	}
}
