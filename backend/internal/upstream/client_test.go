package upstream

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type solverFunc func(context.Context, []byte) (string, error)

func (f solverFunc) Solve(ctx context.Context, b []byte) (string, error) { return f(ctx, b) }
func TestClientLoginSessionAndParams(t *testing.T) {
	var mu sync.Mutex
	var starts []time.Time
	var loggedIn bool
	var recoverOnce bool
	var loginCount, detailsCount int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		starts = append(starts, time.Now())
		if r.URL.Path == "/" {
			http.SetCookie(w, &http.Cookie{Name: "JSESSIONID", Value: "synthetic-session", Path: "/"})
			fmt.Fprint(w, `<form id="loginForm"></form>`)
			return
		}
		cookie, e := r.Cookie("JSESSIONID")
		if e != nil || cookie.Value != "synthetic-session" {
			t.Error("cookie lost")
		}
		switch r.URL.Path {
		case "/verifycode.servlet":
			w.Header().Set("Content-Type", "image/jpeg")
			w.Write([]byte{0xff, 0xd8, 0xff, 1})
		case "/Logon.do":
			if r.Method != "POST" {
				t.Error("login not POST")
			}
			r.ParseForm()
			if r.URL.Query().Get("method") == "logon" {
				if r.URL.Query().Get("flag") != "sess" || len(r.PostForm) != 0 {
					t.Error("parameter query")
				}
				fmt.Fprint(w, "pool#00000000000000000000")
				return
			}
			if r.PostForm.Get("encoded") != "synthetic%%%test" || r.PostForm.Get("userAccount") != "" || r.PostForm.Get("userPassword") != "" || r.PostForm.Get("RANDOMCODE") != "1234" {
				t.Error("login payload mismatch")
			}
			loginCount++
			http.Redirect(w, r, "/jsxsd/xk/LoginToXk", http.StatusFound)
		case "/jsxsd/xk/LoginToXk":
			if r.Method != http.MethodGet {
				t.Error("login handoff must be a GET")
			}
			loggedIn = true
		case "/jsxsd/framework/jsMain.jsp":
			if !loggedIn {
				fmt.Fprint(w, `<form action="/jsxsd/xk/LoginToXkLdap"></form>`)
				return
			}
			fmt.Fprint(w, `教学一体化服务平台<iframe id="Frame0" src="/jsxsd/framework/jsMain_new.jsp?t1=1"></iframe>`)
		case "/jsxsd/framework/jsMain_new.jsp":
			if !recoverOnce {
				recoverOnce = true
				loggedIn = false
				fmt.Fprint(w, `<form action="/jsxsd/xk/LoginToXkLdap">用户登录</form>`)
				return
			}
			fmt.Fprint(w, `<div id="li_showWeek"><span>第12周</span>/18周</div>`)
		case "/jsxsd/kbxx/jsjy_query2":
			r.ParseForm()
			if r.PostForm.Get("zc") != "12" || r.PostForm.Get("zc2") != "12" || r.PostForm.Get("xqbh") != "1" || r.PostForm.Get("kbjcmsid") != "mode" || r.PostForm.Get("jszt") != "" {
				t.Error("matrix request")
			}
			fmt.Fprint(w, matrixHTML(7, "0102"))
		case "/jsxsd/kbxx/jsjy_jszyqk":
			q := r.URL.Query()
			if q.Get("startZc") != "12" || q.Get("endZc") != "12" || q.Get("kcsj") != "10102" || q.Get("startXq") != "1" || q.Get("endXq") != "7" || q.Get("kssj") != "08:00" {
				t.Error("detail context")
			}
			detailsCount++
			fmt.Fprint(w, `<table id="tab1"><tr><td>教室占用情况</td></tr></table>`)
		default:
			t.Errorf("unexpected endpoint: %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	solveCalls := 0
	solver := solverFunc(func(context.Context, []byte) (string, error) {
		solveCalls++
		if solveCalls == 1 {
			return "", &Error{Kind: CaptchaUnreadable, Operation: "ocr"}
		}
		return "1234", nil
	})
	c, e := NewClient(ClientConfig{BaseURL: server.URL, Username: "synthetic", Password: "test", Interval: 5 * time.Millisecond, Timeout: time.Second, RecoveryLimit: 3, Solver: solver})
	if e != nil {
		t.Fatal(e)
	}
	ctx := context.Background()
	if e = c.Login(ctx); e != nil {
		t.Fatal(e)
	}
	cal, e := c.Calendar(ctx)
	if e != nil || cal.Week != 12 {
		t.Fatal(cal, e)
	}
	m, e := c.Matrix(ctx, MatrixRequest{Term: "term", Mode: "mode", Campus: "1", Building: "B1", Week: 12})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = c.Details(ctx, m, "R1", m.Blocks[0]); e != nil {
		t.Fatal(e)
	}
	mu.Lock()
	defer mu.Unlock()
	if loginCount != 2 || detailsCount != 1 || solveCalls != 3 {
		t.Fatal(loginCount, detailsCount, solveCalls)
	}
	for i := 1; i < len(starts); i++ {
		if starts[i].Sub(starts[i-1]) < 4*time.Millisecond {
			t.Fatal("request spacing violated")
		}
	}
	if c.Stats().Recoveries != 1 || c.Stats().Requests != int64(len(starts)) {
		t.Fatal(c.Stats())
	}
}
func TestRedirectAndCancel(t *testing.T) {
	var escaped atomic.Bool
	external := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { escaped.Store(true) }))
	defer external.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, external.URL+"/", 302) }))
	defer server.Close()
	c, _ := NewClient(ClientConfig{BaseURL: server.URL, Interval: time.Second, Timeout: time.Second})
	if _, e := c.request(context.Background(), "GET", "/", nil); !IsKind(e, PermissionDenied) {
		t.Fatal(e)
	}
	if escaped.Load() {
		t.Fatal("followed cross origin redirect")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if _, e := c.request(ctx, "GET", "/", nil); e != context.DeadlineExceeded {
		t.Fatal(e)
	}
	if _, e := c.request(context.Background(), "GET", "/jsxsd/kbxx/jsjy_add_main", nil); !IsKind(e, PermissionDenied) {
		t.Fatal("booking endpoint allowed", e)
	}
}
func TestConcurrentGate(t *testing.T) {
	var active, max atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := active.Add(1)
		for {
			old := max.Load()
			if n <= old || max.CompareAndSwap(old, n) {
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
		active.Add(-1)
		fmt.Fprint(w, "ok")
	}))
	defer server.Close()
	c, _ := NewClient(ClientConfig{BaseURL: server.URL, Interval: time.Millisecond, Timeout: time.Second})
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Go(func() {
			_, e := c.request(context.Background(), "GET", "/", url.Values{})
			if e != nil {
				t.Error(e)
			}
		})
	}
	wg.Wait()
	if max.Load() != 1 {
		t.Fatal("parallel upstream requests")
	}
}
func TestMissingOCRAndRedaction(t *testing.T) {
	c, _ := NewClient(ClientConfig{BaseURL: "http://127.0.0.1:1", Username: "secret-user", Password: "secret-password", Interval: time.Millisecond, Timeout: time.Second})
	err := c.Login(context.Background())
	if !IsKind(err, OCRUnavailable) || strings.Contains(err.Error(), "secret") {
		t.Fatal(err)
	}
}

func TestReadRetryAndRecoveryBudget(t *testing.T) {
	var calls atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.WriteHeader(503)
			return
		}
		fmt.Fprint(w, `<div id="li_showWeek"><span>第12周</span>/18周</div>`)
	}))
	defer server.Close()
	c, _ := NewClient(ClientConfig{BaseURL: server.URL, Interval: time.Millisecond, Timeout: time.Second})
	if _, e := c.Calendar(context.Background()); e != nil {
		t.Fatal(e)
	}
	if c.Stats().Retries != 1 || calls.Load() != 2 {
		t.Fatal("transient request not retried")
	}
	denied := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<form action="/jsxsd/xk/LoginToXkLdap">用户登录</form>`)
	}))
	defer denied.Close()
	c, _ = NewClient(ClientConfig{BaseURL: denied.URL, Interval: time.Millisecond, Timeout: time.Second, RecoveryLimit: 0})
	if _, e := c.Calendar(context.Background()); !IsKind(e, SessionExpired) {
		t.Fatal("exhaustion not fatal", e)
	}
}

func TestCalendarResamplesAcrossMidnight(t *testing.T) {
	var calls atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		fmt.Fprint(w, `<div id="li_showWeek"><span>第12周</span>/18周</div>`)
	}))
	defer server.Close()
	c, _ := NewClient(ClientConfig{BaseURL: server.URL, Interval: time.Millisecond, Timeout: time.Second})
	dates := []time.Time{time.Date(2026, 12, 7, 23, 59, 59, 0, Shanghai), time.Date(2026, 12, 8, 0, 0, 1, 0, Shanghai), time.Date(2026, 12, 8, 0, 0, 2, 0, Shanghai), time.Date(2026, 12, 8, 0, 0, 3, 0, Shanghai)}
	i := 0
	c.now = func() time.Time { v := dates[i]; i++; return v }
	cal, e := c.Calendar(context.Background())
	if e != nil || calls.Load() != 2 || cal.SampleDate.Day() != 8 {
		t.Fatal("midnight sample reused", cal, e)
	}
}
