package runtimeconfig

import (
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/w1ndys/easy-qfnu-kjs/backend/internal/config"
	"github.com/w1ndys/easy-qfnu-kjs/backend/internal/testdb"
)

func unsetRuntimeEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{"OCR_BASE_URL", "SYNC_BUILDINGS", "SYNC_ENABLED", "SYNC_CRON", "UPSTREAM_INTERVAL"} {
		old, existed := os.LookupEnv(key)
		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if existed {
				_ = os.Setenv(key, old)
			} else {
				_ = os.Unsetenv(key)
			}
		})
	}
}

func runtimeTestBase() config.Config {
	return config.Config{
		OCRBaseURL: "http://127.0.0.1:8000", Buildings: []string{"格物楼"},
		Cron: "0 3 * * *", Interval: time.Second,
		Username: "student", Password: "fixture-password",
	}
}

func TestServicePriorityPersistenceAndApply(t *testing.T) {
	unsetRuntimeEnv(t)
	s := testdb.Open(t)
	base := runtimeTestBase()
	service := &Service{Store: s, Base: base}

	view, err := service.Read(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !view.Valid || !view.CredentialsConfigured || view.Sources[keyCron] != "default" ||
		view.Settings.OCRBaseURL != base.OCRBaseURL || len(view.Settings.SyncBuildings) != 1 ||
		view.Settings.SyncBuildings[0] != "格物楼" || view.Settings.UpstreamInterval != "1s" {
		t.Fatalf("default view = %+v", view)
	}

	t.Setenv("SYNC_CRON", "0 4 * * *")
	base.Cron = "0 4 * * *"
	service.Base = base
	view, err = service.Read(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if view.Sources[keyCron] != "env" || view.Settings.SyncCron != "0 4 * * *" {
		t.Fatalf("environment view = %+v", view)
	}

	ocr := "http://127.0.0.1:9000"
	buildings := []string{" 格物楼 ", "格物楼", "", " 致知楼 "}
	enabled := false
	cron := "15 2 * * 1-5"
	interval := "1500ms"
	view, err = service.Update(t.Context(), Patch{
		OCRBaseURL: &ocr, SyncBuildings: &buildings, SyncEnabled: &enabled,
		SyncCron: &cron, UpstreamInterval: &interval,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !view.Valid || len(view.Issues) != 0 {
		t.Fatalf("updated view = %+v", view)
	}
	for _, key := range []string{keyOCR, keyBuildings, keyEnabled, keyCron, keyInterval} {
		if view.Sources[key] != "webui" {
			t.Fatalf("source[%s] = %q, want webui", key, view.Sources[key])
		}
	}
	if view.Settings.OCRBaseURL != ocr || len(view.Settings.SyncBuildings) != 2 ||
		view.Settings.SyncBuildings[0] != "格物楼" || view.Settings.SyncBuildings[1] != "致知楼" ||
		view.Settings.SyncEnabled || view.Settings.SyncCron != cron || view.Settings.UpstreamInterval != interval {
		t.Fatalf("normalized settings = %+v", view.Settings)
	}

	reloaded, err := (&Service{Store: s, Base: base}).Read(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Settings.OCRBaseURL != ocr || reloaded.Settings.SyncCron != cron ||
		reloaded.Sources[keyOCR] != "webui" || reloaded.Sources[keyCron] != "webui" {
		t.Fatalf("reloaded view = %+v", reloaded)
	}
	applied, err := reloaded.Settings.Apply(base)
	if err != nil {
		t.Fatal(err)
	}
	if applied.OCRBaseURL != ocr || applied.Cron != cron || applied.Interval != 1500*time.Millisecond ||
		applied.Enabled || len(applied.Buildings) != 2 || applied.Username != base.Username {
		t.Fatalf("applied config = %+v", applied)
	}
}

func TestServiceRejectsInvalidSettingsWithoutSaving(t *testing.T) {
	unsetRuntimeEnv(t)
	s := testdb.Open(t)
	base := runtimeTestBase()
	base.Username, base.Password = "", ""
	service := &Service{Store: s, Base: base}

	savedInterval := "2s"
	if _, err := service.Update(t.Context(), Patch{UpstreamInterval: &savedInterval}); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name  string
		patch Patch
		field string
	}{
		{
			name: "OCR URL",
			patch: func() Patch {
				value := "http://user:password@127.0.0.1:8000?secret=1"
				interval := "9s"
				return Patch{OCRBaseURL: &value, UpstreamInterval: &interval}
			}(),
			field: keyOCR,
		},
		{
			name: "cron",
			patch: func() Patch {
				value := "not a cron"
				interval := "9s"
				return Patch{SyncCron: &value, UpstreamInterval: &interval}
			}(),
			field: keyCron,
		},
		{
			name: "interval",
			patch: func() Patch {
				value := "0s"
				return Patch{UpstreamInterval: &value}
			}(),
			field: keyInterval,
		},
		{
			name: "enabled without credentials",
			patch: func() Patch {
				enabled := true
				interval := "9s"
				return Patch{SyncEnabled: &enabled, UpstreamInterval: &interval}
			}(),
			field: keyEnabled,
		},
		{
			name: "too many buildings",
			patch: func() Patch {
				values := make([]string, 201)
				for i := range values {
					values[i] = fmt.Sprintf("楼%d", i)
				}
				return Patch{SyncBuildings: &values}
			}(),
			field: keyBuildings,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := service.Update(t.Context(), tc.patch)
			var invalid ValidationError
			if !errors.As(err, &invalid) {
				t.Fatalf("error = %v, want ValidationError", err)
			}
			found := false
			for _, issue := range invalid.Issues {
				if issue.Field == tc.field && issue.Message != "" {
					found = true
				}
			}
			if !found {
				t.Fatalf("issues = %+v, want field %s", invalid.Issues, tc.field)
			}
			view, readErr := service.Read(t.Context())
			if readErr != nil {
				t.Fatal(readErr)
			}
			if view.Settings.UpstreamInterval != savedInterval || view.Settings.SyncEnabled {
				t.Fatalf("invalid update changed settings: %+v", view.Settings)
			}
		})
	}
}

func TestServiceAllowsDisabledOCRButRequiresItWhenEnabled(t *testing.T) {
	unsetRuntimeEnv(t)
	s := testdb.Open(t)
	base := runtimeTestBase()
	base.OCRBaseURL = ""
	base.Username, base.Password = "", ""
	service := &Service{Store: s, Base: base}

	view, err := service.Read(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !view.Valid || view.Settings.OCRBaseURL != "" || view.Sources[keyOCR] != "default" {
		t.Fatalf("disabled empty-OCR view = %+v", view)
	}
	enabled := true
	_, err = service.Update(t.Context(), Patch{SyncEnabled: &enabled})
	var invalid ValidationError
	if !errors.As(err, &invalid) {
		t.Fatalf("error = %v, want ValidationError", err)
	}
	fields := make(map[string]bool)
	for _, issue := range invalid.Issues {
		fields[issue.Field] = true
	}
	if !fields[keyOCR] || !fields[keyEnabled] {
		t.Fatalf("issues = %+v, want OCR and credential issues", invalid.Issues)
	}
	view, err = service.Read(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if view.Settings.SyncEnabled {
		t.Fatal("invalid enable changed saved settings")
	}
}
