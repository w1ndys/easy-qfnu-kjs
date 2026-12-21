package api

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/w1ndys/easy-qfnu-kjs/backend/internal/testdb"
)

func TestRoomQueryEventsRecordFirstPageOnly(t *testing.T) {
	s := testdb.Open(t)
	if _, err := s.Pool.Exec(t.Context(), availableRoomsFixture); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	RegisterQueryRoutes(mux, s)
	get := func(path string, wantStatus int) {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		_, _ = readResponse(t, w, wantStatus)
	}

	get(availableRoomsURL+fixtureID+"&q=101&page=1&page_size=20", http.StatusOK)
	get(availableRoomsURL+fixtureID+"&page=2&page_size=1", http.StatusOK)
	get("/api/v1/rooms/available?snapshot_id="+fixtureID+
		"&date=2026-12-09&campus_id=A&start_block=&end_block=0304&page=1&page_size=20&q=", http.StatusOK)
	get("/api/v1/rooms/available?snapshot_id="+fixtureID+
		"&date=2026-12-06&campus_id=A&block=0102", http.StatusUnprocessableEntity)

	rows, err := s.Pool.Query(t.Context(), `
		SELECT campus_id, campus_name, building_id, building_name, date::text, weekday,
		       start_block, end_block, start_time, end_time, result_count, has_keyword
		FROM room_query_events
		ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	type event struct {
		campusID, campusName     string
		buildingID, buildingName pgtype.Text
		date                     string
		weekday                  int16
		startBlock, endBlock     string
		startTime, endTime       string
		resultCount              int64
		hasKeyword               bool
	}
	events := make([]event, 0)
	for rows.Next() {
		var item event
		if err := rows.Scan(
			&item.campusID, &item.campusName, &item.buildingID, &item.buildingName,
			&item.date, &item.weekday, &item.startBlock, &item.endBlock,
			&item.startTime, &item.endTime, &item.resultCount, &item.hasKeyword,
		); err != nil {
			t.Fatal(err)
		}
		events = append(events, item)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 {
		t.Fatalf("recorded events = %+v", events)
	}
	first, second := events[0], events[1]
	if first.campusID != "A" || first.campusName != "样本校区" ||
		!first.buildingID.Valid || first.buildingID.String != "B1" ||
		!first.buildingName.Valid || first.buildingName.String != "测试教学楼" ||
		first.date != "2026-12-07" || first.weekday != 1 ||
		first.startBlock != "0102" || first.endBlock != "0102" ||
		first.startTime != "08:00" || first.endTime != "09:30" ||
		first.resultCount != 1 || !first.hasKeyword {
		t.Fatalf("building event = %+v", first)
	}
	if second.campusID != "A" || second.campusName != "样本校区" ||
		second.buildingID.Valid || second.buildingName.Valid ||
		second.date != "2026-12-09" || second.weekday != 3 ||
		second.startBlock != "0102" || second.endBlock != "0304" ||
		second.startTime != "08:00" || second.endTime != "11:30" ||
		second.resultCount != 2 || second.hasKeyword {
		t.Fatalf("campus event = %+v", second)
	}
}
