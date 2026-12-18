package handlers

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestExternalOnlyOfficeConnection(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/healthcheck":
			w.Write([]byte("true"))
		case "/cache/report":
			w.Write([]byte("edited document"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	t.Setenv("ONLYOFFICE_INTERNAL_URL", server.URL+"/")
	t.Setenv("ONLYOFFICE_PUBLIC_URL", "https://office.example.com")
	if !checkOnlyOfficeHealth(getOnlyOfficeInternalURL()) {
		t.Fatal("expected external server to be available")
	}
	data, err := onlyOfficeFetch("https://office.example.com/cache/report")
	if err != nil || string(data) != "edited document" {
		t.Fatalf("fetch returned %q, %v", data, err)
	}
	for _, value := range []string{"ftp://example.com", "https://user@example.com", "https://example.com/?token=value"} {
		if validateSettingValue("onlyoffice_callback_base_url", value) == nil {
			t.Errorf("accepted invalid callback base URL %q", value)
		}
	}
}

func TestOnlyOfficeSettingsValidation(t *testing.T) {
	valid := [][2]string{
		{"onlyoffice_enabled", "true"},
		{"onlyoffice_enabled", "false"},
		{"onlyoffice_mode", "docker"},
		{"onlyoffice_mode", "external"},
		{"onlyoffice_lang", "ko"},
		{"onlyoffice_lang", "en"},
		{"onlyoffice_autosave", "true"},
		{"onlyoffice_forcesave", "false"},
		{"onlyoffice_coediting_mode", "strict"},
		{"onlyoffice_coediting_mode", "fast"},
	}
	for _, tc := range valid {
		if err := validateSettingValue(tc[0], tc[1]); err != nil {
			t.Errorf("expected valid (%s=%q), got %v", tc[0], tc[1], err)
		}
	}

	invalid := [][2]string{
		{"onlyoffice_enabled", "yes"},
		{"onlyoffice_mode", "local"},
		{"onlyoffice_lang", "fr"},
		{"onlyoffice_coediting_mode", "realtime"},
	}
	for _, tc := range invalid {
		if err := validateSettingValue(tc[0], tc[1]); err == nil {
			t.Errorf("expected error for invalid (%s=%q)", tc[0], tc[1])
		}
	}
}
