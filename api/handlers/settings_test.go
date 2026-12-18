package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"reflect"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/rs/zerolog"
)

func TestSettingsHandler_UpdateSettingsRejectsInvalidPasswordPolicy(t *testing.T) {
	tests := []struct {
		name     string
		settings map[string]string
	}{
		{
			name: "invalid boolean",
			settings: map[string]string{
				"password_required_uppercase": "yes",
			},
		},
		{
			name: "maximum below minimum",
			settings: map[string]string{
				"password_min_length": "16",
				"password_max_length": "8",
			},
		},
		{
			name: "unknown policy key",
			settings: map[string]string{
				"password_required_emoji": "true",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tc := SetupTest(t)
			defer tc.Cleanup()

			handler := NewSettingsHandler(tc.DB)
			if tt.name != "unknown policy key" {
				tc.Mock.ExpectQuery("SELECT key, value").WillReturnRows(
					sqlmock.NewRows([]string{"key", "value", "updated_at"}),
				)
			}
			req, _ := NewJSONRequest(http.MethodPut, "/api/admin/settings", map[string]interface{}{
				"settings": tt.settings,
			})
			c := CreateAuthenticatedContext(
				tc.Echo,
				tc.Recorder,
				req,
				"admin-id",
				"admin",
				true,
			)

			if err := handler.UpdateSettings(c); err != nil {
				t.Fatalf("UpdateSettings() error = %v", err)
			}
			AssertStatus(t, tc.Recorder, http.StatusBadRequest)
		})
	}
}

func TestSettingsHandler_UpdateSettingsCommitsPolicyAtomically(t *testing.T) {
	tc := SetupTest(t)
	defer tc.Cleanup()

	handler := NewSettingsHandler(tc.DB)
	tc.Mock.ExpectQuery("SELECT key, value").WillReturnRows(
		sqlmock.NewRows([]string{"key", "value", "updated_at"}),
	)
	tc.Mock.ExpectBegin()
	tc.Mock.ExpectExec(regexp.QuoteMeta("INSERT INTO system_settings (key, value, updated_by, updated_at)")).
		WithArgs("password_min_length", "12", "admin-id").
		WillReturnResult(sqlmock.NewResult(0, 1))
	tc.Mock.ExpectCommit()

	req, _ := NewJSONRequest(http.MethodPut, "/api/admin/settings", map[string]interface{}{
		"settings": map[string]string{"password_min_length": "12"},
	})
	c := CreateAuthenticatedContext(
		tc.Echo,
		tc.Recorder,
		req,
		"admin-id",
		"admin",
		true,
	)

	if err := handler.UpdateSettings(c); err != nil {
		t.Fatalf("UpdateSettings() error = %v", err)
	}
	AssertStatus(t, tc.Recorder, http.StatusOK)
}

func TestSettingsHandler_GetAllSettingsIncludesEnvBackedDefaultsAndFallbacks(t *testing.T) {
	t.Setenv("EXTERNAL_URL", "https://files.example.com")
	t.Setenv("CORS_ALLOWED_ORIGINS", "")
	t.Setenv("ALLOWED_ORIGINS", "https://app.example.com")
	t.Setenv("ONLYOFFICE_PUBLIC_URL", "")
	t.Setenv("AUDIT_LOG_RETENTION_DAYS", "180")
	t.Setenv("THUMBNAIL_CACHE_SIZE_MB", "")
	t.Setenv("LOG_LEVEL", "warn")
	t.Setenv("SMB_WORKGROUP", "")

	tc := SetupTest(t)
	defer tc.Cleanup()

	handler := NewSettingsHandler(tc.DB)
	rows := sqlmock.NewRows([]string{"key", "value", "description", "updated_at"}).
		AddRow("external_url", "https://db.example.com", "DB override", nil).
		AddRow("log_level", "debug", "DB log level", nil)
	tc.Mock.ExpectQuery("SELECT key, value").WillReturnRows(rows)

	req, _ := NewJSONRequest(http.MethodGet, "/api/admin/settings", nil)
	c := CreateAuthenticatedContext(tc.Echo, tc.Recorder, req, "admin-id", "admin", true)

	if err := handler.GetAllSettings(c); err != nil {
		t.Fatalf("GetAllSettings() error = %v", err)
	}
	AssertStatus(t, tc.Recorder, http.StatusOK)

	var resp struct {
		Settings []SystemSetting `json:"settings"`
	}
	if err := json.Unmarshal(tc.Recorder.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}

	got := make(map[string]string, len(resp.Settings))
	for _, s := range resp.Settings {
		got[s.Key] = s.Value
	}

	expected := map[string]string{
		"external_url":             "https://db.example.com",  // DB takes precedence over env
		"cors_allowed_origins":     "",                        // default
		"allowed_origins":          "https://app.example.com", // env fallback
		"onlyoffice_public_url":    "",                        // default
		"audit_log_retention_days": "180",                     // env fallback
		"thumbnail_cache_size_mb":  "500",                     // default
		"log_level":                "debug",                   // DB takes precedence over env
		"smb_workgroup":            "WORKGROUP",               // default
	}

	for key, want := range expected {
		if val, ok := got[key]; !ok {
			t.Errorf("missing expected setting key %q", key)
		} else if val != want {
			t.Errorf("setting %q = %q, want %q", key, val, want)
		}
	}
}

func TestSettingsHandler_UpdateSettingsRejectsInvalidEnvBackedSettings(t *testing.T) {
	tests := []struct {
		name     string
		settings map[string]string
	}{
		{
			name:     "audit_log_retention_days below min",
			settings: map[string]string{"audit_log_retention_days": "0"},
		},
		{
			name:     "audit_log_retention_days above max",
			settings: map[string]string{"audit_log_retention_days": "3651"},
		},
		{
			name:     "audit_log_retention_days non-integer",
			settings: map[string]string{"audit_log_retention_days": "abc"},
		},
		{
			name:     "thumbnail_cache_size_mb below min",
			settings: map[string]string{"thumbnail_cache_size_mb": "49"},
		},
		{
			name:     "thumbnail_cache_size_mb above max",
			settings: map[string]string{"thumbnail_cache_size_mb": "10241"},
		},
		{
			name:     "thumbnail_cache_size_mb non-integer",
			settings: map[string]string{"thumbnail_cache_size_mb": "500mb"},
		},
		{
			name:     "log_level invalid value",
			settings: map[string]string{"log_level": "trace"},
		},
		{
			name:     "log_level empty",
			settings: map[string]string{"log_level": ""},
		},
		{
			name:     "smb_workgroup empty",
			settings: map[string]string{"smb_workgroup": ""},
		},
		{
			name:     "smb_workgroup whitespace only",
			settings: map[string]string{"smb_workgroup": "   "},
		},
		{
			name:     "smb_workgroup too long",
			settings: map[string]string{"smb_workgroup": "WORKGROUP1234567"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tc := SetupTest(t)
			defer tc.Cleanup()

			handler := NewSettingsHandler(tc.DB)
			req, _ := NewJSONRequest(http.MethodPut, "/api/admin/settings", map[string]interface{}{
				"settings": tt.settings,
			})
			c := CreateAuthenticatedContext(tc.Echo, tc.Recorder, req, "admin-id", "admin", true)

			if err := handler.UpdateSettings(c); err != nil {
				t.Fatalf("UpdateSettings() error = %v", err)
			}
			AssertStatus(t, tc.Recorder, http.StatusBadRequest)
		})
	}
}

func TestSettingsHandler_UpdateSettingsAcceptsValidEnvBackedSettings(t *testing.T) {
	tc := SetupTest(t)
	defer tc.Cleanup()

	handler := NewSettingsHandler(tc.DB)
	validSettings := map[string]string{
		"external_url":             "https://files.example.com",
		"cors_allowed_origins":     "https://a.example.com,https://b.example.com",
		"allowed_origins":          "https://a.example.com",
		"onlyoffice_public_url":    "https://office.example.com",
		"audit_log_retention_days": "365",
		"thumbnail_cache_size_mb":  "1024",
		"log_level":                "warn",
		"smb_workgroup":            "MYGROUP",
	}

	tc.Mock.ExpectBegin()
	for range validSettings {
		tc.Mock.ExpectExec(regexp.QuoteMeta("INSERT INTO system_settings (key, value, updated_by, updated_at)")).
			WillReturnResult(sqlmock.NewResult(0, 1))
	}
	tc.Mock.ExpectCommit()

	req, _ := NewJSONRequest(http.MethodPut, "/api/admin/settings", map[string]interface{}{
		"settings": validSettings,
	})
	c := CreateAuthenticatedContext(tc.Echo, tc.Recorder, req, "admin-id", "admin", true)

	if err := handler.UpdateSettings(c); err != nil {
		t.Fatalf("UpdateSettings() error = %v", err)
	}
	AssertStatus(t, tc.Recorder, http.StatusOK)
}

func TestGetSettingWithEnvFallback(t *testing.T) {
	prevGlobal := GetGlobalSettingsHandler()
	SetGlobalSettingsHandler(nil)
	t.Cleanup(func() { SetGlobalSettingsHandler(prevGlobal) })

	t.Run("DB takes precedence over env and default", func(t *testing.T) {
		t.Setenv("EXTERNAL_URL", "https://env.example.com")
		tc := SetupTest(t)
		defer tc.Cleanup()

		tc.Mock.ExpectQuery("SELECT value FROM system_settings WHERE key = \\$1").
			WithArgs("external_url").
			WillReturnRows(sqlmock.NewRows([]string{"value"}).AddRow("https://db.example.com"))

		got := GetSettingWithEnvFallback(tc.DB, "external_url")
		if got != "https://db.example.com" {
			t.Fatalf("got %q, want %q", got, "https://db.example.com")
		}
	})

	t.Run("falls back to env when DB has no row or errors", func(t *testing.T) {
		t.Setenv("LOG_LEVEL", "warn")
		tc := SetupTest(t)
		defer tc.Cleanup()

		tc.Mock.ExpectQuery("SELECT value FROM system_settings WHERE key = \\$1").
			WithArgs("log_level").
			WillReturnError(errors.New("db unavailable"))

		got := GetSettingWithEnvFallback(tc.DB, "log_level")
		if got != "warn" {
			t.Fatalf("got %q, want %q", got, "warn")
		}
	})

	t.Run("nil DB falls back to env then default", func(t *testing.T) {
		t.Setenv("SMB_WORKGROUP", "")
		if got := GetSettingWithEnvFallback(nil, "smb_workgroup"); got != "WORKGROUP" {
			t.Fatalf("got %q, want %q", got, "WORKGROUP")
		}
		t.Setenv("SMB_WORKGROUP", "ENVGROUP")
		if got := GetSettingWithEnvFallback(nil, "smb_workgroup"); got != "ENVGROUP" {
			t.Fatalf("got %q, want %q", got, "ENVGROUP")
		}
	})

	t.Run("GetSettingIntWithEnvFallback parses DB int and falls back safely", func(t *testing.T) {
		t.Setenv("THUMBNAIL_CACHE_SIZE_MB", "750")
		tc := SetupTest(t)
		defer tc.Cleanup()

		tc.Mock.ExpectQuery("SELECT value FROM system_settings WHERE key = \\$1").
			WithArgs("thumbnail_cache_size_mb").
			WillReturnRows(sqlmock.NewRows([]string{"value"}).AddRow("1024"))

		if got := GetSettingIntWithEnvFallback(tc.DB, "thumbnail_cache_size_mb", 500); got != 1024 {
			t.Fatalf("got %d, want 1024", got)
		}
		if got := GetSettingIntWithEnvFallback(nil, "thumbnail_cache_size_mb", 500); got != 750 {
			t.Fatalf("got %d, want 750", got)
		}
	})
}

func TestRuntimeOriginAndURLHelpersPreferDB(t *testing.T) {
	prevGlobal := GetGlobalSettingsHandler()
	t.Cleanup(func() { SetGlobalSettingsHandler(prevGlobal) })

	t.Setenv("EXTERNAL_URL", "https://env-ext.example.com")
	t.Setenv("ONLYOFFICE_PUBLIC_URL", "https://env-office.example.com")
	t.Setenv("CORS_ALLOWED_ORIGINS", "https://env-cors.example.com")
	t.Setenv("ALLOWED_ORIGINS", "https://env-ws.example.com")

	tc := SetupTest(t)
	defer tc.Cleanup()

	sh := NewSettingsHandler(tc.DB)
	SetGlobalSettingsHandler(sh)

	tc.Mock.ExpectQuery("SELECT value FROM system_settings WHERE key = \\$1").
		WithArgs("external_url").
		WillReturnRows(sqlmock.NewRows([]string{"value"}).AddRow("https://db-ext.example.com/"))
	if got := getExternalURL(); got != "https://db-ext.example.com" {
		t.Fatalf("getExternalURL() = %q, want %q", got, "https://db-ext.example.com")
	}

	tc.Mock.ExpectQuery("SELECT value FROM system_settings WHERE key = \\$1").
		WithArgs("onlyoffice_public_url").
		WillReturnRows(sqlmock.NewRows([]string{"value"}).AddRow("https://db-office.example.com/"))
	if got := getOnlyOfficePublicURL(); got != "https://db-office.example.com" {
		t.Fatalf("getOnlyOfficePublicURL() = %q, want %q", got, "https://db-office.example.com")
	}

	tc.Mock.ExpectQuery("SELECT value FROM system_settings WHERE key = \\$1").
		WithArgs("cors_allowed_origins").
		WillReturnRows(sqlmock.NewRows([]string{"value"}).AddRow("https://db-cors.example.com/, https://*.corp.example.com"))
	gotCORS := GetCORSAllowedOrigins(nil)
	wantCORS := []string{"https://db-cors.example.com", "https://*.corp.example.com"}
	if !reflect.DeepEqual(gotCORS, wantCORS) {
		t.Fatalf("GetCORSAllowedOrigins() = %#v, want %#v", gotCORS, wantCORS)
	}
	if !IsCORSOriginAllowed("https://db-cors.example.com", gotCORS) {
		t.Fatalf("expected exact origin to be allowed")
	}
	if !IsCORSOriginAllowed("https://sub.corp.example.com", gotCORS) {
		t.Fatalf("expected wildcard subdomain origin to be allowed")
	}
	if IsCORSOriginAllowed("https://evil.example.net", gotCORS) {
		t.Fatalf("expected unknown origin to be rejected")
	}

	tc.Mock.ExpectQuery("SELECT value FROM system_settings WHERE key = \\$1").
		WithArgs("allowed_origins").
		WillReturnRows(sqlmock.NewRows([]string{"value"}).AddRow("https://db-ws.example.com/"))
	gotWS := getAllowedOrigins()
	wantWS := []string{"https://db-ws.example.com"}
	if !reflect.DeepEqual(gotWS, wantWS) {
		t.Fatalf("getAllowedOrigins() = %#v, want %#v", gotWS, wantWS)
	}
}

func TestRuntimeAuditRetentionLogLevelSMBAndCache(t *testing.T) {
	prevGlobal := GetGlobalSettingsHandler()
	prevLevel := zerolog.GlobalLevel()
	t.Cleanup(func() {
		SetGlobalSettingsHandler(prevGlobal)
		zerolog.SetGlobalLevel(prevLevel)
	})

	t.Run("ApplyLogLevel sets zerolog global level", func(t *testing.T) {
		if lvl := ApplyLogLevel("warn"); lvl != zerolog.WarnLevel || zerolog.GlobalLevel() != zerolog.WarnLevel {
			t.Fatalf("ApplyLogLevel(warn) = %v (global %v)", lvl, zerolog.GlobalLevel())
		}
		if lvl := ApplyLogLevel("invalid"); lvl != zerolog.InfoLevel || zerolog.GlobalLevel() != zerolog.InfoLevel {
			t.Fatalf("ApplyLogLevel(invalid) = %v (global %v)", lvl, zerolog.GlobalLevel())
		}
	})

	t.Run("AuditHandler.CleanupExpiredLogs uses DB retention days", func(t *testing.T) {
		SetGlobalSettingsHandler(nil)
		tc := SetupTest(t)
		defer tc.Cleanup()

		audit := &AuditHandler{db: tc.DB}
		tc.Mock.ExpectQuery("SELECT value FROM system_settings WHERE key = \\$1").
			WithArgs("audit_log_retention_days").
			WillReturnRows(sqlmock.NewRows([]string{"value"}).AddRow("90"))
		tc.Mock.ExpectExec(regexp.QuoteMeta("DELETE FROM audit_logs WHERE ts < $1")).
			WithArgs(sqlmock.AnyArg()).
			WillReturnResult(sqlmock.NewResult(0, 4))

		deleted, err := audit.CleanupExpiredLogs(context.Background())
		if err != nil {
			t.Fatalf("CleanupExpiredLogs() error = %v", err)
		}
		if deleted != 4 {
			t.Fatalf("deleted = %d, want 4", deleted)
		}
	})

	t.Run("SMBHandler.GetWorkgroup prefers DB over env", func(t *testing.T) {
		SetGlobalSettingsHandler(nil)
		t.Setenv("SMB_WORKGROUP", "ENVWORK")
		tc := SetupTest(t)
		defer tc.Cleanup()

		smb := &SMBHandler{db: tc.DB}
		tc.Mock.ExpectQuery("SELECT value FROM system_settings WHERE key = \\$1").
			WithArgs("smb_workgroup").
			WillReturnRows(sqlmock.NewRows([]string{"value"}).AddRow("DBWORK"))

		if got := smb.GetWorkgroup(); got != "DBWORK" {
			t.Fatalf("GetWorkgroup() = %q, want %q", got, "DBWORK")
		}
	})

	t.Run("PreviewCache evicts oldest files when over size limit", func(t *testing.T) {
		dir := t.TempDir()
		cache, err := NewPreviewCache(PreviewCacheConfig{
			CacheDir: dir,
			MaxAge:   24 * time.Hour,
		})
		if err != nil {
			t.Fatalf("NewPreviewCache() error = %v", err)
		}

		oldTime := time.Now().Add(-2 * time.Hour)
		newTime := time.Now().Add(-1 * time.Hour)
		if err := cache.Set("/old.jpg", oldTime, "thumb:small", make([]byte, 600)); err != nil {
			t.Fatalf("Set(old) error = %v", err)
		}
		oldPath := cache.GetCachePath(cache.generateCacheKey("/old.jpg", oldTime, "thumb:small"))
		_ = os.Chtimes(oldPath, oldTime, oldTime)

		if err := cache.Set("/new.jpg", newTime, "thumb:small", make([]byte, 600)); err != nil {
			t.Fatalf("Set(new) error = %v", err)
		}
		newPath := cache.GetCachePath(cache.generateCacheKey("/new.jpg", newTime, "thumb:small"))
		_ = os.Chtimes(newPath, newTime, newTime)

		cache.cleanupWithMaxBytes(700)

		if _, ok := cache.Get("/old.jpg", oldTime, "thumb:small"); ok {
			t.Fatalf("expected oldest cache entry to be evicted")
		}
		if _, ok := cache.Get("/new.jpg", newTime, "thumb:small"); !ok {
			t.Fatalf("expected newest cache entry to remain")
		}
	})
}
