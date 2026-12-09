package upstream

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type Solver interface {
	Solve(context.Context, []byte) (string, error)
}

// CommandSolver runs a fixed executable without a shell: JPEG stdin, answer stdout.
type CommandSolver struct {
	Path    string
	Timeout time.Duration
}

func (s CommandSolver) Solve(ctx context.Context, image []byte) (string, error) {
	if s.Path == "" {
		return "", &Error{Kind: OCRUnavailable, Operation: "ocr"}
	}
	ctx, cancel := context.WithTimeout(ctx, s.Timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, s.Path)
	cmd.WaitDelay = 2 * time.Second
	// Forward only OCR configuration and basic process runtime settings.
	// In particular, never give the OCR process the school or database credentials.
	cmd.Env = ocrEnvironment()
	cmd.Stdin = bytes.NewReader(image)
	out := &limitedBuffer{limit: 1024}
	cmd.Stdout = out
	cmd.Stderr = io.Discard
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 3 {
			return "", &Error{Kind: CaptchaUnreadable, Operation: "ocr"}
		}
		return "", &Error{Kind: OCRUnavailable, Operation: "ocr"}
	}
	text := strings.TrimSpace(out.String())
	if len(text) < 1 || len(text) > 16 || strings.ContainsAny(text, " \t\r\n") {
		return "", &Error{Kind: OCRUnavailable, Operation: "ocr"}
	}
	return text, nil
}

type limitedBuffer struct {
	bytes.Buffer
	limit int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if b.Len()+len(p) > b.limit {
		return 0, fmt.Errorf("output limit")
	}
	return b.Buffer.Write(p)
}

type Stats struct {
	Requests   int64 `json:"requests"`
	Retries    int64 `json:"retries"`
	Recoveries int64 `json:"recoveries"`
	WaitMillis int64 `json:"wait_ms"`
}
type Client struct {
	base                                  *url.URL
	http                                  *http.Client
	username, password                    string
	solver                                Solver
	interval                              time.Duration
	gate                                  chan struct{}
	last                                  time.Time
	loginMu                               sync.Mutex
	requests, retries, recoveries, waitNS atomic.Int64
	recoveryLimit                         int64
	now                                   func() time.Time
}
type ClientConfig struct {
	BaseURL, Username, Password string
	Interval, Timeout           time.Duration
	Solver                      Solver
	RecoveryLimit               int
}

func NewClient(cfg ClientConfig) (*Client, error) {
	u, e := url.Parse(cfg.BaseURL)
	if e != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return nil, fmt.Errorf("invalid UPSTREAM_URL")
	}
	if cfg.Interval <= 0 || cfg.Timeout <= 0 || cfg.RecoveryLimit < 0 {
		return nil, fmt.Errorf("invalid upstream request limits")
	}
	jar, _ := cookiejar.New(nil)
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.MaxConnsPerHost = 1
	tr.ResponseHeaderTimeout = cfg.Timeout
	c := &Client{base: u, http: &http.Client{Transport: tr, Jar: jar, Timeout: cfg.Timeout}, username: cfg.Username, password: cfg.Password, solver: cfg.Solver, interval: cfg.Interval, gate: make(chan struct{}, 1), recoveryLimit: int64(cfg.RecoveryLimit), now: time.Now}
	c.http.CheckRedirect = func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }
	return c, nil
}
func (c *Client) Stats() Stats {
	return Stats{c.requests.Load(), c.retries.Load(), c.recoveries.Load(), c.waitNS.Load() / int64(time.Millisecond)}
}
func wait(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

const calendarFragmentPath = "/jsxsd/framework/main_index_loadkb.jsp"

var allowed = map[string]bool{"/": true, "/verifycode.servlet": true, "/Logon.do": true, "/jsxsd/framework/jsMain.jsp": true, "/jsxsd/framework/jsMain_new.jsp": true, calendarFragmentPath: true, "/jsxsd/kbxx/jsjy_query": true, "/jsxsd/kbxx/jsjy_processAjax": true, "/jsxsd/kbxx/initJc": true, "/jsxsd/kbxx/jsjy_query2": true, "/jsxsd/kbxx/jsjy_jszyqk": true}

func (c *Client) request(ctx context.Context, method, path string, values url.Values) ([]byte, error) {
	u := c.base.ResolveReference(&url.URL{Path: path})
	body := ""
	submitLogin := method == http.MethodPost && path == "/Logon.do" && values.Get("method") == "logonLdap"
	// Login dispatch parameters belong to the URL query, as on the upstream form.
	if path == "/Logon.do" {
		q := url.Values{}
		for _, k := range []string{"method", "flag"} {
			if values.Get(k) != "" {
				q.Set(k, values.Get(k))
			}
		}
		u.RawQuery = q.Encode()
		copyValues := url.Values{}
		for k, v := range values {
			if k != "method" && k != "flag" {
				copyValues[k] = v
			}
		}
		body = copyValues.Encode()
	} else if method == http.MethodGet {
		u.RawQuery = values.Encode()
	} else {
		body = values.Encode()
	}
	for hop := 0; hop < 5; hop++ {
		loginHandoff := submitLogin && hop > 0 && method == http.MethodGet && u.Path == "/jsxsd/xk/LoginToXk"
		if u.Scheme != c.base.Scheme || u.Host != c.base.Host || (!allowed[u.Path] && !loginHandoff) || u.User != nil {
			return nil, &Error{Kind: PermissionDenied, Operation: "redirect"}
		}
		b, status, loc, err := c.single(ctx, method, u, body)
		if err != nil {
			return nil, err
		}
		if status >= 300 && status < 400 {
			next, e := url.Parse(loc)
			if e != nil || loc == "" {
				return nil, structure("redirect")
			}
			u = u.ResolveReference(next)
			if status == 301 || status == 302 || status == 303 {
				method = http.MethodGet
				body = ""
			}
			continue
		}
		if status == 401 {
			return nil, &Error{Kind: SessionExpired, Operation: path, Status: status}
		}
		if status == 403 {
			return nil, &Error{Kind: PermissionDenied, Operation: path, Status: status}
		}
		if status < 200 || status >= 300 {
			k := InvalidStructure
			if status == 429 || status >= 500 {
				k = Transport
			}
			return nil, &Error{Kind: k, Operation: path, Status: status}
		}
		return b, nil
	}
	return nil, structure("redirect_limit")
}
func (c *Client) single(ctx context.Context, method string, u *url.URL, body string) ([]byte, int, string, error) {
	select {
	case c.gate <- struct{}{}:
	case <-ctx.Done():
		return nil, 0, "", ctx.Err()
	}
	defer func() { <-c.gate }()
	started := time.Now()
	if e := wait(ctx, time.Until(c.last.Add(c.interval))); e != nil {
		return nil, 0, "", e
	}
	c.waitNS.Add(int64(time.Since(started)))
	if e := ctx.Err(); e != nil {
		return nil, 0, "", e
	}
	r, e := http.NewRequestWithContext(ctx, method, u.String(), strings.NewReader(body))
	if e != nil {
		return nil, 0, "", structure("request")
	}
	r.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
	r.Header.Set("Referer", c.base.String())
	if method == http.MethodPost {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	c.last = time.Now()
	c.requests.Add(1)
	res, e := c.http.Do(r)
	if e != nil {
		if ctx.Err() != nil {
			return nil, 0, "", ctx.Err()
		}
		return nil, 0, "", &Error{Kind: Transport, Operation: u.Path}
	}
	defer res.Body.Close()
	b, e := io.ReadAll(io.LimitReader(res.Body, 8*1024*1024+1))
	if e != nil {
		if ctx.Err() != nil {
			return nil, 0, "", ctx.Err()
		}
		return nil, 0, "", &Error{Kind: Transport, Operation: u.Path}
	}
	if len(b) > 8*1024*1024 {
		return nil, 0, "", structure("response_limit")
	}
	return b, res.StatusCode, res.Header.Get("Location"), nil
}
func (c *Client) read(ctx context.Context, method, path string, v url.Values) ([]byte, error) {
	for attempt := 0; attempt < 3; attempt++ {
		b, err := c.request(ctx, method, path, v)
		if err == nil {
			_, err = document(b)
		}
		if IsKind(err, SessionExpired) {
			if c.recoveries.Add(1) > c.recoveryLimit {
				return nil, &Error{Kind: SessionExpired, Operation: "recovery_exhausted"}
			}
			if e := c.Login(ctx); e != nil {
				return nil, e
			}
			b, err = c.request(ctx, method, path, v)
			if err == nil {
				_, err = document(b)
			}
		}
		if err == nil {
			return b, nil
		}
		if !IsKind(err, Transport) || attempt == 2 {
			return nil, err
		}
		c.retries.Add(1)
		if e := wait(ctx, time.Duration(2<<attempt)*time.Second); e != nil {
			return nil, e
		}
	}
	panic("unreachable")
}
func Encoded(username, password, scode, sxh string) (string, error) {
	code := []rune(username + "%%%" + password)
	pool := []rune(scode)
	var out strings.Builder
	for i, r := range code {
		out.WriteRune(r)
		if i >= 20 {
			continue
		}
		if i >= len(sxh) || sxh[i] < '0' || sxh[i] > '9' {
			return "", structure("login_parameters")
		}
		n := int(sxh[i] - '0')
		if n > len(pool) {
			return "", structure("login_parameters")
		}
		out.WriteString(string(pool[:n]))
		pool = pool[n:]
	}
	return out.String(), nil
}
func (c *Client) Login(ctx context.Context) error {
	c.loginMu.Lock()
	defer c.loginMu.Unlock()
	if c.username == "" || c.password == "" {
		return &Error{Kind: LoginRejected, Operation: "credentials_missing"}
	}
	if c.solver == nil {
		return &Error{Kind: OCRUnavailable, Operation: "ocr"}
	}
	for attempt := 0; attempt < 3; attempt++ {
		if _, e := c.request(ctx, "GET", "/", nil); e != nil {
			return e
		}
		image, e := c.request(ctx, "GET", "/verifycode.servlet", nil)
		if e != nil {
			return e
		}
		if len(image) < 3 || image[0] != 0xff || image[1] != 0xd8 || image[2] != 0xff {
			return structure("captcha_jpeg")
		}
		answer, e := c.solver.Solve(ctx, image)
		if IsKind(e, CaptchaUnreadable) {
			continue
		}
		if e != nil {
			return e
		}
		param, e := c.request(ctx, "POST", "/Logon.do", url.Values{"method": {"logon"}, "flag": {"sess"}})
		if e != nil {
			return e
		}
		parts := strings.Split(strings.TrimSpace(string(param)), "#")
		if len(parts) != 2 {
			return structure("login_parameters")
		}
		encoded, e := Encoded(c.username, c.password, parts[0], parts[1])
		if e != nil {
			return e
		}
		b, e := c.request(ctx, "POST", "/Logon.do", url.Values{"method": {"logonLdap"}, "userAccount": {""}, "userPassword": {""}, "RANDOMCODE": {answer}, "encoded": {encoded}})
		if e != nil {
			return e
		}
		if bytes.Contains(b, []byte("验证码错误")) {
			continue
		}
		b, e = c.request(ctx, "GET", "/jsxsd/framework/jsMain.jsp", nil)
		if e != nil {
			return e
		}
		d, e := document(b)
		if e != nil {
			return &Error{Kind: LoginRejected, Operation: "verify_login"}
		}
		src := d.Find("iframe#Frame0").AttrOr("src", "")
		if !strings.Contains(d.Text(), "教学一体化服务平台") || src != "/jsxsd/framework/jsMain_new.jsp?t1=1" {
			return &Error{Kind: LoginRejected, Operation: "verify_login"}
		}
		return nil
	}
	return &Error{Kind: LoginRejected, Operation: "captcha_exhausted"}
}
func (c *Client) Calendar(ctx context.Context) (Calendar, error) {
	for i := 0; i < 3; i++ {
		before := c.now()
		b, e := c.read(ctx, "GET", "/jsxsd/framework/jsMain_new.jsp", url.Values{"t1": {"1"}})
		parse := ParseCalendar
		var upstreamErr *Error
		if errors.As(e, &upstreamErr) && upstreamErr.Status == http.StatusNotFound {
			b, e = c.read(ctx, http.MethodPost, calendarFragmentPath, url.Values{"rq": {Date(before).Format(time.DateOnly)}})
			parse = parseCalendarFragment
		}
		if e != nil {
			return Calendar{}, e
		}
		after := c.now()
		if !Date(before).Equal(Date(after)) {
			continue
		}
		return parse(b, after)
	}
	return Calendar{}, structure("calendar_midnight")
}
func (c *Client) Term(ctx context.Context) (Term, error) {
	b, e := c.read(ctx, "GET", "/jsxsd/kbxx/jsjy_query", nil)
	if e != nil {
		return Term{}, e
	}
	return ParseTerm(b)
}
func (c *Client) Buildings(ctx context.Context, campus string) ([]Option, error) {
	b, e := c.read(ctx, "GET", "/jsxsd/kbxx/jsjy_processAjax", url.Values{"xqid": {campus}, "requestType": {"jxl"}})
	if e != nil {
		return nil, e
	}
	return ParseBuildings(b)
}
func (c *Client) InitSections(ctx context.Context, t Term) (int, error) {
	b, e := c.read(ctx, "GET", "/jsxsd/kbxx/initJc", url.Values{"xnxq": {t.ID}, "kbjcmsid": {t.Mode}})
	if e != nil {
		return 0, e
	}
	return ParseSections(b)
}
func (c *Client) Matrix(ctx context.Context, r MatrixRequest) (Matrix, error) {
	b, e := c.read(ctx, "POST", "/jsxsd/kbxx/jsjy_query2", url.Values{"typewhere": {"jszq"}, "xnxqh": {r.Term}, "xqbh": {r.Campus}, "jxlbh": {r.Building}, "jsmc_mh": {""}, "zc": {strconv.Itoa(r.Week)}, "zc2": {strconv.Itoa(r.Week)}, "xq": {"1"}, "xq2": {"7"}, "kbjcmsid": {r.Mode}})
	if e != nil {
		return Matrix{}, e
	}
	return ParseMatrix(b, r)
}
func (c *Client) Details(ctx context.Context, m Matrix, room string, b Block) ([]Detail, error) {
	data, e := c.read(ctx, "GET", "/jsxsd/kbxx/jsjy_jszyqk", DetailParams(m, room, b))
	if e != nil {
		return nil, e
	}
	return ParseDetails(data)
}

func ocrEnvironment() []string {
	var env []string
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		switch key {
		case "PATH", "HOME", "TMPDIR", "TMP", "TEMP", "LANG", "LC_ALL", "SYSTEMROOT":
			env = append(env, entry)
		default:
			if strings.HasPrefix(key, "OCR_") {
				env = append(env, entry)
			}
		}
	}
	return env
}
