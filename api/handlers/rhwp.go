package handlers

import (
	"net/http"
	"strings"

	"github.com/labstack/echo/v4"
)

// GetRhwpSettings returns rhwp HWP viewer/editor configuration for the frontend.
//
// Resolution priority: DB system_settings (`rhwp_enabled`, `rhwp_studio_url`)
// > environment variables (`RHWP_ENABLED`, `RHWP_STUDIO_URL`)
// > defaults (`true`, `/rhwp/`).
func (h *Handler) GetRhwpSettings(c echo.Context) error {
	enabledVal := strings.ToLower(strings.TrimSpace(GetSettingWithEnvFallback(h.db, "rhwp_enabled")))
	enabled := enabledVal != "false" && enabledVal != "0"

	studioURL := strings.TrimSpace(GetSettingWithEnvFallback(h.db, "rhwp_studio_url"))
	if studioURL == "" {
		studioURL = "/rhwp/"
	}
	if !strings.HasSuffix(studioURL, "/") {
		studioURL += "/"
	}
	return c.JSON(http.StatusOK, map[string]any{
		"enabled":   enabled,
		"studioUrl": studioURL,
	})
}
