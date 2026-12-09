package upstream

import (
	"bytes"
	"encoding/json"
	"github.com/PuerkitoBio/goquery"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

func document(body []byte) (*goquery.Document, error) {
	d, err := goquery.NewDocumentFromReader(bytes.NewReader(body))
	if err != nil {
		return nil, structure("html")
	}
	if d.Find(`form[action*="LoginToXkLdap"], form#loginForm`).Length() > 0 || strings.Contains(d.Text(), "非法访问") {
		return nil, &Error{Kind: SessionExpired, Operation: "page"}
	}
	return d, nil
}

var weekRE = regexp.MustCompile(`^第\s*(\d+)\s*周\s*/\s*(\d+)\s*周$`)
var weekFragmentRE = regexp.MustCompile(`\$\(\s*"#li_showWeek"\s*\)\s*\.html\(\s*("(?:[^"\\]|\\.)*")\s*\)`)

func ParseCalendar(body []byte, now time.Time) (Calendar, error) {
	d, err := document(body)
	if err != nil {
		return Calendar{}, err
	}
	return parseWeekText(d.Find("#li_showWeek").Text(), now)
}

func parseCalendarFragment(body []byte, now time.Time) (Calendar, error) {
	if _, err := document(body); err != nil {
		return Calendar{}, err
	}
	assignments := weekFragmentRE.FindAllSubmatch(body, 2)
	if len(assignments) != 1 {
		return Calendar{}, structure("calendar_fragment")
	}
	markup, err := strconv.Unquote(string(assignments[0][1]))
	if err != nil {
		return Calendar{}, structure("calendar_fragment")
	}
	d, err := document([]byte(markup))
	if err != nil {
		return Calendar{}, err
	}
	return parseWeekText(d.Text(), now)
}

func parseWeekText(text string, now time.Time) (Calendar, error) {
	m := weekRE.FindStringSubmatch(strings.TrimSpace(text))
	if m == nil {
		return Calendar{}, structure("calendar")
	}
	w, _ := strconv.Atoi(m[1])
	total, _ := strconv.Atoi(m[2])
	return NewCalendar(now, w, total)
}
func ParseTerm(body []byte) (Term, error) {
	d, err := document(body)
	if err != nil {
		return Term{}, err
	}
	t := Term{ID: strings.TrimSpace(d.Find("input#xnxqh").AttrOr("value", ""))}
	mode := d.Find("select#kbjcmsid option[selected]")
	if mode.Length() == 0 {
		mode = d.Find("select#kbjcmsid option").First()
	}
	t.Mode = mode.AttrOr("value", "")
	d.Find("select#xqbh option").Each(func(_ int, s *goquery.Selection) {
		if id := s.AttrOr("value", ""); id != "" {
			t.Campuses = append(t.Campuses, Option{id, strings.TrimSpace(s.Text())})
		}
	})
	seen := map[string]bool{}
	for _, c := range t.Campuses {
		if seen[c.ID] || c.Name == "" {
			return Term{}, structure("term")
		}
		seen[c.ID] = true
	}
	if t.ID == "" || t.Mode == "" || len(t.Campuses) == 0 {
		return Term{}, structure("term")
	}
	return t, nil
}
func ParseBuildings(body []byte) ([]Option, error) {
	if _, err := document(body); err != nil {
		return nil, err
	}
	var rows []struct {
		ID   string `json:"dm"`
		Name string `json:"dmmc"`
	}
	if json.Unmarshal(body, &rows) != nil || rows == nil {
		return nil, structure("buildings")
	}
	result := make([]Option, 0, len(rows))
	seen := map[string]bool{}
	for _, r := range rows {
		if r.ID == "" || r.Name == "" || seen[r.ID] {
			return nil, structure("buildings")
		}
		seen[r.ID] = true
		result = append(result, Option{r.ID, r.Name})
	}
	return result, nil
}
func ParseSections(body []byte) (int, error) {
	if _, err := document(body); err != nil {
		return 0, err
	}
	var r struct {
		Count   int  `json:"mtdjs"`
		Success bool `json:"success"`
	}
	if json.Unmarshal(body, &r) != nil || !r.Success || r.Count < 1 || r.Count > 99 {
		return 0, structure("sections")
	}
	return r.Count, nil
}
func validTime(s string) bool { _, err := time.Parse("15:04", s); return err == nil && len(s) == 5 }
func blockCode(code string) ([]int, bool) {
	if len(code) == 0 || len(code)%2 != 0 {
		return nil, false
	}
	var sections []int
	for i := 0; i < len(code); i += 2 {
		n, e := strconv.Atoi(code[i : i+2])
		if e != nil || n < 1 || (len(sections) > 0 && n != sections[len(sections)-1]+1) {
			return nil, false
		}
		sections = append(sections, n)
	}
	return sections, true
}
func ParseMatrix(body []byte, req MatrixRequest) (Matrix, error) {
	d, err := document(body)
	if err != nil {
		return Matrix{}, err
	}
	m := Matrix{Request: req, Bounds: map[string]string{}}
	table := d.Find("table#dataList")
	if table.Length() != 1 {
		return m, structure("matrix")
	}
	for _, key := range []string{"startZc", "endZc", "startJc", "endJc", "startXq", "endXq"} {
		s := d.Find(`input[name="` + key + `"]`)
		if s.Length() == 0 {
			s = d.Find("input#" + key)
		}
		if s.Length() != 1 {
			return m, structure("matrix_bounds")
		}
		m.Bounds[key] = s.AttrOr("value", "")
	}
	if m.Bounds["startZc"] != strconv.Itoa(req.Week) || m.Bounds["endZc"] != strconv.Itoa(req.Week) {
		return m, structure("matrix_week")
	}
	startDay, e1 := strconv.Atoi(m.Bounds["startXq"])
	endDay, e2 := strconv.Atoi(m.Bounds["endXq"])
	if e1 != nil || e2 != nil || startDay < 1 || endDay > 7 || startDay > endDay {
		return m, structure("matrix_days")
	}
	headers := table.Find("tr").FilterFunction(func(_ int, s *goquery.Selection) bool { return s.ChildrenFiltered("td[tdvalue]").Length() > 0 })
	if headers.Length() != 1 {
		return m, structure("matrix_header")
	}
	cols := headers.ChildrenFiltered("td[tdvalue]")
	days := endDay - startDay + 1
	if cols.Length() == 0 || cols.Length()%days != 0 {
		return m, structure("matrix_header")
	}
	perDay := cols.Length() / days
	var parseErr error
	cols.Each(func(i int, s *goquery.Selection) {
		code := s.AttrOr("tdvalue", "")
		sections, ok := blockCode(code)
		start, end := s.AttrOr("tdkssj", ""), s.AttrOr("tdjssj", "")
		if !ok || !validTime(start) || !validTime(end) || start >= end {
			parseErr = structure("matrix_block")
			return
		}
		m.Blocks = append(m.Blocks, Block{startDay + i/perDay, code, sections, start, end})
	})
	if parseErr != nil {
		return m, parseErr
	}
	seenBlocks := map[string]bool{}
	for _, b := range m.Blocks {
		key := strconv.Itoa(b.Weekday) + ":" + b.Code
		if seenBlocks[key] {
			return m, structure("matrix_block")
		}
		seenBlocks[key] = true
	}
	seen := map[string]bool{}
	table.Find("tr[jsbh]").Each(func(_ int, s *goquery.Selection) {
		id := strings.TrimSpace(s.AttrOr("jsbh", ""))
		tds := s.ChildrenFiltered("td")
		if id == "" || seen[id] || tds.Length() != len(m.Blocks)+1 {
			parseErr = structure("matrix_room")
			return
		}
		seen[id] = true
		room := Room{ID: id, Name: strings.TrimSpace(tds.First().Text())}
		if room.Name == "" {
			parseErr = structure("matrix_room")
			return
		}
		tds.Slice(1, tds.Length()).Each(func(_ int, td *goquery.Selection) {
			raw := strings.TrimSpace(td.Text())
			room.Cells = append(room.Cells, Cell{raw, Classify(raw)})
		})
		m.Rooms = append(m.Rooms, room)
	})
	if parseErr != nil {
		return m, parseErr
	}
	// No real zero-room matrix structure has been verified; fail rather than silently erase rooms.
	if len(m.Rooms) == 0 {
		return m, structure("matrix_empty_unverified")
	}
	return m, nil
}

// ParseDetails keeps structured source fields; public projection is a later API concern.
// Tables can contain one or more field groups, each beginning with 教室状态.
func ParseDetails(body []byte) ([]Detail, error) {
	d, err := document(body)
	if err != nil {
		return nil, err
	}
	if d.Find("table#tab1").Length() != 1 || !strings.Contains(d.Find("table#tab1").Text(), "教室占用情况") {
		return nil, structure("details")
	}
	records := make([]Detail, 0)
	var parseErr error
	d.Find("table").Each(func(_ int, table *goquery.Selection) {
		if table.Find("table").Length() > 0 {
			return
		}
		fields := Detail{}
		flush := func() {
			if len(fields) == 0 {
				return
			}
			if fields["教室状态"] == "" || fields["教室"] == "" {
				parseErr = structure("details_fields")
				return
			}
			records = append(records, fields)
			fields = Detail{}
		}
		table.Find("tr").Each(func(_ int, row *goquery.Selection) {
			tds := row.ChildrenFiltered("td")
			if tds.Length() == 0 {
				return
			}
			rawLabel := strings.Join(strings.Fields(tds.Eq(0).Text()), "")
			label := strings.TrimRight(rawLabel, "：:")
			switch label {
			case "教室状态", "教室", "时间", "节次", "周次", "时间标志", "备注", "申请人", "课程", "任课教师", "监考人":
			default:
				// Different types of occupancy use different labels. Keep extra
				// labelled fields only in a structurally valid detail record.
				if label == "" || label == rawLabel {
					return
				}
			}
			if tds.Length() != 3 || strings.TrimSpace(tds.Eq(1).Text()) != "" {
				parseErr = structure("details_columns")
				return
			}
			if label == "教室状态" && len(fields) > 0 {
				flush()
			}
			if _, exists := fields[label]; exists {
				parseErr = structure("details_duplicate")
				return
			}
			fields[label] = strings.TrimSpace(tds.Eq(2).Text())
		})
		flush()
	})
	if parseErr != nil {
		return nil, parseErr
	}
	return records, nil
}
func DetailParams(m Matrix, room string, b Block) url.Values {
	v := url.Values{"xnxqh": {m.Request.Term}, "jsbh": {room}, "kcsj": {strconv.Itoa(b.Weekday) + b.Code}, "xq": {strconv.Itoa(b.Weekday)}, "typewhere": {"jszq"}, "kbjcmsid": {m.Request.Mode}, "kssj": {b.Start}, "jssj": {b.End}, "jszt": {""}, "type": {"add"}}
	for k, val := range m.Bounds {
		v.Set(k, val)
	}
	return v
}
