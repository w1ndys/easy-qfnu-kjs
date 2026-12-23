package api

import (
	_ "embed"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/w1ndys/easy-qfnu-kjs/backend/internal/testdb"
)

//go:embed testdata/available_rooms.sql
var availableRoomsFixture string

const fixtureID = "74980120-5200-4000-8000-000000000001"
const campusRoomsURL = "/api/v1/rooms/available?date=2026-12-07&block=0102&campus_id=A&snapshot_id="
const availableRoomsURL = "/api/v1/rooms/available?date=2026-12-07&building_id=WyJBIiwiQjEiXQ&block=0102&snapshot_id="

func TestAvailableRoomsInvalidArguments(t *testing.T) {
	mux := http.NewServeMux()
	RegisterQueryRoutes(mux, nil) // Invalid requests must be rejected before database access.
	for _, query := range []string{
		"",
		availableRoomsURL + "invalid",
		availableRoomsURL + fixtureID + "&block=0304",
		availableRoomsURL + fixtureID + "&start_block=0102",
		campusRoomsURL + fixtureID + "&end_block=",
		"/api/v1/rooms/available?snapshot_id=" + fixtureID + "&date=2026-12-07&campus_id=A&start_block=0102&start_block=0304",
		availableRoomsURL + fixtureID + "&campus_id=A",
		campusRoomsURL + fixtureID + "&campus_id=B",
		"/api/v1/rooms/available?snapshot_id=" + fixtureID + "&date=2026-12-07&block=0102",
		"/api/v1/rooms/available?snapshot_id=" + fixtureID + "&date=2026-12-07&block=0102&campus_id=",
		"/api/v1/rooms/available?snapshot_id=" + fixtureID + "&date=2026-12-7&building_id=WyJBIiwiQjEiXQ&block=0102",
		"/api/v1/rooms/available?snapshot_id=" + fixtureID + "&date=2026-12-07&building_id=B1&block=0102",
		availableRoomsURL + fixtureID + "&q=" + strings.Repeat("a", 81),
		availableRoomsURL + fixtureID + "&q=%00",
		availableRoomsURL + fixtureID + "&q=1&q=2",
		availableRoomsURL + fixtureID + "&page=0",
		availableRoomsURL + fixtureID + "&page=-1",
		availableRoomsURL + fixtureID + "&page=abc",
		availableRoomsURL + fixtureID + "&page_size=0",
		availableRoomsURL + fixtureID + "&page_size=101",
		availableRoomsURL + fixtureID + "&page_size=abc",
		availableRoomsURL + fixtureID + "&page=1&page=2",
	} {
		t.Run(query, func(t *testing.T) {
			if query == "" {
				query = "/api/v1/rooms/available"
			}
			assertQueryError(t, mux, query, http.StatusBadRequest, InvalidArgument)
		})
	}
}

func TestAvailableRoomsKeywordBoundary(t *testing.T) {
	base := "snapshot_id=" + fixtureID + "&date=2026-12-07&campus_id=A&q="
	keyword := strings.Repeat("教", 80)
	q, ok := parseAvailableRoomsQuery(base + url.QueryEscape(keyword))
	if !ok || q.Keyword != keyword {
		t.Fatalf("80-rune keyword should be accepted, got ok=%v keyword=%q", ok, q.Keyword)
	}
	if _, ok := parseAvailableRoomsQuery(base + url.QueryEscape(keyword+"教")); ok {
		t.Fatal("81-rune keyword should be rejected")
	}
}

func TestAvailableRoomsPostgres(t *testing.T) {
	s := testdb.Open(t)
	mux := http.NewServeMux()
	RegisterQueryRoutes(mux, s)

	assertContext := func(wantSnapshot string) {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/context", nil))
		body, _ := readResponse(t, w, http.StatusOK)
		data, _ := body["data"].(map[string]any)
		meta, _ := body["meta"].(map[string]any)
		if data["has_data"] != (wantSnapshot != "") {
			t.Fatalf("context = %v, want snapshot %q", body, wantSnapshot)
		}
		if wantSnapshot == "" {
			if len(data) != 1 || len(meta) != 0 {
				t.Fatalf("empty context = %v", body)
			}
			return
		}
		if meta["snapshot_id"] != wantSnapshot {
			t.Fatalf("context meta = %v, want snapshot %q", meta, wantSnapshot)
		}
		if _, ok := data["details_complete"].(bool); !ok {
			t.Fatalf("context missing details_complete: %v", data)
		}
		if _, ok := data["is_stale"].(bool); !ok {
			t.Fatalf("context missing is_stale: %v", data)
		}
		syncedAt, _ := data["synced_at"].(string)
		if _, err := time.Parse(time.RFC3339, syncedAt); err != nil {
			t.Fatalf("context synced_at = %q: %v", syncedAt, err)
		}
	}
	const catalogURL = "/api/v1/catalog?snapshot_id="
	assertContext("")
	assertQueryError(t, mux, catalogURL+fixtureID, http.StatusConflict, NoPublishedData)
	assertQueryError(t, mux, availableRoomsURL+fixtureID, http.StatusConflict, NoPublishedData)
	assertQueryError(t, mux, campusRoomsURL+fixtureID, http.StatusConflict, NoPublishedData)

	// The SQL fixture is also the manual acceptance sample. Run it twice
	// to verify reloading replaces the fixture without duplicating rows.
	for range 2 {
		if _, err := s.Pool.Exec(t.Context(), availableRoomsFixture); err != nil {
			t.Fatal(err)
		}
	}
	assertContext(fixtureID)
	assertQueryData(t, mux, catalogURL+fixtureID, map[string]any{
		"meta": map[string]any{"snapshot_id": fixtureID},
		"data": map[string]any{
			"coverage_start": "2026-12-07", "coverage_end": "2026-12-13",
			"buildings": []any{
				map[string]any{"building_id": "WyJBIiwiQjEiXQ", "building_name": "测试教学楼", "campus_id": "A", "campus_name": "样本校区"},
				map[string]any{"building_id": "WyJBIiwiQjIiXQ", "building_name": "测试实验楼", "campus_id": "A", "campus_name": "样本校区"},
				map[string]any{"building_id": "WyJCIiwiQjEiXQ", "building_name": "测试教学楼", "campus_id": "B", "campus_name": "另一校区"},
			},
			"blocks": []any{
				map[string]any{"weekday": 1.0, "code": "0102", "sections": []any{1.0, 2.0}, "start_time": "08:00", "end_time": "09:30"},
				map[string]any{"weekday": 1.0, "code": "0304", "sections": []any{3.0, 4.0}, "start_time": "10:00", "end_time": "11:30"},
				map[string]any{"weekday": 2.0, "code": "0102", "sections": []any{1.0, 2.0}, "start_time": "08:00", "end_time": "09:30"},
				map[string]any{"weekday": 3.0, "code": "0102", "sections": []any{1.0, 2.0}, "start_time": "08:00", "end_time": "09:30"},
				map[string]any{"weekday": 3.0, "code": "0304", "sections": []any{3.0, 4.0}, "start_time": "10:00", "end_time": "11:30"},
				map[string]any{"weekday": 3.0, "code": "0506", "sections": []any{5.0, 6.0}, "start_time": "14:00", "end_time": "15:30"},
			},
		},
	})

	wantRooms := []any{map[string]any{
		"upstream_room_id": "R1", "room_name": "101", "building_name": "测试教学楼", "campus_name": "样本校区", "building_id": "WyJBIiwiQjEiXQ",
	}}
	assertRoomsPage := func(path string, rooms []any, page, pageSize int, total int64) {
		t.Helper()
		assertQueryData(t, mux, path, map[string]any{
			"data": map[string]any{
				"items": rooms, "page": float64(page), "page_size": float64(pageSize), "total": float64(total),
			},
			"meta": map[string]any{"snapshot_id": fixtureID},
		})
	}
	assertRooms := func(path string, rooms []any) {
		t.Helper()
		assertRoomsPage(path, rooms, 1, 20, int64(len(rooms)))
	}
	assertRooms(availableRoomsURL+fixtureID, wantRooms)

	const route = "/api/v1/rooms/available?snapshot_id=" + fixtureID
	const building = "&building_id=WyJBIiwiQjEiXQ"
	campusRooms := []any{wantRooms[0], map[string]any{
		"upstream_room_id": "R1", "room_name": "301", "building_name": "测试实验楼", "campus_name": "样本校区", "building_id": "WyJBIiwiQjIiXQ",
	}}
	room301 := campusRooms[1]
	assertRooms(campusRoomsURL+fixtureID, campusRooms)
	assertRooms(route+"&campus_id=B&date=2026-12-07&block=0102", []any{map[string]any{
		"upstream_room_id": "R1", "room_name": "201", "building_name": "测试教学楼", "campus_name": "另一校区", "building_id": "WyJCIiwiQjEiXQ",
	}})
	assertRooms(route+"&campus_id=A&date=2026-12-07&block=0304", []any{})
	assertQueryError(t, mux, route+"&campus_id=missing&date=2026-12-07&block=0102", http.StatusNotFound, NotFound)
	assertRooms(route+building+"&date=2026-12-07&block=0304", []any{})
	assertQueryError(t, mux, route+building+"&date=2026-12-08&block=0304", http.StatusUnprocessableEntity, InvalidBlock)
	assertQueryError(t, mux, route+building+"&date=2026-12-06&block=0102", http.StatusUnprocessableEntity, DateOutOfCoverage)
	assertQueryError(t, mux, route+"&building_id=WyJBIiwiQjkiXQ&date=2026-12-07&block=0102", http.StatusNotFound, NotFound)
	const keywordRoute = route + "&campus_id=A&date=2026-12-07&block=0102&q="
	assertRooms(keywordRoute+"10", wantRooms)
	assertRooms(keywordRoute+"30", []any{room301})
	assertRooms(keywordRoute+"0", campusRooms)
	assertRooms(keywordRoute+"%25", []any{})
	assertRooms(keywordRoute+"_", []any{})
	assertRooms(keywordRoute+"999", []any{})
	assertRooms(keywordRoute, campusRooms)
	assertRoomsPage(campusRoomsURL+fixtureID+"&page_size=1", wantRooms, 1, 1, 2)
	assertRoomsPage(campusRoomsURL+fixtureID+"&page_size=1&page=2", []any{room301}, 2, 1, 2)
	assertRoomsPage(campusRoomsURL+fixtureID+"&page_size=1&page=3", []any{}, 3, 1, 2)
	assertRoomsPage(campusRoomsURL+fixtureID+"&page=2&page_size=5", []any{}, 2, 5, 2)
	assertRoomsPage(keywordRoute+"0&page_size=1&page=2", []any{room301}, 2, 1, 2)

	const rangeURL = route + "&campus_id=A&date=2026-12-09"
	assertRooms(rangeURL+"&start_block=0102&end_block=0506", wantRooms)
	assertRooms(rangeURL+"&start_block=&end_block=0304", campusRooms)
	assertRooms(rangeURL+"&start_block=0304", wantRooms)
	assertRooms(rangeURL, wantRooms)
	assertRooms(rangeURL+"&start_block=0304&end_block=0304", campusRooms)
	assertRooms(rangeURL+"&start_block=0102&end_block=0506&q=10", wantRooms)
	assertRooms(route+building+"&date=2026-12-09&start_block=0304&end_block=0304", wantRooms)
	assertQueryError(t, mux, rangeURL+"&start_block=0506&end_block=0102", http.StatusUnprocessableEntity, InvalidBlockRange)
	assertQueryError(t, mux, rangeURL+"&end_block=9999", http.StatusUnprocessableEntity, InvalidBlock)
	assertQueryError(t, mux, route+building+"&date=2026-12-10", http.StatusUnprocessableEntity, InvalidBlock)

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
	assertQueryError(t, mux, availableRoomsURL+nextID, http.StatusGone, SnapshotExpired)
	if _, err := s.Pool.Exec(t.Context(), `
		UPDATE snapshots SET state = 'published', published_at = now() WHERE id = '74980120-5200-4000-8000-000000000002';
		UPDATE snapshots SET state = 'superseded', replaced_at = now() WHERE id = '74980120-5200-4000-8000-000000000001';
		UPDATE active_snapshot SET snapshot_id = '74980120-5200-4000-8000-000000000002';`); err != nil {
		t.Fatal(err)
	}
	assertContext(nextID)
	assertRooms(availableRoomsURL+fixtureID, wantRooms)
	assertRooms(campusRoomsURL+fixtureID, campusRooms)
	if _, err := s.Pool.Exec(t.Context(), `UPDATE snapshots SET state = 'deleting' WHERE id = $1`, fixtureID); err != nil {
		t.Fatal(err)
	}
	assertQueryError(t, mux, availableRoomsURL+fixtureID, http.StatusGone, SnapshotExpired)
	assertQueryError(t, mux, campusRoomsURL+fixtureID, http.StatusGone, SnapshotExpired)
	assertQueryError(t, mux, catalogURL+fixtureID, http.StatusGone, SnapshotExpired)
	if _, err := s.Pool.Exec(t.Context(), `DELETE FROM snapshots WHERE id = $1`, fixtureID); err != nil {
		t.Fatal(err)
	}
	assertQueryError(t, mux, availableRoomsURL+fixtureID, http.StatusGone, SnapshotExpired)
	assertQueryError(t, mux, campusRoomsURL+fixtureID, http.StatusGone, SnapshotExpired)
	assertQueryError(t, mux, catalogURL+fixtureID, http.StatusGone, SnapshotExpired)
}

func assertQueryError(t *testing.T, mux *http.ServeMux, path string, status int, code ErrorCode) {
	t.Helper()
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
	body, _ := readResponse(t, w, status)
	problem, _ := body["error"].(map[string]any)
	if problem["code"] != string(code) {
		t.Fatalf("%s returned %v, want %s", path, body, code)
	}
}

func assertQueryData(t *testing.T, mux *http.ServeMux, path string, want map[string]any) {
	t.Helper()
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
	body, _ := readResponse(t, w, http.StatusOK)
	if !reflect.DeepEqual(body, want) {
		t.Fatalf("%s returned %v, want %v", path, body, want)
	}
}
