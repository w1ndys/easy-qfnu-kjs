package api

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/w1ndys/easy-qfnu-kjs/backend/internal/testdb"
)

func TestRoomDetailsInvalidArguments(t *testing.T) {
	mux := http.NewServeMux()
	RegisterQueryRoutes(mux, nil)
	valid := "/api/v1/rooms/details?snapshot_id=" + fixtureID + "&date=2026-12-07&building_id=" + buildingAB1 +
		"&upstream_room_id=R1&block=0304"
	for _, path := range []string{
		"/api/v1/rooms/details",
		"/api/v1/rooms/details?snapshot_id=" + fixtureID + "&date=2026-12-07&building_id=" + buildingAB1 + "&upstream_room_id=R1",
		"/api/v1/rooms/details?snapshot_id=" + fixtureID + "&date=2026-12-07&building_id=" + buildingAB1 + "&block=0304",
		"/api/v1/rooms/details?snapshot_id=" + fixtureID + "&date=2026-12-07&upstream_room_id=R1&block=0304",
		"/api/v1/rooms/details?date=2026-12-07&building_id=" + buildingAB1 + "&upstream_room_id=R1&block=0304",
		valid + "&extra=1",
		valid + "&block=0102",
		"/api/v1/rooms/details?snapshot_id=invalid&date=2026-12-07&building_id=" + buildingAB1 + "&upstream_room_id=R1&block=0304",
		"/api/v1/rooms/details?snapshot_id=" + fixtureID + "&date=2026-12-7&building_id=" + buildingAB1 + "&upstream_room_id=R1&block=0304",
		"/api/v1/rooms/details?snapshot_id=" + fixtureID + "&date=2026-12-07&building_id=B1&upstream_room_id=R1&block=0304",
		"/api/v1/rooms/details?snapshot_id=" + fixtureID + "&date=2026-12-07&building_id=" + buildingAB1 + "&upstream_room_id=&block=0304",
		"/api/v1/rooms/details?snapshot_id=" + fixtureID + "&date=2026-12-07&building_id=" + buildingAB1 + "&upstream_room_id=R1&block=",
	} {
		t.Run(path, func(t *testing.T) {
			assertQueryError(t, mux, path, http.StatusBadRequest, InvalidArgument)
		})
	}
}

func TestRoomDetailsPostgres(t *testing.T) {
	s := testdb.Open(t)
	mux := http.NewServeMux()
	RegisterQueryRoutes(mux, s)

	detailsURL := func(snapshot, building, room, date, block string) string {
		return "/api/v1/rooms/details?snapshot_id=" + snapshot + "&building_id=" + building +
			"&upstream_room_id=" + room + "&date=" + date + "&block=" + block
	}
	assertQueryError(t, mux, detailsURL(fixtureID, buildingAB1, "R1", "2026-12-07", "0304"), http.StatusConflict, NoPublishedData)

	for range 2 {
		if _, err := s.Pool.Exec(t.Context(), availableRoomsFixture); err != nil {
			t.Fatal(err)
		}
	}
	assertDetails := func(snapshot, building, room, date, block string, want map[string]any) {
		t.Helper()
		w := httptest.NewRecorder()
		path := detailsURL(snapshot, building, room, date, block)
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
	roomData := func(buildingID, campusName, buildingName, roomID, roomName, date, block, state, status string, records []any) map[string]any {
		return map[string]any{
			"building_id": buildingID, "campus_name": campusName, "building_name": buildingName,
			"upstream_room_id": roomID, "room_name": roomName, "date": date, "block": block,
			"state": state, "detail_status": status, "records": records,
		}
	}

	// The ready cell stores two records and extra personal fields; only the
	// confirmed public projection is returned.
	assertDetails(fixtureID, buildingAB1, "R1", "2026-12-07", "0304", roomData(
		buildingAB1, "样本校区", "测试教学楼", "R1", "101", "2026-12-07", "0304", "teaching", "ready", []any{
			map[string]any{"course": "合成课程A", "raw_weeks": "1-5,7-16", "time_flag": "单双周"},
			map[string]any{"course": "合成课程B", "raw_weeks": "2-16", "time_flag": "双周"},
		}))
	assertDetails(fixtureID, buildingAB1, "R2", "2026-12-07", "0102", roomData(
		buildingAB1, "样本校区", "测试教学楼", "R2", "102", "2026-12-07", "0102", "teaching", "unavailable", []any{}))
	assertDetails(fixtureID, buildingAB2, "R1", "2026-12-07", "0304", roomData(
		buildingAB2, "样本校区", "测试实验楼", "R1", "301", "2026-12-07", "0304", "teaching", "empty", []any{}))
	assertDetails(fixtureID, buildingAB1, "R3", "2026-12-07", "0102", roomData(
		buildingAB1, "样本校区", "测试教学楼", "R3", "103", "2026-12-07", "0102", "unknown", "empty", []any{}))
	assertDetails(fixtureID, buildingAB1, "R1", "2026-12-07", "0102", roomData(
		buildingAB1, "样本校区", "测试教学楼", "R1", "101", "2026-12-07", "0102", "free", "not_applicable", []any{}))

	assertQueryError(t, mux, detailsURL(fixtureID, buildingAB1, "R4", "2026-12-07", "0304"), http.StatusNotFound, NotFound)
	assertQueryError(t, mux, detailsURL(fixtureID, buildingAB1, "R999", "2026-12-07", "0304"), http.StatusNotFound, NotFound)
	assertQueryError(t, mux, detailsURL(fixtureID, buildingAB1, "R1", "2026-12-07", "0506"), http.StatusUnprocessableEntity, InvalidBlock)
	assertQueryError(t, mux, detailsURL(fixtureID, buildingAB1, "R1", "2026-12-06", "0304"), http.StatusUnprocessableEntity, DateOutOfCoverage)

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
	assertQueryError(t, mux, detailsURL(nextID, buildingAB1, "R1", "2026-12-07", "0304"), http.StatusGone, SnapshotExpired)
	if _, err := s.Pool.Exec(t.Context(), `
		UPDATE snapshots SET state = 'published', published_at = now() WHERE id = '74980120-5200-4000-8000-000000000002';
		UPDATE snapshots SET state = 'superseded', replaced_at = now() WHERE id = '74980120-5200-4000-8000-000000000001';
		UPDATE active_snapshot SET snapshot_id = '74980120-5200-4000-8000-000000000002';`); err != nil {
		t.Fatal(err)
	}
	assertDetails(fixtureID, buildingAB1, "R1", "2026-12-07", "0304", roomData(
		buildingAB1, "样本校区", "测试教学楼", "R1", "101", "2026-12-07", "0304", "teaching", "ready", []any{
			map[string]any{"course": "合成课程A", "raw_weeks": "1-5,7-16", "time_flag": "单双周"},
			map[string]any{"course": "合成课程B", "raw_weeks": "2-16", "time_flag": "双周"},
		}))
	if _, err := s.Pool.Exec(t.Context(), `DELETE FROM snapshots WHERE id = $1`, fixtureID); err != nil {
		t.Fatal(err)
	}
	assertQueryError(t, mux, detailsURL(fixtureID, buildingAB1, "R1", "2026-12-07", "0304"), http.StatusGone, SnapshotExpired)
}
