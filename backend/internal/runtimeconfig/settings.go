package runtimeconfig

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/robfig/cron/v3"
	"github.com/w1ndys/easy-qfnu-kjs/backend/internal/config"
	"github.com/w1ndys/easy-qfnu-kjs/backend/internal/store"
	"github.com/w1ndys/easy-qfnu-kjs/backend/internal/upstream"
)

const (
	keyOCR       = "ocr_base_url"
	keyBuildings = "sync_buildings"
	keyEnabled   = "sync_enabled"
	keyCron      = "sync_cron"
	keyInterval  = "upstream_interval"
)

type Settings struct {
	OCRBaseURL       string   `json:"ocr_base_url"`
	SyncBuildings    []string `json:"sync_buildings"`
	SyncEnabled      bool     `json:"sync_enabled"`
	SyncCron         string   `json:"sync_cron"`
	UpstreamInterval string   `json:"upstream_interval"`
}

type Patch struct {
	OCRBaseURL       *string   `json:"ocr_base_url"`
	SyncBuildings    *[]string `json:"sync_buildings"`
	SyncEnabled      *bool     `json:"sync_enabled"`
	SyncCron         *string   `json:"sync_cron"`
	UpstreamInterval *string   `json:"upstream_interval"`
}

type Issue struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

type View struct {
	Settings              Settings          `json:"settings"`
	Sources               map[string]string `json:"sources"`
	Issues                []Issue           `json:"issues"`
	Valid                 bool              `json:"valid"`
	CredentialsConfigured bool              `json:"credentials_configured"`
}

type ValidationError struct {
	Issues []Issue
}

func (e ValidationError) Error() string {
	return "invalid configuration"
}

type Service struct {
	Store *store.Store
	Base  config.Config
}

func baseSettings(base config.Config) Settings {
	buildings := append([]string{}, base.Buildings...)
	if buildings == nil {
		buildings = []string{}
	}
	return Settings{
		OCRBaseURL:       base.OCRBaseURL,
		SyncBuildings:    buildings,
		SyncEnabled:      base.Enabled,
		SyncCron:         base.Cron,
		UpstreamInterval: base.Interval.String(),
	}
}

func baseSources() map[string]string {
	envKeys := map[string]string{
		keyOCR: "OCR_BASE_URL", keyBuildings: "SYNC_BUILDINGS", keyEnabled: "SYNC_ENABLED",
		keyCron: "SYNC_CRON", keyInterval: "UPSTREAM_INTERVAL",
	}
	sources := make(map[string]string, len(envKeys))
	for key, envKey := range envKeys {
		if _, exists := os.LookupEnv(envKey); exists {
			sources[key] = "env"
		} else {
			sources[key] = "default"
		}
	}
	return sources
}

func normalizeBuildings(values []string) []string {
	result := make([]string, 0, len(values))
	seen := make(map[string]bool, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		result = append(result, value)
	}
	return result
}

func validate(settings Settings, base config.Config) []Issue {
	issues := make([]Issue, 0)
	ocr := strings.TrimSpace(settings.OCRBaseURL)
	if ocr == "" {
		if settings.SyncEnabled {
			issues = append(issues, Issue{Field: keyOCR, Message: "开启定时同步前需要配置 OCR Base URL"})
		}
	} else if _, err := upstream.NewHTTPSolver(ocr, time.Second); err != nil {
		issues = append(issues, Issue{Field: keyOCR, Message: "OCR Base URL 必须是 HTTP(S) 地址，且不含凭据、查询或片段"})
	}
	if len(settings.SyncBuildings) > 200 {
		issues = append(issues, Issue{Field: keyBuildings, Message: "同步楼栋不能超过 200 个"})
	}
	for _, building := range settings.SyncBuildings {
		if building == "" || len(building) > 200 || strings.ContainsRune(building, '\x00') {
			issues = append(issues, Issue{Field: keyBuildings, Message: "同步楼栋名称无效"})
			break
		}
	}
	if strings.Contains(settings.SyncCron, "TZ=") {
		issues = append(issues, Issue{Field: keyCron, Message: "定时表达式不可包含 TZ 覆盖"})
	} else if _, err := cron.ParseStandard(settings.SyncCron); err != nil {
		issues = append(issues, Issue{Field: keyCron, Message: "定时表达式无效"})
	}
	interval, err := time.ParseDuration(settings.UpstreamInterval)
	if err != nil || interval <= 0 {
		issues = append(issues, Issue{Field: keyInterval, Message: "请求间隔必须是大于 0 的时长，例如 1s"})
	}
	if settings.SyncEnabled && (base.Username == "" || base.Password == "") {
		issues = append(issues, Issue{Field: keyEnabled, Message: "教务账号未配置，无法开启定时同步"})
	}
	return issues
}

func (s *Service) Read(ctx context.Context) (View, error) {
	stored, err := s.Store.ReadRuntimeSettings(ctx)
	if err != nil {
		return View{}, err
	}
	settings := baseSettings(s.Base)
	sources := baseSources()
	for key, raw := range stored {
		switch key {
		case keyOCR:
			var value string
			if err := json.Unmarshal(raw, &value); err != nil {
				return View{}, err
			}
			settings.OCRBaseURL = value
		case keyBuildings:
			var value []string
			if err := json.Unmarshal(raw, &value); err != nil {
				return View{}, err
			}
			settings.SyncBuildings = value
		case keyEnabled:
			if err := json.Unmarshal(raw, &settings.SyncEnabled); err != nil {
				return View{}, err
			}
		case keyCron:
			if err := json.Unmarshal(raw, &settings.SyncCron); err != nil {
				return View{}, err
			}
		case keyInterval:
			if err := json.Unmarshal(raw, &settings.UpstreamInterval); err != nil {
				return View{}, err
			}
		default:
			continue
		}
		sources[key] = "webui"
	}
	settings.SyncBuildings = normalizeBuildings(settings.SyncBuildings)
	issues := validate(settings, s.Base)
	return View{
		Settings: settings, Sources: sources, Issues: issues, Valid: len(issues) == 0,
		CredentialsConfigured: s.Base.Username != "" && s.Base.Password != "",
	}, nil
}

func (s *Service) Update(ctx context.Context, patch Patch) (View, error) {
	current, err := s.Read(ctx)
	if err != nil {
		return View{}, err
	}
	next := current.Settings
	updates := make(map[string]any)
	if patch.OCRBaseURL != nil {
		next.OCRBaseURL = strings.TrimSpace(*patch.OCRBaseURL)
		updates[keyOCR] = next.OCRBaseURL
	}
	if patch.SyncBuildings != nil {
		next.SyncBuildings = normalizeBuildings(*patch.SyncBuildings)
		updates[keyBuildings] = next.SyncBuildings
	}
	if patch.SyncEnabled != nil {
		next.SyncEnabled = *patch.SyncEnabled
		updates[keyEnabled] = next.SyncEnabled
	}
	if patch.SyncCron != nil {
		next.SyncCron = strings.TrimSpace(*patch.SyncCron)
		updates[keyCron] = next.SyncCron
	}
	if patch.UpstreamInterval != nil {
		next.UpstreamInterval = strings.TrimSpace(*patch.UpstreamInterval)
		updates[keyInterval] = next.UpstreamInterval
	}
	if issues := validate(next, s.Base); len(issues) > 0 {
		return View{}, ValidationError{Issues: issues}
	}
	if len(updates) > 0 {
		if err := s.Store.SaveRuntimeSettings(ctx, updates); err != nil {
			return View{}, err
		}
	}
	return s.Read(ctx)
}

func (settings Settings) Apply(base config.Config) (config.Config, error) {
	interval, err := time.ParseDuration(settings.UpstreamInterval)
	if err != nil || interval <= 0 {
		return base, fmt.Errorf("invalid upstream_interval")
	}
	base.OCRBaseURL = strings.TrimSpace(settings.OCRBaseURL)
	base.Buildings = normalizeBuildings(settings.SyncBuildings)
	base.Enabled = settings.SyncEnabled
	base.Cron = settings.SyncCron
	base.Interval = interval
	return base, nil
}

func ValidateSync(base config.Config, settings Settings) error {
	cfg, err := settings.Apply(base)
	if err != nil {
		return err
	}
	return cfg.ValidateSync()
}
