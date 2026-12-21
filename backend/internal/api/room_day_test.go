package api

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/w1ndys/easy-qfnu-kjs/backend/internal/testdb"
)

const (
	buildingAB1 = "WyJBIiwiQjEiXQ"
	buildingAB2 = "WyJBIiwiQjIiXQ"
	buildingBB1 = "WyJCIiwiQjEiXQ"
)

func TestRoomDayInvalidArguments(t *testing.T) {
	mux := http.NewServeMux()
	RegisterQueryRoutes(mux, nil)
	valid := "/api/v1/rooms/day?snapshot_id=" + fixtureID + "&date=2026-12-07&building_id=" + buildingAB1 + "&upstream_room_id=R1"
	for _, path := range []string{
		"/api/v1/rooms/day",
		"/api/v1/rooms/day?snapshot_id=" + fixtureID + "&date=2026-12-07&building_id=" + buildingAB1,
		"/api/v1/rooms/day?snapshot_id=" + fixtureID + "&date=2026-12-07&upstream_room_id=R1",
		"/api/v1/rooms/day?snapshot_id=" + fixtureID + "&building_id=" + buildingAB1 + "&upstream_room_id=R1",
		"/api/v1/rooms/day?date=2026-12-07&building_id=" + buildingAB1 + "&upstream_room_id=R1",
		valid + "&extra=1",
		valid + "&date=2026-12-08",
		"/api/v1/rooms/day?snapshot_id=invalid&date=2026-12-07&building_id=" + buildingAB1 + "&upstream_room_id=R1",
		"/api/v1/rooms/day?snapshot_id=" + fixtureID + "&date=2026-12-7&building_id=" + buildingAB1 + "&upstream_room_id=R1",
		"/api/v1/rooms/day?snapshot_id=" + fixtureID + "&date=2026-12-07&building_id=B1&upstream_room_id=R1",
		"/api/v1/rooms/day?snapshot_id=" + fixtureID + "&date=2026-12-07&building_id=" + buildingAB1 + "&upstream_room_id=",
		"/api/v1/rooms/day?snapshot_id=" + fixtureID + "&date=2026-12-07&building_id=" + buildingAB1 + "&upstream_room_id=%20",
	} {
		t.Run(path, func(t *testing.T) {
			assertQueryError(t, mux, path, http.StatusBadRequest, InvalidArgument)
		})
	}
}

func TestRoomDayPostgres(t *testing.T) {
	s := testdb.Open(t)
	mux := http.NewServeMux()
	RegisterQueryRoutes(mux, s)

	dayURL := func(snapshot, building, room, date string) string {
		return "/api/v1/rooms/day?snapshot_id=" + snapshot + "&building_id=" + building +
			"&upstream_room_id=" + room + "&date=" + date
	}
	assertQueryError(t, mux, dayURL(fixtureID, buildingAB1, "R1", "2026-12-07"), http.StatusConflict, NoPublishedData)

	for range 2 {
		if _, err := s.Pool.Exec(t.Context(), availableRoomsFixture); err != nil {
			t.Fatal(err)
		}
	}
	assertDay := func(snapshot, building, room, date string, want map[string]any) {
		t.Helper()
		w := httptest.NewRecorder()
		path := dayURL(snapshot, building, room, date)
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		body, _ := readResponse(t, w, http.StatusOK)
		wantBody := map[string]any{
			"data": want,
			"meta": map[string]any{"snapshot_id": snapshot},
		}
		if !reflect.DeepEqual(body, wantBody) {
			t.Fatalf("%s returned %v, want %v", path, body, wantBody)
		}
	}
	block := func(code string, sections []any, start, end, state string) map[string]any {
		return map[string]any{
			"code": code, "sections": sections, "start_time": start, "end_time": end, "state": state,
		}
	}
	roomData := func(buildingID, campusName, buildingName, roomID, roomName, date string, blocks []any) map[string]any {
		return map[string]any{
			"building_id": buildingID, "campus_name": campusName, "building_name": buildingName,
			"upstream_room_id": roomID, "room_name": roomName, "date": date, "blocks": blocks,
		}
	}

	// Monday has two blocks: 101 is free then occupied, 102 is occupied, 103
	// is unknown, and 104 has no observation rows at all.
	assertDay(fixtureID, buildingAB1, "R1", "2026-12-07", roomData(
		buildingAB1, "样本校区", "测试教学楼", "R1", "101", "2026-12-07", []any{
			block("0102", []any{1.0, 2.0}, "08:00", "09:30", "free"),
			block("0304", []any{3.0, 4.0}, "10:00", "11:30", "teaching"),
		}))
	assertDay(fixtureID, buildingAB1, "R2", "2026-12-07", roomData(
		buildingAB1, "样本校区", "测试教学楼", "R2", "102", "2026-12-07", []any{
			block("0102", []any{1.0, 2.0}, "08:00", "09:30", "teaching"),
			block("0304", []any{3.0, 4.0}, "10:00", "11:30", "missing"),
		}))
	assertDay(fixtureID, buildingAB1, "R3", "2026-12-07", roomData(
		buildingAB1, "样本校区", "测试教学楼", "R3", "103", "2026-12-07", []any{
			block("0102", []any{1.0, 2.0}, "08:00", "09:30", "unknown"),
			block("0304", []any{3.0, 4.0}, "10:00", "11:30", "missing"),
		}))
	assertDay(fixtureID, buildingAB1, "R4", "2026-12-07", roomData(
		buildingAB1, "样本校区", "测试教学楼", "R4", "104", "2026-12-07", []any{
			block("0102", []any{1.0, 2.0}, "08:00", "09:30", "missing"),
			block("0304", []any{3.0, 4.0}, "10:00", "11:30", "missing"),
		}))

	// The same upstream room ID in another building or campus reads its own room.
	assertDay(fixtureID, buildingAB2, "R1", "2026-12-07", roomData(
		buildingAB2, "样本校区", "测试实验楼", "R1", "301", "2026-12-07", []any{
			block("0102", []any{1.0, 2.0}, "08:00", "09:30", "free"),
			block("0304", []any{3.0, 4.0}, "10:00", "11:30", "teaching"),
		}))
	assertDay(fixtureID, buildingBB1, "R1", "2026-12-07", roomData(
		buildingBB1, "另一校区", "测试教学楼", "R1", "201", "2026-12-07", []any{
			block("0102", []any{1.0, 2.0}, "08:00", "09:30", "free"),
			block("0304", []any{3.0, 4.0}, "10:00", "11:30", "missing"),
		}))

	// Blocks come from the requested date's weekday catalog.
	assertDay(fixtureID, buildingAB1, "R1", "2026-12-08", roomData(
		buildingAB1, "样本校区", "测试教学楼", "R1", "101", "2026-12-08", []any{
			block("0102", []any{1.0, 2.0}, "08:00", "09:30", "missing"),
		}))
	assertDay(fixtureID, buildingAB1, "R2", "2026-12-09", roomData(
		buildingAB1, "样本校区", "测试教学楼", "R2", "102", "2026-12-09", []any{
			block("0102", []any{1.0, 2.0}, "08:00", "09:30", "free"),
			block("0304", []any{3.0, 4.0}, "10:00", "11:30", "teaching"),
			block("0506", []any{5.0, 6.0}, "14:00", "15:30", "free"),
		}))

	assertQueryError(t, mux, dayURL(fixtureID, buildingAB1, "R999", "2026-12-07"), http.StatusNotFound, NotFound)
	assertQueryError(t, mux, dayURL(fixtureID, buildingAB1, "R1", "2026-12-06"), http.StatusUnprocessableEntity, DateOutOfCoverage)

	const nextID = "74980120-5200-4000-8000-000000000002"
	if _, err := s.Pool.Exec(t.Context(), `
		INSERT INTO sync_runs (id, trigger, state, scope) VALUES ($1, 'test', 'running', '{}')`, nextID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Pool.Exec(t.Context(), `
		INSERT INTO snapshots (id, term, mode, first_monday, coverage_start, coverage_end)
		SELECT $1, term, mode, first_monday, coverage_start, coverage_end FROM snapshots WHERE id = $2`, nextID, fixtureID); err != nil {
		t.Fatal(err)
	}
	assertQueryError(t, mux, dayURL(nextID, buildingAB1, "R1", "2026-12-07"), http.StatusGone, SnapshotExpired)
	if _, err := s.Pool.Exec(t.Context(), `
		UPDATE snapshots SET state = 'published', published_at = now() WHERE id = '74980120-5200-4000-8000-000000000002';
		UPDATE snapshots SET state = 'superseded', replaced_at = now() WHERE id = '74980120-5200-4000-8000-000000000001';
		UPDATE active_snapshot SET snapshot_id = '74980120-5200-4000-8000-000000000002';`); err != nil {
		t.Fatal(err)
	}
	assertDay(fixtureID, buildingAB1, "R1", "2026-12-07", roomData(
		buildingAB1, "样本校区", "测试教学楼", "R1", "101", "2026-12-07", []any{
			block("0102", []any{1.0, 2.0}, "08:00", "09:30", "free"),
			block("0304", []any{3.0, 4.0}, "10:00", "11:30", "teaching"),
		}))
	if _, err := s.Pool.Exec(t.Context(), `DELETE FROM snapshots WHERE id = $1`, fixtureID); err != nil {
		t.Fatal(err)
	}
	assertQueryError(t, mux, dayURL(fixtureID, buildingAB1, "R1", "2026-12-07"), http.StatusGone, SnapshotExpired)
}
