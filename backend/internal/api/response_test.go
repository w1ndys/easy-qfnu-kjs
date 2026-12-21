package api

import (
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

var requestIDPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

// Strip the generated ID so tests can compare the entire remaining JSON object.
func readResponse(t *testing.T, w *httptest.ResponseRecorder, status int) (map[string]any, string) {
	t.Helper()
	if w.Code != status || w.Result().Header.Get("Content-Type") != "application/json" {
		t.Fatalf("status = %d, headers = %v, body = %s", w.Code, w.Header(), w.Body)
	}
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	meta, _ := body["meta"].(map[string]any)
	id, _ := meta["request_id"].(string)
	if !requestIDPattern.MatchString(id) {
		t.Fatalf("invalid request_id in %v", body)
	}
	delete(meta, "request_id")
	return body, id
}

func TestWriteData(t *testing.T) {
	const snapshot = "43fc527f-2550-48da-9e28-214e7618b4f4"
	w := httptest.NewRecorder()
	WriteData(w, snapshot, Page[string]{Items: []string{"101"}, Page: 1, PageSize: 20, Total: 1})
	got, firstID := readResponse(t, w, 200)
	want := map[string]any{
		"data": map[string]any{"items": []any{"101"}, "page": 1.0, "page_size": 20.0, "total": 1.0},
		"meta": map[string]any{"snapshot_id": snapshot},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("paginated response = %v", got)
	}

	w = httptest.NewRecorder()
	WriteData(w, "", map[string]bool{"has_data": false})
	got, secondID := readResponse(t, w, 200)
	want = map[string]any{"data": map[string]any{"has_data": false}, "meta": map[string]any{}}
	if !reflect.DeepEqual(got, want) || firstID == secondID {
		t.Fatalf("no data response = %v, request IDs = %q, %q", got, firstID, secondID)
	}
}

func TestWriteError(t *testing.T) {
	for _, tc := range []struct {
		code   ErrorCode
		status int
		want   string
	}{
		{InvalidArgument, 400, "invalid_argument"},
		{NotFound, 404, "not_found"},
		{NoPublishedData, 409, "no_published_data"},
		{SnapshotExpired, 410, "snapshot_expired"},
		{DateOutOfCoverage, 422, "date_out_of_coverage"},
		{InvalidBlock, 422, "invalid_block"},
		{RunNotFound, 404, "run_not_found"},
		{SyncConfigIncomplete, 422, "sync_config_incomplete"},
		{SyncInProgress, 409, "sync_in_progress"},
		{RunNotActive, 409, "run_not_active"},
		{InvalidConfig, 422, "invalid_config"},
		{InvalidCredentials, 401, "invalid_credentials"},
		{Unauthorized, 401, "unauthorized"},
		{Forbidden, 403, "forbidden"},
		{RateLimited, 429, "rate_limited"},
		{StorageUnavailable, 503, "storage_unavailable"},
		{"private database error", 500, "internal_error"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			w := httptest.NewRecorder()
			WriteError(w, tc.code)
			body, _ := readResponse(t, w, tc.status)
			problem, _ := body["error"].(map[string]any)
			message, _ := problem["message"].(string)
			if len(body) != 2 || len(body["meta"].(map[string]any)) != 0 || len(problem) != 2 ||
				problem["code"] != tc.want || message == "" || strings.Contains(message, "private") {
				t.Fatalf("unexpected error response: %v", body)
			}
		})
	}
}

func TestWriteDataEncodingFailure(t *testing.T) {
	w := httptest.NewRecorder()
	WriteData(w, "unpublished", make(chan int))
	body, _ := readResponse(t, w, 500)
	if body["error"].(map[string]any)["code"] != "internal_error" ||
		strings.Contains(w.Body.String(), "chan int") || strings.Contains(w.Body.String(), "unpublished") {
		t.Fatalf("unexpected encoding error response: %v", body)
	}
}
