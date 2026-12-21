package api

import (
	_ "embed"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sort"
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

type baselineRoom struct {
	campus, building, room             string
	campusName, buildingName, roomName string
}

type baselineObservation struct {
	state, detail string
}

type baselineCounts struct {
	free, occupied, composite, unknown, missing, detailsUnavailable int64
}

func (c *baselineCounts) add(observation baselineObservation, found bool) {
	if !found {
		c.missing++
		return
	}
	switch observation.state {
	case "free":
		c.free++
	case "teaching", "borrowed", "locked", "exam", "fixed_change", "temporary_change", "cross_mode":
		c.occupied++
	case "compound":
		c.composite++
	case "unknown":
		c.unknown++
	}
	if observation.detail == "unavailable" {
		c.detailsUnavailable++
	}
}

type baselineBlock struct {
	weekday int
	block   store.ScreenBlock
}

type screenBaseline struct {
	totals    store.ScreenTotals
	buildings []store.ScreenBuilding
	heatmap   []store.ScreenHeatmapCell
}

func occupancyRate(free, occupied, composite int64) *float64 {
	denominator := free + occupied + composite
	if denominator == 0 {
		return nil
	}
	rate := float64(occupied+composite) / float64(denominator)
	return &rate
}

func screenBaselineFor(t *testing.T, s *store.Store, date time.Time, block, campusID string) screenBaseline {
	t.Helper()
	var baseline screenBaseline
	if err := s.Pool.QueryRow(t.Context(),
		`SELECT count(*) FROM snapshot_rooms WHERE snapshot_id = $1`, screenFixtureID).
		Scan(&baseline.totals.SnapshotRooms); err != nil {
		t.Fatal(err)
	}

	rows, err := s.Pool.Query(t.Context(), `
		SELECT campus_id, campus_name, building_id, building_name, upstream_id, name
		FROM snapshot_rooms
		WHERE snapshot_id = $1 AND ($2 = '' OR campus_id = $2)`, screenFixtureID, campusID)
	if err != nil {
		t.Fatal(err)
	}
	rooms := make([]baselineRoom, 0)
	for rows.Next() {
		var room baselineRoom
		if err := rows.Scan(&room.campus, &room.campusName, &room.building, &room.buildingName,
			&room.room, &room.roomName); err != nil {
			t.Fatal(err)
		}
		rooms = append(rooms, room)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}

	blockRows, err := s.Pool.Query(t.Context(), `
		SELECT weekday, code, sections, start_time, end_time
		FROM snapshot_blocks
		WHERE snapshot_id = $1
		ORDER BY weekday, start_time, code`, screenFixtureID)
	if err != nil {
		t.Fatal(err)
	}
	blocks := make([]baselineBlock, 0)
	for blockRows.Next() {
		var entry baselineBlock
		if err := blockRows.Scan(&entry.weekday, &entry.block.Code, &entry.block.Sections,
			&entry.block.StartTime, &entry.block.EndTime); err != nil {
			t.Fatal(err)
		}
		blocks = append(blocks, entry)
	}
	if err := blockRows.Err(); err != nil {
		t.Fatal(err)
	}

	type observationKey struct {
		date, block string
		room        baselineRoom
	}
	rows, err = s.Pool.Query(t.Context(), `
		SELECT date, campus_id, building_id, room_id, block_code, state, detail_state
		FROM observations
		WHERE snapshot_id = $1
		  AND date BETWEEN DATE '2026-12-07' AND DATE '2026-12-10'
		  AND ($2 = '' OR campus_id = $2)`, screenFixtureID, campusID)
	if err != nil {
		t.Fatal(err)
	}
	observations := make(map[observationKey]baselineObservation)
	for rows.Next() {
		var day time.Time
		var key observationKey
		var value baselineObservation
		if err := rows.Scan(&day, &key.room.campus, &key.room.building, &key.room.room,
			&key.block, &value.state, &value.detail); err != nil {
			t.Fatal(err)
		}
		key.date = day.Format(time.DateOnly)
		observations[key] = value
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}

	var totalCounts baselineCounts
	type buildingKey struct {
		campus, building string
	}
	buildingCounts := make(map[buildingKey]*baselineCounts)
	buildingNames := make(map[buildingKey]store.ScreenBuilding)
	for _, room := range rooms {
		key := buildingKey{room.campus, room.building}
		entry, ok := buildingNames[key]
		if !ok {
			entry = store.ScreenBuilding{
				SourceBuildingID: room.building, CampusID: room.campus,
				CampusName: room.campusName, BuildingName: room.buildingName,
			}
			buildingCounts[key] = &baselineCounts{}
		}
		entry.RoomsInScope++
		buildingNames[key] = entry
		observation, found := observations[observationKey{
			date: date.Format(time.DateOnly), block: block,
			room: baselineRoom{campus: room.campus, building: room.building, room: room.room},
		}]
		totalCounts.add(observation, found)
		buildingCounts[key].add(observation, found)
	}
	baseline.totals.RoomsInScope = int64(len(rooms))
	baseline.totals.Free = totalCounts.free
	baseline.totals.Occupied = totalCounts.occupied
	baseline.totals.Composite = totalCounts.composite
	baseline.totals.Unknown = totalCounts.unknown
	baseline.totals.Missing = totalCounts.missing
	baseline.totals.DetailsUnavailable = totalCounts.detailsUnavailable

	for key, entry := range buildingNames {
		counts := buildingCounts[key]
		entry.Free = counts.free
		entry.Occupied = counts.occupied
		entry.Composite = counts.composite
		entry.Unknown = counts.unknown
		entry.Missing = counts.missing
		entry.DetailsUnavailable = counts.detailsUnavailable
		baseline.buildings = append(baseline.buildings, entry)
	}
	sort.Slice(baseline.buildings, func(i, j int) bool {
		left, right := baseline.buildings[i], baseline.buildings[j]
		if left.Free != right.Free {
			return left.Free > right.Free
		}
		if left.CampusID != right.CampusID {
			return left.CampusID < right.CampusID
		}
		return left.SourceBuildingID < right.SourceBuildingID
	})

	weekdayOffset := (int(date.Weekday()) + 6) % 7
	firstDay := date.AddDate(0, 0, -weekdayOffset)
	lastDay := firstDay.AddDate(0, 0, 6)
	coverageStart := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	coverageEnd := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	if firstDay.Before(coverageStart) {
		firstDay = coverageStart
	}
	if lastDay.After(coverageEnd) {
		lastDay = coverageEnd
	}
	for day := firstDay; !day.After(lastDay); day = day.AddDate(0, 0, 1) {
		weekday := (int(day.Weekday())+6)%7 + 1
		for _, entry := range blocks {
			if entry.weekday != weekday {
				continue
			}
			var counts baselineCounts
			for _, room := range rooms {
				observation, found := observations[observationKey{
					date: day.Format(time.DateOnly), block: entry.block.Code,
					room: baselineRoom{campus: room.campus, building: room.building, room: room.room},
				}]
				counts.add(observation, found)
			}
			baseline.heatmap = append(baseline.heatmap, store.ScreenHeatmapCell{
				Date: day.Format(time.DateOnly), Weekday: weekday, Block: entry.block,
				RoomsInScope: int64(len(rooms)), Free: counts.free, Occupied: counts.occupied,
				Composite: counts.composite, Unknown: counts.unknown, Missing: counts.missing,
				OccupancyRate: occupancyRate(counts.free, counts.occupied, counts.composite),
			})
		}
	}
	return baseline
}

type screenPayload struct {
	Selection     screenSelectionResponse
	Totals        store.ScreenTotals
	Buildings     []screenBuildingResponse
	Heatmap       []store.ScreenHeatmapCell
	RunSummary    *screenRunSummaryResponse
	QueryInsights screenQueryInsightsResponse
}

func readScreenSummary(t *testing.T, w *httptest.ResponseRecorder, wantStatus int) (screenPayload, map[string]any) {
	t.Helper()
	body, _ := readResponse(t, w, wantStatus)
	if meta := body["meta"].(map[string]any); meta["snapshot_id"] != screenFixtureID {
		t.Fatalf("response metadata = %v", meta)
	}
	var decoded struct {
		Data struct {
			Selection     screenSelectionResponse     `json:"selection"`
			Totals        store.ScreenTotals          `json:"totals"`
			Buildings     []screenBuildingResponse    `json:"buildings"`
			Heatmap       []store.ScreenHeatmapCell   `json:"heatmap"`
			RunSummary    *screenRunSummaryResponse   `json:"run_summary"`
			QueryInsights screenQueryInsightsResponse `json:"query_insights"`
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
	return screenPayload{
		Selection: decoded.Data.Selection, Totals: decoded.Data.Totals, Buildings: decoded.Data.Buildings,
		Heatmap: decoded.Data.Heatmap, RunSummary: decoded.Data.RunSummary, QueryInsights: decoded.Data.QueryInsights,
	}, data
}

func assertScreenBreakdown(t *testing.T, got screenPayload, want screenBaseline) {
	t.Helper()
	if len(got.Heatmap) != len(want.heatmap) {
		t.Fatalf("heatmap = %+v, want %+v", got.Heatmap, want.heatmap)
	}
	for i := range got.Heatmap {
		gotRate := got.Heatmap[i].OccupancyRate
		wantRate := want.heatmap[i].OccupancyRate
		if (gotRate == nil) != (wantRate == nil) ||
			(gotRate != nil && math.Abs(*gotRate-*wantRate) > 1e-12) {
			t.Fatalf("heatmap[%d] rate = %v, want %v", i, gotRate, wantRate)
		}
		gotCopy, wantCopy := got.Heatmap[i], want.heatmap[i]
		gotCopy.OccupancyRate, wantCopy.OccupancyRate = nil, nil
		if !reflect.DeepEqual(gotCopy, wantCopy) {
			t.Fatalf("heatmap[%d] = %+v, want %+v", i, got.Heatmap[i], want.heatmap[i])
		}
	}
	if len(got.Buildings) != len(want.buildings) {
		t.Fatalf("buildings = %+v, want %+v", got.Buildings, want.buildings)
	}
	for i, building := range got.Buildings {
		wantBuilding := want.buildings[i]
		expectedID := encodeBuildingID(wantBuilding.CampusID, wantBuilding.SourceBuildingID)
		wantBuilding.SourceBuildingID = ""
		if building.BuildingID != expectedID || building.ScreenBuilding != wantBuilding {
			t.Fatalf("building[%d] = %+v, want %+v", i, building, want.buildings[i])
		}
	}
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
			payload, data := readScreenSummary(t, w, http.StatusOK)
			if len(data) != 6 || !reflect.DeepEqual(payload.Selection, screenSelectionResponse{
				SnapshotID: screenFixtureID, Term: "2026-2027-1", SyncedAt: "2026-12-07T04:00:00Z",
				CoverageStart: "2026-12-07", CoverageEnd: "2026-12-10", DetailsComplete: false,
				Date: "2026-12-07", Weekday: 1,
				Block:    screenBlockResponse{Code: "0102", Sections: []int{1, 2}, StartTime: "08:00", EndTime: "09:30"},
				CampusID: tc.campusID, CampusName: tc.campusName,
			}) {
				t.Fatalf("selection = %+v, data = %v", payload.Selection, data)
			}
			if meta := w.Result().Header.Get("Content-Type"); meta != "application/json" {
				t.Fatalf("content type = %q", meta)
			}
			expectedRun := &screenRunSummaryResponse{
				RunID: "74980120-5200-4000-8000-000000000008", State: "running", Phase: "details",
				MatricesTotal: 8, MatricesDone: 8, DetailsTotal: 100, DetailsDone: 42,
				StartedAt: "2026-12-07T05:00:00Z", UpdatedAt: "2026-12-07T05:05:00Z",
			}
			if !reflect.DeepEqual(payload.RunSummary, expectedRun) {
				t.Fatalf("run summary = %+v, want %+v", payload.RunSummary, expectedRun)
			}
			if payload.QueryInsights.WindowDays != 7 || payload.QueryInsights.TotalSearches != 0 ||
				len(payload.QueryInsights.TopBuildings) != 0 || len(payload.QueryInsights.TopTimeRanges) != 0 {
				t.Fatalf("empty query insights = %+v", payload.QueryInsights)
			}
			runJSON, _ := json.Marshal(payload.RunSummary)
			for _, forbidden := range []string{"trigger", "scope", "error_code", "details_failed", "2026-2027-2"} {
				if strings.Contains(string(runJSON), forbidden) {
					t.Fatalf("run summary exposed %q: %s", forbidden, runJSON)
				}
			}
			responseJSON, _ := json.Marshal(data)
			for _, forbidden := range []string{"upstream:private", "历史楼栋", "另一栋楼"} {
				if strings.Contains(string(responseJSON), forbidden) {
					t.Fatalf("screen response exposed %q", forbidden)
				}
			}
			baseline := screenBaselineFor(t, s, monday, "0102", tc.campusID)
			if payload.Totals != baseline.totals {
				t.Fatalf("totals = %+v, baseline = %+v", payload.Totals, baseline.totals)
			}
			assertScreenBreakdown(t, payload, baseline)
			if payload.Totals.Free+payload.Totals.Occupied+payload.Totals.Composite+
				payload.Totals.Unknown+payload.Totals.Missing != payload.Totals.RoomsInScope {
				t.Fatalf("state counts do not sum to rooms: %+v", payload.Totals)
			}
		})
	}

	allPayload, _ := readScreenSummary(t,
		adminRequest(t, mux, http.MethodGet, screenURL, "", nil, nil), http.StatusOK)
	allSelection, allTotals := allPayload.Selection, allPayload.Totals
	if allSelection.CampusID != "" || allSelection.CampusName != "" ||
		allTotals.SnapshotRooms != 8 || allTotals.RoomsInScope != 8 ||
		allTotals.Free != 2 || allTotals.Occupied != 2 || allTotals.Composite != 1 ||
		allTotals.Unknown != 1 || allTotals.Missing != 2 || allTotals.DetailsUnavailable != 1 {
		t.Fatalf("all summary = %+v %+v", allSelection, allTotals)
	}
	if len(allPayload.Buildings) != 3 ||
		allPayload.Buildings[0].BuildingID != encodeBuildingID("A", "B1") ||
		allPayload.Buildings[0].Free != 1 || allPayload.Buildings[0].RoomsInScope != 5 ||
		allPayload.Buildings[1].CampusID != "B" || allPayload.Buildings[1].Free != 1 ||
		allPayload.Buildings[2].BuildingID != encodeBuildingID("A", "B2") {
		t.Fatalf("building order = %+v", allPayload.Buildings)
	}
	if len(allPayload.Heatmap) != 3 ||
		allPayload.Heatmap[0].Date != "2026-12-07" || allPayload.Heatmap[0].Block.Code != "0102" ||
		allPayload.Heatmap[1].Date != "2026-12-07" || allPayload.Heatmap[1].Block.Code != "0304" ||
		allPayload.Heatmap[2].Date != "2026-12-08" || allPayload.Heatmap[2].Block.Code != "0102" ||
		allPayload.Heatmap[1].OccupancyRate != nil || allPayload.Heatmap[2].Missing != 4 {
		t.Fatalf("heatmap = %+v", allPayload.Heatmap)
	}

	campusPayload, _ := readScreenSummary(t,
		adminRequest(t, mux, http.MethodGet, screenURL+"&campus_id=A", "", nil, nil), http.StatusOK)
	campusSelection, campusTotals := campusPayload.Selection, campusPayload.Totals
	if campusSelection.CampusName != "样本校区" || campusTotals.SnapshotRooms != 8 ||
		campusTotals.RoomsInScope != 6 || campusTotals.Free != 1 || campusTotals.Occupied != 2 ||
		campusTotals.Composite != 1 || campusTotals.Unknown != 1 || campusTotals.Missing != 1 ||
		campusTotals.DetailsUnavailable != 1 {
		t.Fatalf("campus summary = %+v %+v", campusSelection, campusTotals)
	}

	missingURL := screenBaseURL + "&block=0304"
	missingPayload, _ := readScreenSummary(t,
		adminRequest(t, mux, http.MethodGet, missingURL, "", nil, nil), http.StatusOK)
	if missingPayload.Totals != (store.ScreenTotals{SnapshotRooms: 8, RoomsInScope: 8, Missing: 8}) {
		t.Fatalf("empty block totals = %+v", missingPayload.Totals)
	}

	if _, err := s.Pool.Exec(t.Context(), `
		UPDATE sync_runs
		SET state='failed', details_done=43, updated_at='2026-12-07T05:06:00Z'
		WHERE id='74980120-5200-4000-8000-000000000008'`); err != nil {
		t.Fatal(err)
	}
	terminalPayload, _ := readScreenSummary(t,
		adminRequest(t, mux, http.MethodGet, screenURL, "", nil, nil), http.StatusOK)
	if terminalPayload.Selection.SnapshotID != screenFixtureID ||
		terminalPayload.RunSummary == nil || terminalPayload.RunSummary.State != "failed" ||
		terminalPayload.RunSummary.DetailsDone != 43 ||
		terminalPayload.RunSummary.UpdatedAt != "2026-12-07T05:06:00Z" {
		t.Fatalf("terminal run summary = %+v", terminalPayload)
	}
}

func TestScreenQueryInsights(t *testing.T) {
	s := testdb.Open(t)
	if _, err := s.Pool.Exec(t.Context(), screenSummaryFixture); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Pool.Exec(t.Context(), `
		INSERT INTO room_query_events (
			queried_at, snapshot_id, campus_id, campus_name, building_id, building_name,
			date, weekday, start_block, end_block, start_time, end_time, result_count, has_keyword
		) VALUES
		  (now() - interval '8 days', $1, 'A', '样本校区', 'B1', '测试教学楼',
		   '2026-12-07', 1, '0102', '0102', '08:00', '09:30', 9, false),
		  (now() - interval '1 day', $1, 'A', '样本校区', 'B1', '测试教学楼',
		   '2026-12-07', 1, '0102', '0102', '08:00', '09:30', 2, true),
		  (now() - interval '2 days', $1, 'A', '样本校区', 'B1', '测试教学楼',
		   '2026-12-08', 2, '0102', '0102', '08:00', '09:30', 4, false),
		  (now() - interval '1 day', $1, 'B', '另一校区', 'B1', '测试教学楼',
		   '2026-12-07', 1, '0102', '0102', '08:00', '09:30', 1, false),
		  (now() - interval '2 days', $1, 'B', '另一校区', 'B1', '测试教学楼',
		   '2026-12-08', 2, '0102', '0102', '08:00', '09:30', 1, false),
		  (now() - interval '1 day', $1, 'A', '样本校区', 'B2', '测试实验楼',
		   '2026-12-07', 1, '030405', '030405', '10:00', '12:15', 3, false),
		  (now() - interval '1 day', $1, 'A', '样本校区', NULL, NULL,
		   '2026-12-07', 1, '030405', '030405', '10:00', '12:15', 5, false)`,
		screenFixtureID); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	RegisterQueryRoutes(mux, s)

	for _, path := range []string{screenURL, screenURL + "&campus_id=A"} {
		payload, data := readScreenSummary(t,
			adminRequest(t, mux, http.MethodGet, path, "", nil, nil), http.StatusOK)
		if len(data) != 6 || payload.QueryInsights.WindowDays != 7 || payload.QueryInsights.TotalSearches != 6 {
			t.Fatalf("query insights for %s = %+v", path, payload.QueryInsights)
		}
		buildings := payload.QueryInsights.TopBuildings
		if len(buildings) != 3 ||
			buildings[0].CampusID != "A" || buildings[0].SourceBuildingID != "" ||
			buildings[0].BuildingID != encodeBuildingID("A", "B1") || buildings[0].QueryCount != 2 ||
			buildings[1].CampusID != "B" || buildings[1].BuildingID != encodeBuildingID("B", "B1") ||
			buildings[1].QueryCount != 2 ||
			buildings[2].BuildingID != encodeBuildingID("A", "B2") || buildings[2].QueryCount != 1 {
			t.Fatalf("top buildings = %+v", buildings)
		}
		ranges := payload.QueryInsights.TopTimeRanges
		if len(ranges) != 2 ||
			ranges[0].StartTime != "08:00" || ranges[0].EndTime != "09:30" || ranges[0].QueryCount != 4 ||
			ranges[1].StartTime != "10:00" || ranges[1].EndTime != "12:15" || ranges[1].QueryCount != 2 {
			t.Fatalf("top time ranges = %+v", ranges)
		}
	}
}
