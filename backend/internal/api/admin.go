package api

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/robfig/cron/v3"
	"github.com/w1ndys/easy-qfnu-kjs/backend/internal/runtimeconfig"
	"github.com/w1ndys/easy-qfnu-kjs/backend/internal/store"
	"golang.org/x/crypto/bcrypt"
)

const (
	adminCookieName   = "kjs_admin_session"
	adminSessionTTL   = 12 * time.Hour
	adminLoginPerMin  = 5
	adminLoginBurst   = 5
	adminMaxBodyBytes = 64 << 10
	adminCSRFDomain   = "admin-csrf\x00"
	adminFingerDomain = "admin-fingerprint\x00"
)

type AdminConfig struct {
	Username        string
	PasswordHash    string
	SessionSecret   string
	CookieSecure    bool
	TrustedProxies  []netip.Prefix
	SyncEnabled     bool
	SyncCron        string
	StartRun        func(trigger string) (string, error)
	ValidateSync    func() error
	RuntimeConfig   *runtimeconfig.Service
	OnConfigUpdated func(view runtimeconfig.View)
}

type adminHandler struct {
	store        *store.Store
	cfg          AdminConfig
	loginLimiter *PublicRateLimiter
}

type adminAuth struct {
	session store.AdminSession
	token   string
}

func RegisterAdminRoutes(mux *http.ServeMux, s *store.Store, cfg AdminConfig) {
	h := &adminHandler{
		store: s,
		cfg:   cfg,
		loginLimiter: NewPublicRateLimiter(PublicRateLimitConfig{
			PerMinute:      adminLoginPerMin,
			Burst:          adminLoginBurst,
			TrustedProxies: cfg.TrustedProxies,
		}),
	}
	mux.HandleFunc("POST /api/v1/admin/session", h.login)
	mux.HandleFunc("GET /api/v1/admin/session", h.session)
	mux.HandleFunc("DELETE /api/v1/admin/session", h.logout)
	mux.HandleFunc("GET /api/v1/admin/overview", h.overview)
	mux.HandleFunc("GET /api/v1/admin/runs", h.runs)
	mux.HandleFunc("POST /api/v1/admin/runs", h.startRun)
	mux.HandleFunc("GET /api/v1/admin/runs/{id}", h.runDetail)
	mux.HandleFunc("GET /api/v1/admin/runs/{id}/errors", h.runErrors)
	mux.HandleFunc("POST /api/v1/admin/runs/{id}/cancel", h.cancelRun)
	mux.HandleFunc("GET /api/v1/admin/config", h.getConfig)
	mux.HandleFunc("PATCH /api/v1/admin/config", h.updateConfig)
}

func (h *adminHandler) configured() bool {
	return h.cfg.Username != "" && h.cfg.PasswordHash != "" && h.cfg.SessionSecret != ""
}

func (h *adminHandler) login(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !h.sameOrigin(r) {
		WriteError(w, Forbidden)
		return
	}
	if allowed, wait := h.loginLimiter.allow(h.loginLimiter.clientKey(r)); !allowed {
		writeRateLimited(w, wait)
		return
	}
	var input struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !decodeAdminJSON(w, r, &input) {
		return
	}
	if input.Username == "" || input.Password == "" || len([]byte(input.Password)) > 72 {
		WriteError(w, InvalidCredentials)
		return
	}
	usernameOK := subtle.ConstantTimeCompare([]byte(input.Username), []byte(h.cfg.Username)) == 1
	passwordOK := bcrypt.CompareHashAndPassword([]byte(h.cfg.PasswordHash), []byte(input.Password)) == nil
	if !h.configured() || !usernameOK || !passwordOK {
		WriteError(w, InvalidCredentials)
		return
	}
	token, err := randomToken()
	if err != nil {
		WriteError(w, InternalError)
		return
	}
	csrf := h.csrfToken(token)
	expiresAt := time.Now().Add(adminSessionTTL)
	ctx, cancel := context.WithTimeout(r.Context(), queryTimeout)
	defer cancel()
	if err := h.store.CreateAdminSession(ctx, hashToken(token), hashToken(csrf), h.fingerprint(), expiresAt); err != nil {
		WriteError(w, queryErrorCode(err))
		return
	}
	h.setCookie(w, token, expiresAt)
	WriteData(w, "", struct {
		ExpiresAt string `json:"expires_at"`
		CSRFToken string `json:"csrf_token"`
	}{expiresAt.UTC().Format(time.RFC3339), csrf})
}

func (h *adminHandler) session(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	auth, ok, err := h.authenticate(r)
	if err != nil {
		WriteError(w, queryErrorCode(err))
		return
	}
	if !ok {
		WriteError(w, Unauthorized)
		return
	}
	WriteData(w, "", struct {
		ExpiresAt string `json:"expires_at"`
		CSRFToken string `json:"csrf_token"`
	}{auth.session.ExpiresAt.UTC().Format(time.RFC3339), h.csrfToken(auth.token)})
}

func (h *adminHandler) logout(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !h.sameOrigin(r) {
		WriteError(w, Forbidden)
		return
	}
	auth, ok, err := h.authenticate(r)
	if err != nil {
		WriteError(w, queryErrorCode(err))
		return
	}
	if !ok {
		h.clearCookie(w)
		WriteError(w, Unauthorized)
		return
	}
	if !h.validCSRF(r, auth) {
		WriteError(w, Forbidden)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), queryTimeout)
	defer cancel()
	if err := h.store.DeleteAdminSession(ctx, auth.session.TokenHash); err != nil {
		WriteError(w, queryErrorCode(err))
		return
	}
	h.clearCookie(w)
	WriteData(w, "", struct {
		LoggedOut bool `json:"logged_out"`
	}{LoggedOut: true})
}

type adminSnapshotResponse struct {
	ID              string `json:"id"`
	Term            string `json:"term"`
	CoverageStart   string `json:"coverage_start"`
	CoverageEnd     string `json:"coverage_end"`
	PublishedAt     string `json:"published_at"`
	DetailsComplete bool   `json:"details_complete"`
}

type adminRunResponse struct {
	ID            string  `json:"id"`
	Trigger       string  `json:"trigger"`
	State         string  `json:"state"`
	Phase         string  `json:"phase"`
	StartedAt     string  `json:"started_at"`
	FinishedAt    *string `json:"finished_at"`
	MatricesTotal int     `json:"matrices_total"`
	MatricesDone  int     `json:"matrices_done"`
	DetailsTotal  int64   `json:"details_total"`
	DetailsDone   int64   `json:"details_done"`
	DetailsFailed int64   `json:"details_failed"`
	ErrorCode     *string `json:"error_code"`
}

type adminRunDetailResponse struct {
	adminRunResponse
	Term            *string  `json:"term"`
	Buildings       []string `json:"buildings"`
	AllowPartial    bool     `json:"allow_partial"`
	CancelRequested bool     `json:"cancel_requested"`
}

type adminRunErrorResponse struct {
	ID            int64   `json:"id"`
	Phase         string  `json:"phase"`
	CampusID      *string `json:"campus_id"`
	BuildingID    *string `json:"building_id"`
	Week          *int    `json:"week"`
	ObservationID *int64  `json:"observation_id"`
	Code          string  `json:"code"`
	CreatedAt     string  `json:"created_at"`
}

func adminRunView(run store.AdminRun) adminRunResponse {
	var finished *string
	if run.FinishedAt != nil {
		formatted := run.FinishedAt.UTC().Format(time.RFC3339)
		finished = &formatted
	}
	return adminRunResponse{
		ID: run.ID, Trigger: run.Trigger, State: run.State, Phase: run.Phase,
		StartedAt: run.StartedAt.UTC().Format(time.RFC3339), FinishedAt: finished,
		MatricesTotal: run.MatricesTotal, MatricesDone: run.MatricesDone,
		DetailsTotal: run.DetailsTotal, DetailsDone: run.DetailsDone,
		DetailsFailed: run.DetailsFailed, ErrorCode: run.ErrorCode,
	}
}

func (h *adminHandler) overview(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	_, ok, err := h.authenticate(r)
	if err != nil {
		WriteError(w, queryErrorCode(err))
		return
	}
	if !ok {
		WriteError(w, Unauthorized)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), queryTimeout)
	defer cancel()
	overview, err := h.store.ReadAdminOverview(ctx)
	if err != nil {
		WriteError(w, queryErrorCode(err))
		return
	}
	syncEnabled, syncCron := h.cfg.SyncEnabled, h.cfg.SyncCron
	if h.cfg.RuntimeConfig != nil {
		view, err := h.cfg.RuntimeConfig.Read(ctx)
		if err != nil {
			WriteError(w, queryErrorCode(err))
			return
		}
		syncEnabled, syncCron = view.Settings.SyncEnabled, view.Settings.SyncCron
	}
	var snapshot *adminSnapshotResponse
	if overview.Snapshot != nil {
		snapshot = &adminSnapshotResponse{
			ID: overview.Snapshot.ID, Term: overview.Snapshot.Term,
			CoverageStart: overview.Snapshot.CoverageStart, CoverageEnd: overview.Snapshot.CoverageEnd,
			PublishedAt:     overview.Snapshot.PublishedAt.UTC().Format(time.RFC3339),
			DetailsComplete: overview.Snapshot.DetailsComplete,
		}
	}
	var run *adminRunResponse
	if overview.LatestRun != nil {
		value := adminRunView(*overview.LatestRun)
		run = &value
	}
	nextSync := ""
	if syncEnabled {
		if schedule, err := cron.ParseStandard(syncCron); err == nil {
			nextSync = schedule.Next(time.Now()).UTC().Format(time.RFC3339)
		}
	}
	WriteData(w, "", struct {
		Snapshot    *adminSnapshotResponse `json:"snapshot"`
		LatestRun   *adminRunResponse      `json:"latest_run"`
		SyncEnabled bool                   `json:"sync_enabled"`
		NextSyncAt  string                 `json:"next_sync_at,omitempty"`
	}{snapshot, run, syncEnabled, nextSync})
}

func (h *adminHandler) getConfig(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if _, ok, err := h.authenticate(r); err != nil {
		WriteError(w, queryErrorCode(err))
		return
	} else if !ok {
		WriteError(w, Unauthorized)
		return
	}
	if h.cfg.RuntimeConfig == nil {
		WriteError(w, InternalError)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), queryTimeout)
	defer cancel()
	view, err := h.cfg.RuntimeConfig.Read(ctx)
	if err != nil {
		WriteError(w, queryErrorCode(err))
		return
	}
	WriteData(w, "", view)
}

func (h *adminHandler) updateConfig(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !h.sameOrigin(r) {
		WriteError(w, Forbidden)
		return
	}
	auth, ok, err := h.authenticate(r)
	if err != nil {
		WriteError(w, queryErrorCode(err))
		return
	}
	if !ok {
		WriteError(w, Unauthorized)
		return
	}
	if !h.validCSRF(r, auth) {
		WriteError(w, Forbidden)
		return
	}
	if h.cfg.RuntimeConfig == nil {
		WriteError(w, InternalError)
		return
	}
	var patch runtimeconfig.Patch
	if !decodeAdminJSON(w, r, &patch) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), queryTimeout)
	defer cancel()
	view, err := h.cfg.RuntimeConfig.Update(ctx, patch)
	if err != nil {
		var invalid runtimeconfig.ValidationError
		if errors.As(err, &invalid) {
			writeInvalidConfig(w, newRequestID(), invalid.Issues)
			return
		}
		WriteError(w, queryErrorCode(err))
		return
	}
	if h.cfg.OnConfigUpdated != nil {
		h.cfg.OnConfigUpdated(view)
	}
	WriteData(w, "", view)
}

func (h *adminHandler) runs(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if _, ok, err := h.authenticate(r); err != nil {
		WriteError(w, queryErrorCode(err))
		return
	} else if !ok {
		WriteError(w, Unauthorized)
		return
	}
	page, pageSize, ok := parseAdminPage(r.URL.RawQuery)
	if !ok {
		WriteError(w, InvalidArgument)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), queryTimeout)
	defer cancel()
	result, err := h.store.ListAdminRuns(ctx, page, pageSize)
	if err != nil {
		WriteError(w, queryErrorCode(err))
		return
	}
	items := make([]adminRunResponse, 0, len(result.Items))
	for _, run := range result.Items {
		items = append(items, adminRunView(run))
	}
	WriteData(w, "", Page[adminRunResponse]{Items: items, Page: page, PageSize: pageSize, Total: result.Total})
}

func (h *adminHandler) runDetail(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if _, ok, err := h.authenticate(r); err != nil {
		WriteError(w, queryErrorCode(err))
		return
	} else if !ok {
		WriteError(w, Unauthorized)
		return
	}
	id := r.PathValue("id")
	if !snapshotIDPattern.MatchString(id) {
		WriteError(w, InvalidArgument)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), queryTimeout)
	defer cancel()
	detail, err := h.store.ReadAdminRun(ctx, id)
	if errors.Is(err, store.ErrAdminRunNotFound) {
		WriteError(w, RunNotFound)
		return
	}
	if err != nil {
		WriteError(w, queryErrorCode(err))
		return
	}
	WriteData(w, "", adminRunDetailResponse{
		adminRunResponse: adminRunView(detail.AdminRun),
		Term:             detail.Term, Buildings: detail.Buildings,
		AllowPartial: detail.AllowPartial, CancelRequested: detail.CancelRequested,
	})
}

func (h *adminHandler) runErrors(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if _, ok, err := h.authenticate(r); err != nil {
		WriteError(w, queryErrorCode(err))
		return
	} else if !ok {
		WriteError(w, Unauthorized)
		return
	}
	id := r.PathValue("id")
	if !snapshotIDPattern.MatchString(id) {
		WriteError(w, InvalidArgument)
		return
	}
	page, pageSize, ok := parseAdminPage(r.URL.RawQuery)
	if !ok {
		WriteError(w, InvalidArgument)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), queryTimeout)
	defer cancel()
	result, err := h.store.ListAdminRunErrors(ctx, id, page, pageSize)
	if errors.Is(err, store.ErrAdminRunNotFound) {
		WriteError(w, RunNotFound)
		return
	}
	if err != nil {
		WriteError(w, queryErrorCode(err))
		return
	}
	items := make([]adminRunErrorResponse, 0, len(result.Items))
	for _, item := range result.Items {
		items = append(items, adminRunErrorResponse{
			ID: item.ID, Phase: item.Phase, CampusID: item.CampusID, BuildingID: item.BuildingID,
			Week: item.Week, ObservationID: item.ObservationID, Code: item.Code,
			CreatedAt: item.CreatedAt.UTC().Format(time.RFC3339),
		})
	}
	WriteData(w, "", Page[adminRunErrorResponse]{Items: items, Page: page, PageSize: pageSize, Total: result.Total})
}

func (h *adminHandler) startRun(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !h.sameOrigin(r) {
		WriteError(w, Forbidden)
		return
	}
	auth, ok, err := h.authenticate(r)
	if err != nil {
		WriteError(w, queryErrorCode(err))
		return
	}
	if !ok {
		WriteError(w, Unauthorized)
		return
	}
	if !h.validCSRF(r, auth) {
		WriteError(w, Forbidden)
		return
	}
	if h.cfg.StartRun == nil {
		WriteError(w, InternalError)
		return
	}
	if h.cfg.ValidateSync != nil {
		if err := h.cfg.ValidateSync(); err != nil {
			WriteError(w, SyncConfigIncomplete)
			return
		}
	}
	id, err := h.cfg.StartRun("manual")
	if errors.Is(err, store.ErrBusy) {
		WriteError(w, SyncInProgress)
		return
	}
	if err != nil {
		WriteError(w, queryErrorCode(err))
		return
	}
	writeData(w, http.StatusAccepted, "", struct {
		RunID string `json:"run_id"`
	}{RunID: id})
}

func (h *adminHandler) cancelRun(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !h.sameOrigin(r) {
		WriteError(w, Forbidden)
		return
	}
	auth, ok, err := h.authenticate(r)
	if err != nil {
		WriteError(w, queryErrorCode(err))
		return
	}
	if !ok {
		WriteError(w, Unauthorized)
		return
	}
	if !h.validCSRF(r, auth) {
		WriteError(w, Forbidden)
		return
	}
	id := r.PathValue("id")
	if !snapshotIDPattern.MatchString(id) {
		WriteError(w, InvalidArgument)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), queryTimeout)
	defer cancel()
	err = h.store.Cancel(ctx, id)
	switch {
	case err == nil:
		writeData(w, http.StatusAccepted, "", struct {
			RunID           string `json:"run_id"`
			State           string `json:"state"`
			CancelRequested bool   `json:"cancel_requested"`
		}{RunID: id, State: "running", CancelRequested: true})
	case errors.Is(err, store.ErrFinished):
		WriteError(w, RunNotActive)
	case errors.Is(err, pgx.ErrNoRows):
		WriteError(w, RunNotFound)
	default:
		WriteError(w, queryErrorCode(err))
	}
}

func (h *adminHandler) validCSRF(r *http.Request, auth adminAuth) bool {
	token := r.Header.Get("X-CSRF-Token")
	return token != "" && subtle.ConstantTimeCompare([]byte(hashToken(token)), []byte(auth.session.CSRFHash)) == 1
}

func parseAdminPage(raw string) (int, int, bool) {
	if len(raw) > 1024 {
		return 0, 0, false
	}
	page, pageSize := 1, 20
	if raw == "" {
		return page, pageSize, true
	}
	args, err := url.ParseQuery(raw)
	if err != nil {
		return 0, 0, false
	}
	for key, values := range args {
		if len(values) != 1 {
			return 0, 0, false
		}
		switch key {
		case "page", "page_size":
		default:
			return 0, 0, false
		}
	}
	if args.Has("page") {
		value, err := strconv.Atoi(args.Get("page"))
		if err != nil || value < 1 {
			return 0, 0, false
		}
		page = value
	}
	if args.Has("page_size") {
		value, err := strconv.Atoi(args.Get("page_size"))
		if err != nil || value < 1 || value > 100 {
			return 0, 0, false
		}
		pageSize = value
	}
	return page, pageSize, true
}

func (h *adminHandler) authenticate(r *http.Request) (adminAuth, bool, error) {
	cookie, err := r.Cookie(adminCookieName)
	if err != nil || cookie.Value == "" {
		return adminAuth{}, false, nil
	}
	ctx, cancel := context.WithTimeout(r.Context(), queryTimeout)
	defer cancel()
	session, err := h.store.GetAdminSession(ctx, hashToken(cookie.Value), time.Now())
	if errors.Is(err, store.ErrAdminSessionNotFound) {
		return adminAuth{}, false, nil
	}
	if err != nil {
		return adminAuth{}, false, err
	}
	if subtle.ConstantTimeCompare([]byte(session.Fingerprint), []byte(h.fingerprint())) != 1 {
		_ = h.store.DeleteAdminSession(ctx, session.TokenHash)
		return adminAuth{}, false, nil
	}
	return adminAuth{session: session, token: cookie.Value}, true, nil
}

func (h *adminHandler) setCookie(w http.ResponseWriter, token string, expiresAt time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name: adminCookieName, Value: token, Path: "/", Expires: expiresAt.UTC(),
		MaxAge: int(adminSessionTTL.Seconds()), HttpOnly: true, Secure: h.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
}

func (h *adminHandler) clearCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name: adminCookieName, Value: "", Path: "/", Expires: time.Unix(0, 0).UTC(), MaxAge: -1,
		HttpOnly: true, Secure: h.cfg.CookieSecure, SameSite: http.SameSiteLaxMode,
	})
}

func (h *adminHandler) fingerprint() string {
	mac := hmac.New(sha256.New, []byte(h.cfg.SessionSecret))
	mac.Write([]byte(adminFingerDomain))
	mac.Write([]byte(h.cfg.Username))
	mac.Write([]byte{0})
	mac.Write([]byte(h.cfg.PasswordHash))
	return hex.EncodeToString(mac.Sum(nil))
}

func (h *adminHandler) csrfToken(sessionToken string) string {
	mac := hmac.New(sha256.New, []byte(h.cfg.SessionSecret))
	mac.Write([]byte(adminCSRFDomain))
	mac.Write([]byte(sessionToken))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func randomToken() (string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw[:]), nil
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func (h *adminHandler) sameOrigin(r *http.Request) bool {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return true
	}
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return false
	}
	return strings.EqualFold(parsed.Host, r.Host) &&
		strings.EqualFold(parsed.Scheme, h.requestScheme(r))
}

func (h *adminHandler) requestScheme(r *http.Request) string {
	if r.TLS != nil {
		return "https"
	}
	if !h.trustedProxy(r.RemoteAddr) {
		return "http"
	}
	proto := strings.ToLower(strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Proto"), ",")[0]))
	if proto == "http" || proto == "https" {
		return proto
	}
	return "http"
}

func (h *adminHandler) trustedProxy(remote string) bool {
	host, _, err := net.SplitHostPort(strings.TrimSpace(remote))
	if err != nil {
		host = strings.TrimSpace(remote)
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	return h.loginLimiter.isTrusted(addr.Unmap())
}

func decodeAdminJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		WriteError(w, InvalidArgument)
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, adminMaxBodyBytes)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		WriteError(w, InvalidArgument)
		return false
	}
	return true
}
