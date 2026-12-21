package api

import (
	_ "embed"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/w1ndys/easy-qfnu-kjs/backend/internal/store"
	"github.com/w1ndys/easy-qfnu-kjs/backend/internal/testdb"
)

//go:embed testdata/screen_summary.sql
var screenSummaryFixture string

const screenFixtureID = "74980120-5200-4000-8000-000000000007"
const screenBaseURL = "/api/v1/screen?snapshot_id=" + screenFixtureID + "&date=2026-12-07"
const screenURL = screenBaseURL + "&block=0102"

func TestScreenInvalidArguments(t *testing.T) {
	mux := http.NewServeMux()
	RegisterQueryRoutes(mux, nil)
	for _, path := range []string{
		"/api/v1/screen",
		"/api/v1/screen?snapshot_id=" + screenFixtureID + "&date=2026-12-07",
		"/api/v1/screen?snapshot_id=invalid&date=2026-12-07&block=0102",
		"/api/v1/screen?snapshot_id=" + screenFixtureID + "&date=2026-12-7&block=0102",
		screenURL + "&block=0304",
		"/api/v1/screen?snapshot_id=" + screenFixtureID + "&date=2026-12-07&block=",
		screenURL + "&start_block=0102",
		screenURL + "&end_block=0102",
		screenURL + "&campus_id=",
		screenURL + "&campus_id=A&campus_id=B",
		screenURL + "&campus_id=%00",
		screenURL + "&campus_id=" + strings.Repeat("a", 257),
		screenURL + "&unknown=value",
		screenURL + "&block=" + strings.Repeat("b", 199),
		screenURL + "&campus_id=" + strings.Repeat("a", 4096),
	} {
		t.Run(path, func(t *testing.T) {
			assertQueryError(t, mux, path, http.StatusBadRequest, InvalidArgument)
		})
	}
}

func screenTotalsBaseline(t *testing.T, s *store.Store, date time.Time, block, campusID string) store.ScreenTotals {
	t.Helper()
	var totals store.ScreenTotals
	if err := s.Pool.QueryRow(t.Context(),
		`SELECT count(*) FROM snapshot_rooms WHERE snapshot_id = $1`, screenFixtureID).
		Scan(&totals.SnapshotRooms); err != nil {
		t.Fatal(err)
	}

	type roomKey struct {
		campus, building, room string
	}
	rows, err := s.Pool.Query(t.Context(), `
		SELECT campus_id, building_id, upstream_id
		FROM snapshot_rooms
		WHERE snapshot_id = $1 AND ($2 = '' OR campus_id = $2)`, screenFixtureID, campusID)
	if err != nil {
		t.Fatal(err)
	}
	rooms := make(map[roomKey]bool)
	for rows.Next() {
		var key roomKey
		if err := rows.Scan(&key.campus, &key.building, &key.room); err != nil {
			t.Fatal(err)
		}
		rooms[key] = true
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}

	type observation struct {
		state, detail string
	}
	rows, err = s.Pool.Query(t.Context(), `
		SELECT campus_id, building_id, room_id, state, detail_state
		FROM observations
		WHERE snapshot_id = $1 AND date = $2 AND block_code = $3
		  AND ($4 = '' OR campus_id = $4)`, screenFixtureID, date, block, campusID)
	if err != nil {
		t.Fatal(err)
	}
	observations := make(map[roomKey]observation)
	for rows.Next() {
		var key roomKey
		var value observation
		if err := rows.Scan(&key.campus, &key.building, &key.room, &value.state, &value.detail); err != nil {
			t.Fatal(err)
		}
		observations[key] = value
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}

	totals.RoomsInScope = int64(len(rooms))
	for room := range rooms {
		observation, found := observations[room]
		if !found {
			totals.Missing++
			continue
		}
		switch observation.state {
		case "free":
			totals.Free++
		case "teaching", "borrowed", "locked", "exam", "fixed_change", "temporary_change", "cross_mode":
			totals.Occupied++
		case "compound":
			totals.Composite++
		case "unknown":
			totals.Unknown++
		default:
			t.Fatalf("unclassified fixture state %q", observation.state)
		}
		if observation.detail == "unavailable" {
			totals.DetailsUnavailable++
		}
	}
	return totals
}

func readScreenSummary(t *testing.T, w *httptest.ResponseRecorder, wantStatus int) (screenSelectionResponse, store.ScreenTotals, map[string]any) {
	t.Helper()
	body, _ := readResponse(t, w, wantStatus)
	if meta := body["meta"].(map[string]any); meta["snapshot_id"] != screenFixtureID {
		t.Fatalf("response metadata = %v", meta)
	}
	var decoded struct {
		Data struct {
			Selection screenSelectionResponse `json:"selection"`
			Totals    store.ScreenTotals      `json:"totals"`
		} `json:"data"`
	}
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	data, _ := body["data"].(map[string]any)
	return decoded.Data.Selection, decoded.Data.Totals, data
}

func TestScreenSummaryPostgres(t *testing.T) {
	s := testdb.Open(t)
	mux := http.NewServeMux()
	RegisterQueryRoutes(mux, s)
	assertQueryError(t, mux, screenURL, http.StatusConflict, NoPublishedData)
	for range 2 {
		if _, err := s.Pool.Exec(t.Context(), screenSummaryFixture); err != nil {
			t.Fatal(err)
		}
	}

	assertQueryError(t, mux, "/api/v1/screen?snapshot_id=11111111-1111-4111-8111-111111111111&date=2026-12-07&block=0102",
		http.StatusGone, SnapshotExpired)
	assertQueryError(t, mux, "/api/v1/screen?snapshot_id="+screenFixtureID+"&date=2026-12-14&block=0102",
		http.StatusUnprocessableEntity, DateOutOfCoverage)
	assertQueryError(t, mux, screenBaseURL+"&block=0506",
		http.StatusUnprocessableEntity, InvalidBlock)
	assertQueryError(t, mux, "/api/v1/screen?snapshot_id="+screenFixtureID+"&date=2026-12-08&block=0304",
		http.StatusUnprocessableEntity, InvalidBlock)
	assertQueryError(t, mux, screenURL+"&campus_id=missing", http.StatusNotFound, NotFound)

	monday := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name       string
		path       string
		campusID   string
		campusName string
	}{
		{"all", screenURL, "", ""},
		{"campus A", screenURL + "&campus_id=A", "A", "样本校区"},
		{"campus B", screenURL + "&campus_id=B", "B", "另一校区"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := adminRequest(t, mux, http.MethodGet, tc.path, "", nil, nil)
			selection, totals, data := readScreenSummary(t, w, http.StatusOK)
			if len(data) != 2 || !reflect.DeepEqual(selection, screenSelectionResponse{
				SnapshotID: screenFixtureID, Term: "2026-2027-1", SyncedAt: "2026-12-07T04:00:00Z",
				CoverageStart: "2026-12-07", CoverageEnd: "2026-12-13", DetailsComplete: false,
				Date: "2026-12-07", Weekday: 1,
				Block:    screenBlockResponse{Code: "0102", Sections: []int{1, 2}, StartTime: "08:00", EndTime: "09:30"},
				CampusID: tc.campusID, CampusName: tc.campusName,
			}) {
				t.Fatalf("selection = %+v, data = %v", selection, data)
			}
			if meta := w.Result().Header.Get("Content-Type"); meta != "application/json" {
				t.Fatalf("content type = %q", meta)
			}
			baseline := screenTotalsBaseline(t, s, monday, "0102", tc.campusID)
			if totals != baseline {
				t.Fatalf("totals = %+v, baseline = %+v", totals, baseline)
			}
			if totals.Free+totals.Occupied+totals.Composite+totals.Unknown+totals.Missing != totals.RoomsInScope {
				t.Fatalf("state counts do not sum to rooms: %+v", totals)
			}
		})
	}

	allSelection, allTotals, _ := readScreenSummary(t,
		adminRequest(t, mux, http.MethodGet, screenURL, "", nil, nil), http.StatusOK)
	if allSelection.CampusID != "" || allSelection.CampusName != "" ||
		allTotals.SnapshotRooms != 8 || allTotals.RoomsInScope != 8 ||
		allTotals.Free != 2 || allTotals.Occupied != 2 || allTotals.Composite != 1 ||
		allTotals.Unknown != 1 || allTotals.Missing != 2 || allTotals.DetailsUnavailable != 1 {
		t.Fatalf("all summary = %+v %+v", allSelection, allTotals)
	}
	campusSelection, campusTotals, _ := readScreenSummary(t,
		adminRequest(t, mux, http.MethodGet, screenURL+"&campus_id=A", "", nil, nil), http.StatusOK)
	if campusSelection.CampusName != "样本校区" || campusTotals.SnapshotRooms != 8 ||
		campusTotals.RoomsInScope != 6 || campusTotals.Free != 1 || campusTotals.Occupied != 2 ||
		campusTotals.Composite != 1 || campusTotals.Unknown != 1 || campusTotals.Missing != 1 ||
		campusTotals.DetailsUnavailable != 1 {
		t.Fatalf("campus summary = %+v %+v", campusSelection, campusTotals)
	}

	missingURL := screenBaseURL + "&block=0304"
	_, missingTotals, _ := readScreenSummary(t,
		adminRequest(t, mux, http.MethodGet, missingURL, "", nil, nil), http.StatusOK)
	if missingTotals != (store.ScreenTotals{SnapshotRooms: 8, RoomsInScope: 8, Missing: 8}) {
		t.Fatalf("empty block totals = %+v", missingTotals)
	}
}
