package syncer

import (
	"context"
	"errors"
	"fmt"
	"github.com/w1ndys/easy-qfnu-kjs/backend/internal/store"
	"github.com/w1ndys/easy-qfnu-kjs/backend/internal/upstream"
	"log/slog"
	"time"
)

type Config struct {
	Buildings    []string      `json:"buildings,omitempty"`
	AllowPartial bool          `json:"allow_partial"`
	Retention    time.Duration `json:"retention"`
}
type Service struct {
	Store     *store.Store
	NewSource func() (upstream.Source, error)
	Config    Config
	Log       *slog.Logger
	Now       func() time.Time
}

const snapshotCleanupTimeout = 30 * time.Second

type failure string

func (f failure) Error() string { return string(f) }

func code(err error) string {
	var f failure
	if errors.As(err, &f) {
		return string(f)
	}
	var sf store.Failure
	if errors.As(err, &sf) {
		return string(sf)
	}
	var e *upstream.Error
	if errors.As(err, &e) {
		return string(e.Kind) + ":" + e.Operation
	}
	switch {
	case errors.Is(err, context.Canceled):
		return "context_cancelled"
	case errors.Is(err, context.DeadlineExceeded):
		return "deadline_exceeded"
	case errors.Is(err, store.ErrCancelled):
		return "cancel_requested"
	}
	return "sync_failed"
}
func (s *Service) Run(parent context.Context, trigger string) (string, error) {
	lease, err := s.Store.Acquire(parent)
	if err != nil {
		return "", err
	}
	defer lease.Close()
	id, err := lease.Start(parent, trigger, s.Config)
	if err != nil {
		return "", err
	}
	return id, s.execute(parent, lease, id)
}

func (s *Service) StartManual(parent context.Context, trigger string) (string, error) {
	lease, err := s.Store.Acquire(parent)
	if err != nil {
		return "", err
	}
	id, err := lease.Start(parent, trigger, s.Config)
	if err != nil {
		lease.Close()
		return "", err
	}
	go func() {
		defer lease.Close()
		_ = s.execute(parent, lease, id)
	}()
	return id, nil
}

func (s *Service) execute(parent context.Context, lease *store.Lease, id string) (result error) {
	log := s.Log
	if log == nil {
		log = slog.Default()
	}
	log.Info("sync started", "run_id", id)
	ctx, cancel := context.WithCancelCause(parent)
	defer cancel(nil)
	stopped := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-stopped:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				checkCtx, stop := context.WithTimeout(ctx, 3*time.Second)
				e := lease.Check(checkCtx, id)
				stop()
				if e != nil {
					cancel(e)
					return
				}
			}
		}
	}()
	var stats func() upstream.Stats
	defer func() {
		close(stopped)
		<-done
		st := upstream.Stats{}
		if stats != nil {
			st = stats()
		}
		if result != nil {
			state := "failed"
			if errors.Is(context.Cause(ctx), store.ErrCancelled) {
				state = "cancelled"
			} else if parent.Err() != nil {
				state = "interrupted"
			}
			finCtx, stop := context.WithTimeout(context.Background(), 5*time.Second)
			e := s.Store.Finish(finCtx, id, state, code(result), st)
			stop()
			if e != nil {
				log.Error("could not persist sync terminal state", "run_id", id)
			}
			log.Error("sync ended", "run_id", id, "state", state, "code", code(result))
		} else {
			log.Info("sync published", "run_id", id, "requests", st.Requests, "wait_ms", st.WaitMillis)
		}
	}()
	src, err := s.NewSource()
	if err != nil {
		return err
	}
	if c, ok := src.(interface{ Stats() upstream.Stats }); ok {
		stats = c.Stats
	}
	persistStats := func() error {
		if stats == nil {
			return nil
		}
		return s.Store.UpdateStats(ctx, id, stats())
	}
	if err = src.Login(ctx); err != nil {
		return err
	}
	if err = s.Store.Phase(ctx, id, "context"); err != nil {
		return err
	}
	var cal upstream.Calendar
	var term upstream.Term
	// Capture term and homepage within the same local date; do not combine samples across midnight.
	now := s.Now
	if now == nil {
		now = time.Now
	}
	sampled := false
	for i := 0; i < 3; i++ {
		before := upstream.Date(now())
		term, err = src.Term(ctx)
		if err != nil {
			return err
		}
		cal, err = src.Calendar(ctx)
		if err != nil {
			return err
		}
		if before.Equal(upstream.Date(now())) && before.Equal(cal.SampleDate) {
			sampled = true
			break
		}
	}
	if !sampled {
		return failure("context_sample_crossed_midnight")
	}
	maxSection, err := src.InitSections(ctx, term)
	if err != nil {
		return err
	}
	if err = s.Store.Phase(ctx, id, "catalog"); err != nil {
		return err
	}
	targets, err := s.loadTargets(ctx, src, term)
	if err != nil {
		return err
	}
	total := len(targets) * (cal.TotalWeeks - cal.Week + 1)
	if err = s.Store.InitSnapshot(ctx, id, term, cal, total); err != nil {
		return err
	}
	for _, t := range targets {
		for week := cal.Week; week <= cal.TotalWeeks; week++ {
			m, e := src.Matrix(ctx, upstream.MatrixRequest{Term: term.ID, Mode: term.Mode, Campus: t.campus.ID, Building: t.building.ID, Week: week})
			if e != nil {
				return e
			}
			if e = validateFullMatrix(m, maxSection); e != nil {
				return e
			}
			if err = s.Store.SaveMatrix(ctx, id, cal, t.campus, t.building, m); err != nil {
				return err
			}
			if err = persistStats(); err != nil {
				return err
			}
		}
	}
	if err = s.Store.Phase(ctx, id, "details"); err != nil {
		return err
	}
	var cursor int64
	for {
		tasks, e := s.Store.Pending(ctx, id, cursor)
		if e != nil {
			return e
		}
		if len(tasks) == 0 {
			break
		}
		for _, t := range tasks {
			records, e := src.Details(ctx, t.Matrix, t.Room, t.Block)
			errorCode := ""
			if e != nil {
				// Session/login/permission/OCR failures abort the round instead of marking the entire tail missing.
				if ctx.Err() != nil || upstream.IsKind(e, upstream.SessionExpired) || upstream.IsKind(e, upstream.LoginRejected) || upstream.IsKind(e, upstream.PermissionDenied) || upstream.IsKind(e, upstream.OCRUnavailable) {
					return e
				}
				errorCode = code(e)
				records = nil
			}
			if err = s.Store.SaveDetails(ctx, id, t, records, errorCode); err != nil {
				return err
			}
			cursor = t.ID
		}
		if err = persistStats(); err != nil {
			return err
		}
	}
	if err = s.Store.Phase(ctx, id, "validating"); err != nil {
		return err
	}
	if err = lease.Check(ctx, id); err != nil {
		return err
	}
	st := upstream.Stats{}
	if stats != nil {
		st = stats()
	}
	if err = lease.Publish(ctx, id, upstream.Date(now()), s.Config.AllowPartial, st); err != nil {
		return err
	}
	// Publication is already committed: a cleanup problem must not misreport a successful run as failed.
	cleanCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), snapshotCleanupTimeout)
	defer stop()
	if s.Config.Retention > 0 {
		if e := s.Store.Cleanup(cleanCtx, s.Config.Retention); e != nil {
			log.Warn("snapshot cleanup deferred", "run_id", id)
		}
	}
	return nil
}

type buildingTarget struct{ campus, building upstream.Option }

func (s *Service) loadTargets(ctx context.Context, src upstream.Source, term upstream.Term) ([]buildingTarget, error) {
	var catalog []buildingTarget
	for _, campus := range store.SortedOptions(term.Campuses) {
		buildings, err := src.Buildings(ctx, campus.ID)
		if err != nil {
			return nil, err
		}
		for _, building := range store.SortedOptions(buildings) {
			catalog = append(catalog, buildingTarget{campus, building})
		}
	}
	if len(catalog) == 0 {
		return nil, failure("building_catalog_empty")
	}
	if len(s.Config.Buildings) == 0 {
		return catalog, nil
	}
	var targets []buildingTarget
	selected := make(map[buildingTarget]bool)
	for _, selector := range s.Config.Buildings {
		var match buildingTarget
		for _, entry := range catalog {
			if selector != entry.building.ID && selector != entry.building.Name {
				continue
			}
			if match != (buildingTarget{}) && match != entry {
				return nil, failure("configured_building_ambiguous")
			}
			match = entry
		}
		if match == (buildingTarget{}) {
			return nil, failure("configured_building_missing")
		}
		if !selected[match] {
			targets = append(targets, match)
			selected[match] = true
		}
	}
	return targets, nil
}

func validateFullMatrix(m upstream.Matrix, maxSection int) error {
	if len(m.Rooms) == 0 || len(m.Blocks) == 0 || m.Bounds["startXq"] != "1" || m.Bounds["endXq"] != "7" || m.Bounds["startJc"] != "" || m.Bounds["endJc"] != "" {
		return failure("matrix_full_week_required")
	}
	covered := map[int]map[int]bool{}
	for _, b := range m.Blocks {
		if b.Weekday < 1 || b.Weekday > 7 {
			return failure("invalid_matrix_day")
		}
		if covered[b.Weekday] == nil {
			covered[b.Weekday] = map[int]bool{}
		}
		for _, section := range b.Sections {
			if section < 1 || section > maxSection || covered[b.Weekday][section] {
				return failure("invalid_matrix_sections")
			}
			covered[b.Weekday][section] = true
		}
	}
	for day := 1; day <= 7; day++ {
		if len(covered[day]) != maxSection {
			return failure(fmt.Sprintf("matrix_sections_incomplete_day_%d", day))
		}
	}
	for _, room := range m.Rooms {
		if len(room.Cells) != len(m.Blocks) {
			return failure("matrix_cells_incomplete")
		}
	}
	return nil
}
