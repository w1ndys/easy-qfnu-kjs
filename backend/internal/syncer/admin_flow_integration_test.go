package syncer

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/w1ndys/easy-qfnu-kjs/backend/internal/api"
	"github.com/w1ndys/easy-qfnu-kjs/backend/internal/testdb"
	"github.com/w1ndys/easy-qfnu-kjs/backend/internal/upstream"
	"golang.org/x/crypto/bcrypt"
)

func adminFlowSchool(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			http.SetCookie(w, &http.Cookie{Name: "JSESSIONID", Value: "synthetic", Path: "/"})
			fmt.Fprint(w, `<form id="loginForm"></form>`)
		case "/verifycode.servlet":
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write([]byte{0xff, 0xd8, 0xff})
		case "/Logon.do":
			if r.URL.Query().Get("method") == "logon" {
				fmt.Fprint(w, "pool#00000000000000000000")
			}
		case "/jsxsd/framework/jsMain.jsp":
			fmt.Fprint(w, `教学一体化服务平台<iframe id="Frame0" src="/jsxsd/framework/jsMain_new.jsp?t1=1"></iframe>`)
		case "/jsxsd/framework/jsMain_new.jsp":
			w.WriteHeader(http.StatusNotFound)
		case "/jsxsd/framework/main_index_loadkb.jsp":
			if r.Method != http.MethodPost || r.FormValue("rq") != time.Now().In(upstream.Shanghai).Format(time.DateOnly) {
				t.Error("home fragment must request the local business date")
			}
			fmt.Fprint(w, `<script>$("#li_showWeek").html("<span class=\"main_text\">第1周</span>/1周");</script>`)
		case "/jsxsd/kbxx/jsjy_query":
			fmt.Fprint(w, `<input id="xnxqh" value="2026-2027-1"><select id="kbjcmsid"><option value="mode">默认</option></select><select id="xqbh"><option value="1">曲阜</option><option value="2">其他</option></select>`)
		case "/jsxsd/kbxx/jsjy_processAjax":
			switch r.URL.Query().Get("xqid") {
			case "1":
				fmt.Fprint(w, `[{"dm":"B1","dmmc":"格物楼"}]`)
			case "2":
				fmt.Fprint(w, `[{"dm":"B2","dmmc":"另一栋楼"}]`)
			default:
				t.Error("building catalog missing upstream campus ID")
			}
		case "/jsxsd/kbxx/initJc":
			fmt.Fprint(w, `{"success":true,"mtdjs":2}`)
		case "/jsxsd/kbxx/jsjy_query2":
			if err := r.ParseForm(); err != nil {
				t.Error(err)
			}
			week, _ := strconv.Atoi(r.PostForm.Get("zc"))
			if r.PostForm.Get("jxlbh") != "B1" || r.PostForm.Get("xqbh") != "1" ||
				week != 1 || r.PostForm.Get("zc2") != "1" {
				t.Error("matrix fetched outside the selected building or week")
			}
			var b strings.Builder
			b.WriteString(`<input name="startZc" value="1"><input name="endZc" value="1"><input name="startJc" value=""><input name="endJc" value=""><input name="startXq" value="1"><input name="endXq" value="7"><table id="dataListHeader"><tr><td>wrong</td></tr></table><table id="dataList"><tr><td>教室</td>`)
			for range 7 {
				b.WriteString(`<td tdvalue="0102" tdKssj="08:00" tdJssj="09:30">01<br>02</td>`)
			}
			b.WriteString(`</tr><tr jsbh="R1"><td>教学楼101(90/0)</td><td>◆</td>`)
			for i := 1; i < 7; i++ {
				b.WriteString(`<td></td>`)
			}
			b.WriteString(`</tr></table>`)
			fmt.Fprint(w, b.String())
		case "/jsxsd/kbxx/jsjy_jszyqk":
			q := r.URL.Query()
			if q.Get("startZc") != "1" || q.Get("endZc") != "1" || q.Get("kcsj") != "10102" {
				t.Error("wrong detail target")
			}
			fmt.Fprint(w, `<table id="tab1"><tr><td>教室占用情况</td></tr></table><form id="Form1"><table><tr><td><table><tr><td>教室状态：</td><td></td><td>正常上课</td></tr><tr><td>教室：</td><td></td><td>教学楼101</td></tr><tr><td>课程：</td><td></td><td>Synthetic Course</td></tr><tr><td>周次：</td><td></td><td>1</td></tr><tr><td>任课教师：</td><td></td><td>Synthetic Teacher</td></tr></table></td></tr></table></form>`)
		default:
			t.Errorf("unexpected upstream operation: %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func adminFlowRequest(t *testing.T, mux *http.ServeMux, method, path, body string,
	headers map[string]string, cookie *http.Cookie,
) *httptest.ResponseRecorder {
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

func adminFlowResponse(t *testing.T, w *httptest.ResponseRecorder, status int) map[string]any {
	t.Helper()
	if w.Code != status || w.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("status = %d, headers = %v, body = %s", w.Code, w.Header(), w.Body)
	}
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	return body
}

func adminFlowLogin(t *testing.T, mux *http.ServeMux) (*http.Cookie, string) {
	t.Helper()
	w := adminFlowRequest(t, mux, http.MethodPost, "/api/v1/admin/session",
		`{"username":"admin","password":"secret-pass"}`, nil, nil)
	body := adminFlowResponse(t, w, http.StatusOK)
	csrf, _ := body["data"].(map[string]any)["csrf_token"].(string)
	cookies := w.Result().Cookies()
	if csrf == "" || len(cookies) != 1 {
		t.Fatalf("login response = %v, cookies = %+v", body, cookies)
	}
	return cookies[0], csrf
}

func TestAdminSyncAuthorizationFlow(t *testing.T) {
	s := testdb.Open(t)
	school := adminFlowSchool(t)
	svc := &Service{
		Store: s,
		Config: Config{
			Buildings: []string{"格物楼"}, Retention: time.Hour,
		},
		Now: time.Now,
	}
	svc.NewSource = func() (upstream.Source, error) {
		return upstream.NewClient(upstream.ClientConfig{
			BaseURL: school.URL, Username: "synthetic", Password: "test-password",
			Interval: time.Millisecond, Timeout: time.Second, RecoveryLimit: 3,
			Solver: fixedSolver{},
		})
	}

	hash, err := bcrypt.GenerateFromPassword([]byte("secret-pass"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	cfg := api.AdminConfig{
		Username: "admin", PasswordHash: string(hash), SessionSecret: strings.Repeat("s", 32),
		SyncCron: "0 3 * * *",
	}
	cfg.ValidateSync = func() error { return nil }
	cfg.StartRun = func(trigger string) (string, error) {
		return svc.StartManual(t.Context(), trigger)
	}
	mux := http.NewServeMux()
	api.RegisterQueryRoutes(mux, s, 168*time.Hour)
	api.RegisterAdminRoutes(mux, s, cfg)

	w := adminFlowRequest(t, mux, http.MethodPost, "/api/v1/admin/runs", "", nil, nil)
	body := adminFlowResponse(t, w, http.StatusUnauthorized)
	if body["error"].(map[string]any)["code"] != "unauthorized" {
		t.Fatalf("unauthenticated manual sync = %v", body)
	}
	cookie, csrf := adminFlowLogin(t, mux)
	w = adminFlowRequest(t, mux, http.MethodPost, "/api/v1/admin/runs", "", nil, cookie)
	body = adminFlowResponse(t, w, http.StatusForbidden)
	if body["error"].(map[string]any)["code"] != "forbidden" {
		t.Fatalf("manual sync without CSRF = %v", body)
	}

	w = adminFlowRequest(t, mux, http.MethodPost, "/api/v1/admin/runs", "",
		map[string]string{"X-CSRF-Token": csrf}, cookie)
	body = adminFlowResponse(t, w, http.StatusAccepted)
	runID, _ := body["data"].(map[string]any)["run_id"].(string)
	if runID == "" {
		t.Fatalf("manual sync response = %v", body)
	}

	deadline := time.Now().Add(5 * time.Second)
	state, errorCode := "running", ""
	for time.Now().Before(deadline) {
		w = adminFlowRequest(t, mux, http.MethodGet, "/api/v1/admin/runs/"+runID, "", nil, cookie)
		body = adminFlowResponse(t, w, http.StatusOK)
		run := body["data"].(map[string]any)
		state, _ = run["state"].(string)
		errorCode, _ = run["error_code"].(string)
		if state != "running" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if state != "succeeded" {
		t.Fatalf("run state = %q, error_code = %q", state, errorCode)
	}

	w = adminFlowRequest(t, mux, http.MethodGet, "/api/v1/admin/overview", "", nil, cookie)
	body = adminFlowResponse(t, w, http.StatusOK)
	overview := body["data"].(map[string]any)
	snapshot, _ := overview["snapshot"].(map[string]any)
	latest, _ := overview["latest_run"].(map[string]any)
	if snapshot == nil || latest == nil || latest["id"] != runID || latest["state"] != "succeeded" {
		t.Fatalf("overview after sync = %v", overview)
	}

	w = adminFlowRequest(t, mux, http.MethodGet, "/api/v1/context", "", nil, nil)
	body = adminFlowResponse(t, w, http.StatusOK)
	if body["data"].(map[string]any)["has_data"] != true {
		t.Fatalf("published snapshot is not publicly readable: %v", body)
	}

	w = adminFlowRequest(t, mux, http.MethodDelete, "/api/v1/admin/session", "",
		map[string]string{"X-CSRF-Token": csrf}, cookie)
	body = adminFlowResponse(t, w, http.StatusOK)
	if body["data"].(map[string]any)["logged_out"] != true {
		t.Fatalf("logout response = %v", body)
	}
	w = adminFlowRequest(t, mux, http.MethodGet, "/api/v1/admin/overview", "", nil, cookie)
	body = adminFlowResponse(t, w, http.StatusUnauthorized)
	if body["error"].(map[string]any)["code"] != "unauthorized" {
		t.Fatalf("session remained usable after logout: %v", body)
	}
}
