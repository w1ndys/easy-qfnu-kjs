package syncer

import (
	"context"
	"fmt"
	"github.com/w1ndys/easy-qfnu-kjs/backend/internal/testdb"
	"github.com/w1ndys/easy-qfnu-kjs/backend/internal/upstream"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type fixedSolver struct{}

func (fixedSolver) Solve(context.Context, []byte) (string, error) { return "1234", nil }

// Runs the production HTTP client, parser, executor, migration and SQL repository together.
func TestHTTPToPostgres(t *testing.T) {
	s := testdb.Open(t)
	var mu sync.Mutex
	var weeks []int
	var detailWeeks []int
	school := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			http.SetCookie(w, &http.Cookie{Name: "JSESSIONID", Value: "synthetic", Path: "/"})
			fmt.Fprint(w, `<form id="loginForm"></form>`)
		case "/verifycode.servlet":
			w.Header().Set("Content-Type", "image/jpeg")
			w.Write([]byte{0xff, 0xd8, 0xff})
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
			fmt.Fprint(w, `<script>$("#li_showWeek").html("<span class=\"main_text\">第12周</span>/18周");</script>`)
		case "/jsxsd/kbxx/jsjy_query":
			fmt.Fprint(w, `<input id="xnxqh" value="2026-2027-1"><select id="kbjcmsid"><option value="mode">默认</option></select><select id="xqbh"><option value="1">曲阜</option><option value="2">其他</option></select>`)
		case "/jsxsd/kbxx/jsjy_processAjax":
			w.Header().Set("Content-Type", "text/html")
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
			r.ParseForm()
			if r.PostForm.Get("jxlbh") != "B1" || r.PostForm.Get("xqbh") != "1" {
				t.Error("matrix fetched outside the selected building")
			}
			week, _ := strconv.Atoi(r.PostForm.Get("zc"))
			if r.PostForm.Get("zc2") != strconv.Itoa(week) {
				t.Error("not single week")
			}
			mu.Lock()
			weeks = append(weeks, week)
			mu.Unlock()
			var b strings.Builder
			fmt.Fprintf(&b, `<input name="startZc" value="%d"><input name="endZc" value="%d"><input name="startJc" value=""><input name="endJc" value=""><input name="startXq" value="1"><input name="endXq" value="7"><table id="dataListHeader"><tr><td>wrong</td></tr></table><table id="dataList"><tr><td>教室</td>`, week, week)
			for i := 0; i < 7; i++ {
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
			week, _ := strconv.Atoi(q.Get("startZc"))
			mu.Lock()
			detailWeeks = append(detailWeeks, week)
			mu.Unlock()
			if q.Get("endZc") != strconv.Itoa(week) || q.Get("kcsj") != "10102" {
				t.Error("wrong detail target")
			}
			fmt.Fprint(w, `<table id="tab1"><tr><td>教室占用情况</td></tr></table><form id="Form1"><table><tr><td><table><tr><td>教室状态：</td><td></td><td>正常上课</td></tr><tr><td>教室：</td><td></td><td>教学楼101</td></tr><tr><td>课程：</td><td></td><td>Synthetic Course</td></tr><tr><td>周次：</td><td></td><td>1-5,7-16</td></tr><tr><td>任课教师：</td><td></td><td>Synthetic Teacher</td></tr></table></td></tr></table></form>`)
		default:
			t.Errorf("unexpected upstream operation: %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer school.Close()
	sv := service(s, &fakeSource{})
	sv.Config.Buildings = []string{"格物楼"}
	sv.Now = time.Now
	sv.NewSource = func() (upstream.Source, error) {
		return upstream.NewClient(upstream.ClientConfig{BaseURL: school.URL, Username: "synthetic", Password: "test", Interval: time.Millisecond, Timeout: time.Second, RecoveryLimit: 3, Solver: fixedSolver{}})
	}
	id, e := sv.Run(context.Background(), "http-integration")
	if e != nil {
		t.Fatal(e)
	}
	if active(t, s) != id || scalar(t, s, "SELECT count(*) FROM observations WHERE snapshot_id=$1", id) != 49 {
		t.Fatal("HTTP snapshot not persisted")
	}
	mu.Lock()
	defer mu.Unlock()
	if fmt.Sprint(weeks) != "[12 13 14 15 16 17 18]" || fmt.Sprint(detailWeeks) != fmt.Sprint(weeks) {
		t.Fatal(weeks, detailWeeks)
	}
	if n := scalar(t, s, "SELECT count(*) FROM cell_details d JOIN observations o ON o.id=d.observation_id WHERE o.snapshot_id=$1 AND d.fields->>'任课教师'='Synthetic Teacher'", id); n != 7 {
		t.Fatal("source fields lost", n)
	}
}
