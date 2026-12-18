package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
)

func newRhwpHandler() *Handler { return &Handler{} }

func TestGetRhwpSettings_DefaultsToLocalMirror(t *testing.T) {
	t.Setenv("RHWP_STUDIO_URL", "")

	e := echo.New()
	req := httptest.NewRequest(http.MethodGet, "/api/rhwp/settings", nil)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	if err := newRhwpHandler().GetRhwpSettings(c); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}

	var body map[string]any
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body["enabled"] != true {
		t.Errorf("enabled = %v, want true", body["enabled"])
	}
	if body["studioUrl"] != "/rhwp/" {
		t.Errorf("studioUrl = %v, want /rhwp/", body["studioUrl"])
	}
}

func TestGetRhwpSettings_EnvOverride(t *testing.T) {
	t.Setenv("RHWP_STUDIO_URL", "https://example.com/rhwp/")

	e := echo.New()
	req := httptest.NewRequest(http.MethodGet, "/api/rhwp/settings", nil)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	if err := newRhwpHandler().GetRhwpSettings(c); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var body map[string]any
	_ = json.NewDecoder(rec.Body).Decode(&body)
	if body["enabled"] != true {
		t.Errorf("enabled = %v, want true", body["enabled"])
	}
	if body["studioUrl"] != "https://example.com/rhwp/" {
		t.Errorf("studioUrl = %v", body["studioUrl"])
	}
}

func TestGetRhwpSettings_AppendsTrailingSlash(t *testing.T) {
	t.Setenv("RHWP_STUDIO_URL", "https://example.com/rhwp")

	e := echo.New()
	req := httptest.NewRequest(http.MethodGet, "/api/rhwp/settings", nil)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	_ = newRhwpHandler().GetRhwpSettings(c)

	var body map[string]any
	_ = json.NewDecoder(rec.Body).Decode(&body)
	if !strings.HasSuffix(body["studioUrl"].(string), "/") {
		t.Errorf("studioUrl missing trailing slash: %v", body["studioUrl"])
	}
}

func TestGetRhwpSettings_DisabledByEnv(t *testing.T) {
	t.Setenv("RHWP_ENABLED", "false")
	t.Setenv("RHWP_STUDIO_URL", "")

	e := echo.New()
	req := httptest.NewRequest(http.MethodGet, "/api/rhwp/settings", nil)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	if err := newRhwpHandler().GetRhwpSettings(c); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var body map[string]any
	_ = json.NewDecoder(rec.Body).Decode(&body)
	if body["enabled"] != false {
		t.Errorf("enabled = %v, want false", body["enabled"])
	}
}

func TestValidateRhwpSettings(t *testing.T) {
	validCases := []struct {
		key   string
		value string
	}{
		{"rhwp_enabled", "true"},
		{"rhwp_enabled", "false"},
		{"rhwp_studio_url", ""},
		{"rhwp_studio_url", "/rhwp/"},
		{"rhwp_studio_url", "/custom/rhwp"},
		{"rhwp_studio_url", "https://example.com/rhwp/"},
	}
	for _, tc := range validCases {
		if err := validateSettingValue(tc.key, tc.value); err != nil {
			t.Errorf("expected valid (%s=%q), got error: %v", tc.key, tc.value, err)
		}
	}

	invalidCases := []struct {
		key   string
		value string
	}{
		{"rhwp_enabled", "yes"},
		{"rhwp_studio_url", "//evil.example/rhwp/"},
		{"rhwp_studio_url", "javascript:alert(1)"},
		{"rhwp_studio_url", "/rhwp/?x=1"},
	}
	for _, tc := range invalidCases {
		if err := validateSettingValue(tc.key, tc.value); err == nil {
			t.Errorf("expected error for invalid (%s=%q), got nil", tc.key, tc.value)
		}
	}
}
