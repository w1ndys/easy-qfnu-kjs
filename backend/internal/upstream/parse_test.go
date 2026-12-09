package upstream

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestCalendar(t *testing.T) {
	now := time.Date(2026, 12, 8, 2, 0, 0, 0, Shanghai)
	c, e := ParseCalendar([]byte(`<div id="li_showWeek"><span>第12周</span>/18周</div>`), now)
	if e != nil || c.Week != 12 || c.TotalWeeks != 18 || c.FirstMonday.Format("2006-01-02") != "2026-09-21" || c.End().Format("2006-01-02") != "2027-01-24" {
		t.Fatalf("calendar: %+v %v", c, e)
	}
	sunday := time.Date(2026, 12, 13, 23, 59, 59, 0, Shanghai)
	s, e := NewCalendar(sunday, 12, 18)
	if e != nil || !s.FirstMonday.Equal(c.FirstMonday) {
		t.Fatal("Sunday mapping")
	}
	for _, text := range []string{"第12周/共18周", "第0周/18周", "第19周/18周", ""} {
		if _, e := ParseCalendar([]byte(`<div id="li_showWeek">`+text+`</div>`), now); e == nil {
			t.Fatalf("accepted %q", text)
		}
	}
	// UTC date is still Dec 7, but the business date is Dec 8.
	c, e = NewCalendar(time.Date(2026, 12, 7, 16, 1, 0, 0, time.UTC), 12, 18)
	if e != nil || c.SampleDate.Day() != 8 {
		t.Fatal("timezone")
	}
}
func matrixHTML(days int, code string) string {
	var b strings.Builder
	fmt.Fprintf(&b, `<input name="startZc" value="12"><input name="endZc" value="12"><input name="startJc" value=""><input name="endJc" value=""><input name="startXq" value="1"><input name="endXq" value="%d"><table id="dataListHeader"><tr><td>wrong</td></tr></table><table id="dataList"><tr><td>Room</td>`, days)
	for i := 0; i < days; i++ {
		fmt.Fprintf(&b, `<td tdvalue="%s" tdKssj="08:00" tdJssj="09:30">01<br>02</td>`, code)
	}
	b.WriteString(`</tr><tr jsbh="R1"><td>教学楼101(90/0)</td>`)
	for i := 0; i < days; i++ {
		if i == 0 {
			b.WriteString(`<td>◆Ｊ</td>`)
		} else {
			b.WriteString(`<td></td>`)
		}
	}
	b.WriteString(`</tr></table>`)
	return b.String()
}
func TestMatrix(t *testing.T) {
	req := MatrixRequest{Week: 12}
	for _, days := range []int{1, 7} {
		m, e := ParseMatrix([]byte(matrixHTML(days, "0102")), req)
		if e != nil {
			t.Fatal(e)
		}
		if len(m.Blocks) != days || len(m.Rooms) != 1 || m.Rooms[0].ID != "R1" || m.Rooms[0].Cells[0].State != "compound" {
			t.Fatalf("bad matrix %+v", m)
		}
		b := m.Blocks[0]
		v := DetailParams(m, "R1", b)
		if v.Get("kcsj") != "10102" || v.Get("startZc") != "12" || v.Get("endXq") != fmt.Sprint(days) || v.Get("kssj") != "08:00" {
			t.Fatal(v)
		}
	}
	for _, html := range []string{strings.Replace(matrixHTML(1, "0102"), `jsbh="R1"`, `id="R1"`, 1), strings.Replace(matrixHTML(1, "0102"), `<td>◆Ｊ</td>`, "", 1), strings.Replace(matrixHTML(1, "0102"), `value="12"`, `value="17"`, 1), matrixHTML(1, "0303")} {
		if _, e := ParseMatrix([]byte(html), req); e == nil {
			t.Fatal("accepted broken matrix")
		}
	}
	for raw, want := range map[string]string{"": "free", "◆": "teaching", "Ｊ": "borrowed", "Ｘ": "locked", "Κ": "exam", "Ｇ": "fixed_change", "Ｌ": "temporary_change", "M": "cross_mode", "◆Ｊ": "compound", "J": "unknown", "空闲": "unknown", "?": "unknown"} {
		if got := Classify(raw); got != want {
			t.Fatalf("%q: %s", raw, got)
		}
	}
}
func TestDetails(t *testing.T) {
	title := `<table id="tab1"><tr><td>教室占用情况</td></tr></table>`
	fields := func(course string) string {
		return `<table><tr><td>教室状态：</td><td></td><td>正常上课</td></tr><tr><td>教室：</td><td></td><td>教学楼101</td></tr><tr><td>课程：</td><td></td><td>` + course + `</td></tr><tr><td>周次：</td><td></td><td>1-5,7-16</td></tr><tr><td>时间标志：</td><td></td><td>单双周</td></tr><tr><td>申 请 人：</td><td></td><td>Synthetic Person</td></tr></table>`
	}
	html := title + `<form><table><tr><td>` + fields("A") + `</td></tr><tr><td>` + fields("B") + `</td></tr></table></form>`
	records, e := ParseDetails([]byte(html))
	if e != nil || len(records) != 2 || records[1]["课程"] != "B" || records[0]["周次"] != "1-5,7-16" {
		t.Fatalf("records %+v %v", records, e)
	}
	if records[0]["申请人"] != "Synthetic Person" {
		t.Fatal("source fields were lost")
	}
	records, e = ParseDetails([]byte(title))
	if e != nil || len(records) != 0 {
		t.Fatal("valid empty detail")
	}
	for _, broken := range []string{"", `<table id="tab1">error</table>`, title + `<table><tr><td>课程：</td><td></td><td>A</td></tr></table>`} {
		if _, e := ParseDetails([]byte(broken)); e == nil {
			t.Fatal("broken detail accepted")
		}
	}
	for _, parse := range []func([]byte) error{func(b []byte) error { _, e := ParseDetails(b); return e }, func(b []byte) error { _, e := ParseMatrix(b, MatrixRequest{}); return e }, func(b []byte) error { _, e := ParseBuildings(b); return e }} {
		if !IsKind(parse([]byte(`<form action="/jsxsd/xk/LoginToXkLdap">用户登录</form>`)), SessionExpired) {
			t.Fatal("200 login accepted")
		}
	}
}
func TestTermCatalog(t *testing.T) {
	html := `<input id="xnxqh" value="2026-2027-1"><select id="kbjcmsid"><option value="mode">默认</option></select><select id="xqbh"><option value="">请选择</option><option value="1">曲阜</option><option value="west">西区</option></select>`
	term, e := ParseTerm([]byte(html))
	if e != nil || term.Mode != "mode" || len(term.Campuses) != 2 {
		t.Fatal(term, e)
	}
	rows, e := ParseBuildings([]byte(`[{"dm":"B1","dmmc":"教学楼"}]`))
	if e != nil || len(rows) != 1 {
		t.Fatal(rows, e)
	}
	n, e := ParseSections([]byte(`{"mtdjs":12,"success":true}`))
	if e != nil || n != 12 {
		t.Fatal(n, e)
	}
}
func TestEncoded(t *testing.T) {
	s, e := Encoded("ab", "cd", strings.Repeat("x", 30), strings.Repeat("1", 20))
	if e != nil || s != "axbx%x%x%xcxdx" {
		t.Fatal(s, e)
	}
	if _, e := Encoded("a", "b", "", "11111"); e == nil {
		t.Fatal("pool underflow accepted")
	}
}

func TestDetailGroupsInOneTableAndMalformedRows(t *testing.T) {
	title := `<table id="tab1"><tr><td>教室占用情况</td></tr></table>`
	fields := `<tr><td>教室状态：</td><td></td><td>正常上课</td></tr><tr><td>教室：</td><td></td><td>教学楼101</td></tr>`
	records, e := ParseDetails([]byte(title + `<table>` + fields + fields + `</table>`))
	if e != nil || len(records) != 2 {
		t.Fatal(records, e)
	}
	examFields := `<tr><td>考 试（类型）：</td><td></td><td>期末</td></tr><tr><td>监 考 人：</td><td></td><td>Test</td></tr>`
	records, e = ParseDetails([]byte(title + `<table>` + fields + examFields + `</table>`))
	if e != nil || len(records) != 1 || records[0]["监考人"] != "Test" || records[0]["考试（类型）"] != "期末" {
		t.Fatalf("exam fields: %v, %v", records, e)
	}
	for _, row := range []string{`<tr><td>课程：</td><td>Missing spacer</td></tr>`, `<tr><td>未知新字段：</td><td></td><td>value</td></tr>`} {
		if _, e = ParseDetails([]byte(title + `<table>` + row + `</table>`)); e == nil {
			t.Fatal("malformed field became empty details")
		}
	}
}
