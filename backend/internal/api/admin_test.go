package api

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/w1ndys/easy-qfnu-kjs/backend/internal/config"
	"github.com/w1ndys/easy-qfnu-kjs/backend/internal/runtimeconfig"
	"github.com/w1ndys/easy-qfnu-kjs/backend/internal/store"
	"github.com/w1ndys/easy-qfnu-kjs/backend/internal/testdb"
	"golang.org/x/crypto/bcrypt"
)

func adminTestConfig(t *testing.T) AdminConfig {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte("secret-pass"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	return AdminConfig{
		Username: "admin", PasswordHash: string(hash), SessionSecret: strings.Repeat("s", 32),
		SyncCron: "0 3 * * *",
	}
}

func adminRequest(t *testing.T, mux *http.ServeMux, method, path, body string, headers map[string]string, cookie *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	request := httptest.NewRequest(method, path, reader)
	request.Host = "admin.local"
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	request.Header.Set("Origin", "http://admin.local")
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	if cookie != nil {
		request.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, request)
	return w
}

func adminLogin(t *testing.T, mux *http.ServeMux) (*http.Cookie, string) {
	t.Helper()
	w := adminRequest(t, mux, http.MethodPost, "/api/v1/admin/session",
		`{"username":"admin","password":"secret-pass"}`, nil, nil)
	body, _ := readResponse(t, w, http.StatusOK)
	data := body["data"].(map[string]any)
	csrf, _ := data["csrf_token"].(string)
	if csrf == "" || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("login response = %v headers = %v", body, w.Header())
	}
	cookies := w.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != adminCookieName || !cookies[0].HttpOnly ||
		cookies[0].SameSite != http.SameSiteLaxMode || cookies[0].Secure {
		t.Fatalf("login cookie = %+v", cookies)
	}
	return cookies[0], csrf
}

func TestAdminLoginSessionLogout(t *testing.T) {
	s := testdb.Open(t)
	mux := http.NewServeMux()
	RegisterAdminRoutes(mux, s, adminTestConfig(t))

	assertErrorCode := func(w *httptest.ResponseRecorder, status int, code ErrorCode) {
		t.Helper()
		body, _ := readResponse(t, w, status)
		if body["error"].(map[string]any)["code"] != string(code) {
			t.Fatalf("error = %v, want %s", body, code)
		}
	}
	assertErrorCode(adminRequest(t, mux, http.MethodGet, "/api/v1/admin/overview", "", nil, nil), http.StatusUnauthorized, Unauthorized)
	assertErrorCode(adminRequest(t, mux, http.MethodGet, "/api/v1/admin/session", "", nil, nil), http.StatusUnauthorized, Unauthorized)
	wrong := adminRequest(t, mux, http.MethodPost, "/api/v1/admin/session",
		`{"username":"admin","password":"wrong"}`, nil, nil)
	assertErrorCode(wrong, http.StatusUnauthorized, InvalidCredentials)
	if len(wrong.Result().Cookies()) != 0 {
		t.Fatal("failed login set a cookie")
	}
	assertErrorCode(adminRequest(t, mux, http.MethodPost, "/api/v1/admin/session",
		`{"username":"admin","password":"secret-pass"}`, map[string]string{"Origin": "http://evil.example"}, nil), http.StatusForbidden, Forbidden)

	cookie, csrf := adminLogin(t, mux)
	w := adminRequest(t, mux, http.MethodGet, "/api/v1/admin/session", "", nil, cookie)
	body, _ := readResponse(t, w, http.StatusOK)
	data := body["data"].(map[string]any)
	if data["csrf_token"] != csrf {
		t.Fatalf("session csrf = %v, want %q", data, csrf)
	}
	assertErrorCode(adminRequest(t, mux, http.MethodDelete, "/api/v1/admin/session", "", nil, cookie), http.StatusForbidden, Forbidden)
	assertErrorCode(adminRequest(t, mux, http.MethodDelete, "/api/v1/admin/session", "",
		map[string]string{"X-CSRF-Token": "wrong"}, cookie), http.StatusForbidden, Forbidden)
	w = adminRequest(t, mux, http.MethodDelete, "/api/v1/admin/session", "",
		map[string]string{"X-CSRF-Token": csrf}, cookie)
	body, _ = readResponse(t, w, http.StatusOK)
	if body["data"].(map[string]any)["logged_out"] != true {
		t.Fatalf("logout response = %v", body)
	}
	cleared := w.Result().Cookies()
	if len(cleared) != 1 || cleared[0].MaxAge >= 0 {
		t.Fatalf("logout cookie = %+v", cleared)
	}
	assertErrorCode(adminRequest(t, mux, http.MethodGet, "/api/v1/admin/session", "", nil, cookie), http.StatusUnauthorized, Unauthorized)
}

func TestAdminSessionExpiryAndFingerprint(t *testing.T) {
	s := testdb.Open(t)
	cfg := adminTestConfig(t)
	mux := http.NewServeMux()
	RegisterAdminRoutes(mux, s, cfg)
	cookie, _ := adminLogin(t, mux)
	if _, err := s.Pool.Exec(t.Context(), `UPDATE admin_sessions SET expires_at = now() - interval '1 second'`); err != nil {
		t.Fatal(err)
	}
	w := adminRequest(t, mux, http.MethodGet, "/api/v1/admin/session", "", nil, cookie)
	if body, _ := readResponse(t, w, http.StatusUnauthorized); body["error"].(map[string]any)["code"] != string(Unauthorized) {
		t.Fatalf("expired session response = %v", body)
	}

	cookie, _ = adminLogin(t, mux)
	changed := cfg
	hash, _ := bcrypt.GenerateFromPassword([]byte("another-pass"), bcrypt.MinCost)
	changed.PasswordHash = string(hash)
	changedMux := http.NewServeMux()
	RegisterAdminRoutes(changedMux, s, changed)
	w = adminRequest(t, changedMux, http.MethodGet, "/api/v1/admin/session", "", nil, cookie)
	if body, _ := readResponse(t, w, http.StatusUnauthorized); body["error"].(map[string]any)["code"] != string(Unauthorized) {
		t.Fatalf("changed fingerprint response = %v", body)
	}
}

func TestAdminSecureCookie(t *testing.T) {
	s := testdb.Open(t)
	cfg := adminTestConfig(t)
	cfg.CookieSecure = true
	mux := http.NewServeMux()
	RegisterAdminRoutes(mux, s, cfg)
	w := adminRequest(t, mux, http.MethodPost, "/api/v1/admin/session",
		`{"username":"admin","password":"secret-pass"}`, nil, nil)
	_, _ = readResponse(t, w, http.StatusOK)
	cookies := w.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].Secure {
		t.Fatalf("secure cookie = %+v", cookies)
	}
}

func TestAdminHTTPSOriginAndSecureCookie(t *testing.T) {
	s := testdb.Open(t)
	cfg := adminTestConfig(t)
	cfg.CookieSecure = true
	cfg.TrustedProxies = []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}
	mux := http.NewServeMux()
	RegisterAdminRoutes(mux, s, cfg)

	request := func(remote, proto, origin string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/session",
			strings.NewReader(`{"username":"admin","password":"secret-pass"}`))
		req.Host = "admin.local"
		req.RemoteAddr = remote
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", origin)
		if proto != "" {
			req.Header.Set("X-Forwarded-Proto", proto)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		return w
	}

	w := request("10.0.0.2:4321", "https", "https://admin.local")
	_, _ = readResponse(t, w, http.StatusOK)
	cookies := w.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].Secure {
		t.Fatalf("secure cookie = %+v", cookies)
	}
	assertErrorCode := func(w *httptest.ResponseRecorder) {
		t.Helper()
		body, _ := readResponse(t, w, http.StatusForbidden)
		if body["error"].(map[string]any)["code"] != string(Forbidden) {
			t.Fatalf("origin rejection = %v", body)
		}
	}
	assertErrorCode(request("10.0.0.2:4321", "https", "http://admin.local"))
	assertErrorCode(request("10.0.0.2:4321", "https", "https://evil.example"))
	assertErrorCode(request("203.0.113.9:4321", "https", "https://admin.local"))
}

func TestAdminLoginThrottle(t *testing.T) {
	s := testdb.Open(t)
	mux := http.NewServeMux()
	RegisterAdminRoutes(mux, s, adminTestConfig(t))
	for range 5 {
		w := adminRequest(t, mux, http.MethodPost, "/api/v1/admin/session",
			`{"username":"admin","password":"wrong"}`, nil, nil)
		_, _ = readResponse(t, w, http.StatusUnauthorized)
	}
	w := adminRequest(t, mux, http.MethodPost, "/api/v1/admin/session",
		`{"username":"admin","password":"wrong"}`,
		map[string]string{"X-Forwarded-For": "198.51.100.9"}, nil)
	body, _ := readResponse(t, w, http.StatusTooManyRequests)
	retry, err := time.ParseDuration(w.Header().Get("Retry-After") + "s")
	if err != nil || retry <= 0 || body["error"].(map[string]any)["code"] != string(RateLimited) {
		t.Fatalf("throttle response = %v, Retry-After = %q", body, w.Header().Get("Retry-After"))
	}
}

func TestAdminOverview(t *testing.T) {
	s := testdb.Open(t)
	cfg := adminTestConfig(t)
	mux := http.NewServeMux()
	RegisterAdminRoutes(mux, s, cfg)
	cookie, _ := adminLogin(t, mux)

	w := adminRequest(t, mux, http.MethodGet, "/api/v1/admin/overview", "", nil, cookie)
	body, _ := readResponse(t, w, http.StatusOK)
	data := body["data"].(map[string]any)
	if data["snapshot"] != nil || data["latest_run"] != nil || data["sync_enabled"] != false {
		t.Fatalf("empty overview = %v", data)
	}
	if _, err := s.Pool.Exec(t.Context(), availableRoomsFixture); err != nil {
		t.Fatal(err)
	}
	w = adminRequest(t, mux, http.MethodGet, "/api/v1/admin/overview", "", nil, cookie)
	body, _ = readResponse(t, w, http.StatusOK)
	data = body["data"].(map[string]any)
	snapshot := data["snapshot"].(map[string]any)
	run := data["latest_run"].(map[string]any)
	if snapshot["id"] != fixtureID || snapshot["term"] != "2026-2027-1" ||
		snapshot["coverage_start"] != "2026-12-07" || snapshot["coverage_end"] != "2026-12-13" ||
		run["id"] != fixtureID || run["state"] != "succeeded" {
		t.Fatalf("overview = %v", data)
	}
	text := w.Body.String()
	for _, secret := range []string{cfg.PasswordHash, cfg.SessionSecret, cookie.Value} {
		if strings.Contains(text, secret) {
			t.Fatal("admin overview exposed a secret")
		}
	}
	scheduled := http.NewServeMux()
	cfg.SyncEnabled = true
	RegisterAdminRoutes(scheduled, s, cfg)
	w = adminRequest(t, scheduled, http.MethodGet, "/api/v1/admin/overview", "", nil, cookie)
	body, _ = readResponse(t, w, http.StatusOK)
	if next, _ := body["data"].(map[string]any)["next_sync_at"].(string); next == "" {
		t.Fatal("scheduled overview missing next_sync_at")
	} else if _, err := time.Parse(time.RFC3339, next); err != nil {
		t.Fatalf("next_sync_at = %q: %v", next, err)
	}
}

func TestAdminRunsAndErrors(t *testing.T) {
	s := testdb.Open(t)
	mux := http.NewServeMux()
	RegisterAdminRoutes(mux, s, adminTestConfig(t))
	assertErrorCode := func(w *httptest.ResponseRecorder, status int, code ErrorCode) {
		t.Helper()
		body, _ := readResponse(t, w, status)
		if body["error"].(map[string]any)["code"] != string(code) {
			t.Fatalf("error = %v, want %s", body, code)
		}
	}
	assertErrorCode(adminRequest(t, mux, http.MethodGet, "/api/v1/admin/runs", "", nil, nil), http.StatusUnauthorized, Unauthorized)
	assertErrorCode(adminRequest(t, mux, http.MethodGet, "/api/v1/admin/runs/11111111-1111-4111-8111-111111111111", "", nil, nil), http.StatusUnauthorized, Unauthorized)
	assertErrorCode(adminRequest(t, mux, http.MethodGet, "/api/v1/admin/runs/11111111-1111-4111-8111-111111111111/errors", "", nil, nil), http.StatusUnauthorized, Unauthorized)

	const run1 = "11111111-1111-4111-8111-111111111111"
	const run2 = "22222222-2222-4222-8222-222222222222"
	const run3 = "33333333-3333-4333-8333-333333333333"
	if _, err := s.Pool.Exec(t.Context(), `
		INSERT INTO sync_runs (id, trigger, state, phase, started_at, finished_at, scope, term,
		                       matrices_total, matrices_done, details_total, details_done, details_failed, error_code)
		VALUES
		  ($1, 'cli', 'succeeded', 'published', now() - interval '3 hours', now() - interval '2 hours',
		   '{"buildings":["格物楼"],"allow_partial":true}', '2026-2027-1', 12, 12, 100, 98, 0, NULL),
		  ($2, 'cron', 'failed', 'matrices', now() - interval '2 hours', now() - interval '1 hour',
		   '{}', NULL, 12, 5, 0, 0, 0, 'upstream:matrix'),
		  ($3, 'cli', 'running', 'details', now() - interval '1 hour', NULL,
		   '{"allow_partial":false}', NULL, 12, 12, 100, 20, 2, NULL)`, run1, run2, run3); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Pool.Exec(t.Context(), `
		INSERT INTO sync_errors (run_id, phase, campus_id, building_id, week, observation_id, code)
		VALUES
		  ($1, 'matrices', 'A', 'B1', 3, NULL, 'upstream:matrix'),
		  ($1, 'details', NULL, NULL, NULL, 12345, 'details_parse'),
		  ($1, 'details', 'A', 'B2', 4, 67890, 'details_timeout')`, run2); err != nil {
		t.Fatal(err)
	}
	cookie, _ := adminLogin(t, mux)

	w := adminRequest(t, mux, http.MethodGet, "/api/v1/admin/runs?page_size=2", "", nil, cookie)
	body, _ := readResponse(t, w, http.StatusOK)
	data := body["data"].(map[string]any)
	items := data["items"].([]any)
	if len(items) != 2 || data["page"] != 1.0 || data["page_size"] != 2.0 || data["total"] != 3.0 {
		t.Fatalf("runs page = %v", data)
	}
	first := items[0].(map[string]any)
	second := items[1].(map[string]any)
	if first["id"] != run3 || first["state"] != "running" || first["phase"] != "details" ||
		first["finished_at"] != nil || first["details_failed"] != 2.0 ||
		second["id"] != run2 || second["error_code"] != "upstream:matrix" {
		t.Fatalf("runs order/fields = %v", items)
	}
	w = adminRequest(t, mux, http.MethodGet, "/api/v1/admin/runs?page=2&page_size=2", "", nil, cookie)
	body, _ = readResponse(t, w, http.StatusOK)
	items = body["data"].(map[string]any)["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["id"] != run1 {
		t.Fatalf("runs second page = %v", items)
	}
	assertErrorCode(adminRequest(t, mux, http.MethodGet, "/api/v1/admin/runs?page=0", "", nil, cookie), http.StatusBadRequest, InvalidArgument)
	assertErrorCode(adminRequest(t, mux, http.MethodGet, "/api/v1/admin/runs?page_size=101", "", nil, cookie), http.StatusBadRequest, InvalidArgument)

	w = adminRequest(t, mux, http.MethodGet, "/api/v1/admin/runs/"+run1, "", nil, cookie)
	body, _ = readResponse(t, w, http.StatusOK)
	detail := body["data"].(map[string]any)
	buildings := detail["buildings"].([]any)
	if detail["id"] != run1 || detail["term"] != "2026-2027-1" || len(buildings) != 1 ||
		buildings[0] != "格物楼" || detail["allow_partial"] != true || detail["cancel_requested"] != false {
		t.Fatalf("run detail = %v", detail)
	}
	assertErrorCode(adminRequest(t, mux, http.MethodGet, "/api/v1/admin/runs/44444444-4444-4444-8444-444444444444", "", nil, cookie), http.StatusNotFound, RunNotFound)
	assertErrorCode(adminRequest(t, mux, http.MethodGet, "/api/v1/admin/runs/not-a-uuid", "", nil, cookie), http.StatusBadRequest, InvalidArgument)

	w = adminRequest(t, mux, http.MethodGet, "/api/v1/admin/runs/"+run2+"/errors?page_size=2", "", nil, cookie)
	body, _ = readResponse(t, w, http.StatusOK)
	errorPage := body["data"].(map[string]any)
	errorItems := errorPage["items"].([]any)
	if len(errorItems) != 2 || errorPage["total"] != 3.0 {
		t.Fatalf("run errors page = %v", errorPage)
	}
	firstError := errorItems[0].(map[string]any)
	secondError := errorItems[1].(map[string]any)
	if firstError["phase"] != "matrices" || firstError["campus_id"] != "A" || firstError["week"] != 3.0 ||
		firstError["code"] != "upstream:matrix" || secondError["campus_id"] != nil ||
		secondError["observation_id"] != 12345.0 {
		t.Fatalf("run error fields = %v", errorItems)
	}
	w = adminRequest(t, mux, http.MethodGet, "/api/v1/admin/runs/"+run2+"/errors?page=2&page_size=2", "", nil, cookie)
	body, _ = readResponse(t, w, http.StatusOK)
	if items := body["data"].(map[string]any)["items"].([]any); len(items) != 1 || items[0].(map[string]any)["code"] != "details_timeout" {
		t.Fatalf("run errors second page = %v", items)
	}
	assertErrorCode(adminRequest(t, mux, http.MethodGet, "/api/v1/admin/runs/"+run2+"/errors?page=0", "", nil, cookie), http.StatusBadRequest, InvalidArgument)
	assertErrorCode(adminRequest(t, mux, http.MethodGet, "/api/v1/admin/runs/44444444-4444-4444-8444-444444444444/errors", "", nil, cookie), http.StatusNotFound, RunNotFound)
}

func TestAdminConfigReadUpdateAndValidation(t *testing.T) {
	s := testdb.Open(t)
	assertErrorCode := func(w *httptest.ResponseRecorder, status int, code ErrorCode) {
		t.Helper()
		body, _ := readResponse(t, w, status)
		if body["error"].(map[string]any)["code"] != string(code) {
			t.Fatalf("error = %v, want %s", body, code)
		}
	}
	rt := &runtimeconfig.Service{
		Store: s,
		Base: config.Config{
			OCRBaseURL: "http://127.0.0.1:8000", Buildings: []string{"格物楼"},
			Cron: "0 3 * * *", Interval: time.Second,
			Username: "fixture-user", Password: "fixture-credential-secret",
		},
	}
	cfg := adminTestConfig(t)
	cfg.RuntimeConfig = rt
	updatedCount := 0
	var updated runtimeconfig.View
	cfg.OnConfigUpdated = func(view runtimeconfig.View) {
		updatedCount++
		updated = view
	}
	mux := http.NewServeMux()
	RegisterAdminRoutes(mux, s, cfg)

	assertErrorCode(adminRequest(t, mux, http.MethodGet, "/api/v1/admin/config", "", nil, nil),
		http.StatusUnauthorized, Unauthorized)
	cookie, csrf := adminLogin(t, mux)

	w := adminRequest(t, mux, http.MethodGet, "/api/v1/admin/config", "", nil, cookie)
	body, _ := readResponse(t, w, http.StatusOK)
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("config response is cacheable")
	}
	data := body["data"].(map[string]any)
	settings := data["settings"].(map[string]any)
	sources := data["sources"].(map[string]any)
	if data["valid"] != true || data["credentials_configured"] != true ||
		settings["ocr_base_url"] != "http://127.0.0.1:8000" ||
		sources["sync_cron"] != "default" || len(data["issues"].([]any)) != 0 {
		t.Fatalf("initial config = %v", data)
	}

	withoutCSRF := adminRequest(t, mux, http.MethodPatch, "/api/v1/admin/config",
		`{"upstream_interval":"2s"}`, nil, cookie)
	assertErrorCode(withoutCSRF, http.StatusForbidden, Forbidden)

	w = adminRequest(t, mux, http.MethodPatch, "/api/v1/admin/config", `{
		"ocr_base_url":"http://127.0.0.1:9000",
		"sync_buildings":[" 格物楼 ","格物楼","致知楼"],
		"sync_enabled":true,
		"sync_cron":"0 4 * * *",
		"upstream_interval":"2s"
	}`, map[string]string{"X-CSRF-Token": csrf}, cookie)
	body, _ = readResponse(t, w, http.StatusOK)
	data = body["data"].(map[string]any)
	settings = data["settings"].(map[string]any)
	sources = data["sources"].(map[string]any)
	if settings["ocr_base_url"] != "http://127.0.0.1:9000" ||
		settings["sync_enabled"] != true || settings["sync_cron"] != "0 4 * * *" ||
		settings["upstream_interval"] != "2s" || len(settings["sync_buildings"].([]any)) != 2 ||
		sources["ocr_base_url"] != "webui" || sources["sync_cron"] != "webui" {
		t.Fatalf("updated config = %v", data)
	}
	if updatedCount != 1 || !updated.Valid || updated.Settings.SyncCron != "0 4 * * *" {
		t.Fatalf("updated callback count = %d view = %+v", updatedCount, updated)
	}

	w = adminRequest(t, mux, http.MethodPatch, "/api/v1/admin/config", `{
		"ocr_base_url":"http://127.0.0.1:9000?token=private-value",
		"sync_cron":"not a cron",
		"upstream_interval":"0s"
	}`, map[string]string{"X-CSRF-Token": csrf}, cookie)
	body, _ = readResponse(t, w, http.StatusUnprocessableEntity)
	problem := body["error"].(map[string]any)
	issues, _ := problem["issues"].([]any)
	if problem["code"] != "invalid_config" || problem["message"] != "配置校验失败" || len(issues) != 3 {
		t.Fatalf("invalid config response = %v", body)
	}
	fields := make(map[string]bool)
	for _, raw := range issues {
		issue := raw.(map[string]any)
		fields[issue["field"].(string)] = true
	}
	for _, field := range []string{"ocr_base_url", "sync_cron", "upstream_interval"} {
		if !fields[field] {
			t.Fatalf("issues = %v, missing %s", issues, field)
		}
	}
	if strings.Contains(w.Body.String(), "private-value") || updatedCount != 1 {
		t.Fatalf("invalid update leaked input or applied: %s, callbacks = %d", w.Body.String(), updatedCount)
	}

	w = adminRequest(t, mux, http.MethodGet, "/api/v1/admin/config", "", nil, cookie)
	body, _ = readResponse(t, w, http.StatusOK)
	text := w.Body.String()
	for _, secret := range []string{cfg.PasswordHash, cfg.SessionSecret, cookie.Value, "fixture-credential-secret"} {
		if strings.Contains(text, secret) {
			t.Fatal("config response exposed a secret")
		}
	}
	data = body["data"].(map[string]any)
	settings = data["settings"].(map[string]any)
	if settings["ocr_base_url"] != "http://127.0.0.1:9000" ||
		settings["sync_cron"] != "0 4 * * *" || settings["upstream_interval"] != "2s" {
		t.Fatalf("persisted config = %v", data)
	}

	w = adminRequest(t, mux, http.MethodGet, "/api/v1/admin/overview", "", nil, cookie)
	body, _ = readResponse(t, w, http.StatusOK)
	data = body["data"].(map[string]any)
	if data["sync_enabled"] != true || data["next_sync_at"] == "" {
		t.Fatalf("overview did not use runtime config = %v", data)
	}
}

func TestAdminManualRunAndCancel(t *testing.T) {
	s := testdb.Open(t)
	cfg := adminTestConfig(t)
	const runID = "55555555-5555-4555-8555-555555555555"
	var startErr error
	var trigger string
	cfg.ValidateSync = func() error { return nil }
	cfg.StartRun = func(value string) (string, error) {
		trigger = value
		if startErr != nil {
			return "", startErr
		}
		return runID, nil
	}
	mux := http.NewServeMux()
	RegisterAdminRoutes(mux, s, cfg)
	assertErrorCode := func(w *httptest.ResponseRecorder, status int, code ErrorCode) {
		t.Helper()
		body, _ := readResponse(t, w, status)
		if body["error"].(map[string]any)["code"] != string(code) {
			t.Fatalf("error = %v, want %s", body, code)
		}
	}
	assertErrorCode(adminRequest(t, mux, http.MethodPost, "/api/v1/admin/runs", "", nil, nil), http.StatusUnauthorized, Unauthorized)
	cookie, csrf := adminLogin(t, mux)
	assertErrorCode(adminRequest(t, mux, http.MethodPost, "/api/v1/admin/runs", "", nil, cookie), http.StatusForbidden, Forbidden)
	assertErrorCode(adminRequest(t, mux, http.MethodPost, "/api/v1/admin/runs", "",
		map[string]string{"X-CSRF-Token": "wrong"}, cookie), http.StatusForbidden, Forbidden)

	w := adminRequest(t, mux, http.MethodPost, "/api/v1/admin/runs", "",
		map[string]string{"X-CSRF-Token": csrf}, cookie)
	body, _ := readResponse(t, w, http.StatusAccepted)
	if body["data"].(map[string]any)["run_id"] != runID || trigger != "manual" || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("manual run response = %v trigger = %q", body, trigger)
	}

	startErr = store.ErrBusy
	assertErrorCode(adminRequest(t, mux, http.MethodPost, "/api/v1/admin/runs", "",
		map[string]string{"X-CSRF-Token": csrf}, cookie), http.StatusConflict, SyncInProgress)
	startErr = nil
	cfg.ValidateSync = func() error { return errors.New("missing config") }
	cfgMux := http.NewServeMux()
	RegisterAdminRoutes(cfgMux, s, cfg)
	assertErrorCode(adminRequest(t, cfgMux, http.MethodPost, "/api/v1/admin/runs", "",
		map[string]string{"X-CSRF-Token": csrf}, cookie), http.StatusUnprocessableEntity, SyncConfigIncomplete)

	if _, err := s.Pool.Exec(t.Context(), `
		INSERT INTO sync_runs (id, trigger, state, phase, scope) VALUES ($1, 'manual', 'running', 'login', '{}')`, runID); err != nil {
		t.Fatal(err)
	}
	cancelURL := "/api/v1/admin/runs/" + runID + "/cancel"
	assertErrorCode(adminRequest(t, mux, http.MethodPost, cancelURL, "", nil, cookie), http.StatusForbidden, Forbidden)
	w = adminRequest(t, mux, http.MethodPost, cancelURL, "",
		map[string]string{"X-CSRF-Token": csrf}, cookie)
	body, _ = readResponse(t, w, http.StatusAccepted)
	cancelled := body["data"].(map[string]any)
	if cancelled["run_id"] != runID || cancelled["state"] != "running" || cancelled["cancel_requested"] != true {
		t.Fatalf("cancel response = %v", cancelled)
	}
	var requested bool
	if err := s.Pool.QueryRow(t.Context(), `SELECT cancel_requested FROM sync_runs WHERE id = $1`, runID).Scan(&requested); err != nil || !requested {
		t.Fatalf("cancel not persisted: %v, %v", requested, err)
	}
	w = adminRequest(t, mux, http.MethodPost, cancelURL, "",
		map[string]string{"X-CSRF-Token": csrf}, cookie)
	_, _ = readResponse(t, w, http.StatusAccepted)
	if _, err := s.Pool.Exec(t.Context(), `UPDATE sync_runs SET state='cancelled', finished_at=now() WHERE id=$1`, runID); err != nil {
		t.Fatal(err)
	}
	assertErrorCode(adminRequest(t, mux, http.MethodPost, cancelURL, "",
		map[string]string{"X-CSRF-Token": csrf}, cookie), http.StatusConflict, RunNotActive)
	assertErrorCode(adminRequest(t, mux, http.MethodPost, "/api/v1/admin/runs/66666666-6666-4666-8666-666666666666/cancel", "",
		map[string]string{"X-CSRF-Token": csrf}, cookie), http.StatusNotFound, RunNotFound)
	assertErrorCode(adminRequest(t, mux, http.MethodPost, "/api/v1/admin/runs/not-a-uuid/cancel", "",
		map[string]string{"X-CSRF-Token": csrf}, cookie), http.StatusBadRequest, InvalidArgument)
}
