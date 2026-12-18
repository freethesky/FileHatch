package handlers

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/svrforum/FileHatch/api/appconfig"
)

// SettingsHandler handles system settings operations
type SettingsHandler struct {
	db             *sql.DB
	cache          map[string]settingsCacheEntry
	mu             sync.RWMutex
	passwordPolicy atomic.Pointer[PasswordPolicy]
	auditHandler   *AuditHandler
}

// SetAuditHandler enables password-policy change audit events.
func (h *SettingsHandler) SetAuditHandler(auditHandler *AuditHandler) {
	h.auditHandler = auditHandler
}

// GetPasswordPolicy returns the latest complete policy snapshot.
func (h *SettingsHandler) GetPasswordPolicy(ctx context.Context) (PasswordPolicy, error) {
	policy, err := loadPasswordPolicy(ctx, h.db)
	if err != nil {
		if cached := h.passwordPolicy.Load(); cached != nil {
			return *cached, nil
		}
		return PasswordPolicy{}, err
	}
	h.passwordPolicy.Store(&policy)
	return policy, nil
}

type settingsCacheEntry struct {
	value     string
	expiresAt time.Time
}

// SystemSetting represents a system setting
type SystemSetting struct {
	Key         string     `json:"key"`
	Value       string     `json:"value"`
	Description string     `json:"description,omitempty"`
	UpdatedBy   *string    `json:"updatedBy,omitempty"`
	UpdatedAt   *time.Time `json:"updatedAt,omitempty"`
}

// NewSettingsHandler creates a new settings handler
func NewSettingsHandler(db *sql.DB) *SettingsHandler {
	return &SettingsHandler{
		db:    db,
		cache: make(map[string]settingsCacheEntry),
	}
}

// GetSetting retrieves a single setting value with caching
func (h *SettingsHandler) GetSetting(key string) (string, error) {
	if h == nil || h.db == nil {
		return "", nil
	}

	// Check cache first
	h.mu.RLock()
	if entry, ok := h.cache[key]; ok && time.Now().Before(entry.expiresAt) {
		h.mu.RUnlock()
		return entry.value, nil
	}
	h.mu.RUnlock()

	// Query from database
	var value string
	err := h.db.QueryRow("SELECT value FROM system_settings WHERE key = $1", key).Scan(&value)
	if err != nil {
		if err == sql.ErrNoRows {
			return "", nil
		}
		return "", err
	}

	// Update cache
	h.mu.Lock()
	h.cache[key] = settingsCacheEntry{
		value:     value,
		expiresAt: time.Now().Add(5 * time.Minute),
	}
	h.mu.Unlock()

	return value, nil
}

// GetSettingInt retrieves a setting as integer
func (h *SettingsHandler) GetSettingInt(key string, defaultValue int) int {
	value, err := h.GetSetting(key)
	if err != nil || value == "" {
		return defaultValue
	}

	intValue, err := strconv.Atoi(value)
	if err != nil {
		return defaultValue
	}
	return intValue
}

// GetSettingInt64 retrieves a setting as int64
func (h *SettingsHandler) GetSettingInt64(key string, defaultValue int64) int64 {
	value, err := h.GetSetting(key)
	if err != nil || value == "" {
		return defaultValue
	}

	intValue, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return defaultValue
	}
	return intValue
}

// GetSettingBool retrieves a setting as boolean
func (h *SettingsHandler) GetSettingBool(key string, defaultValue bool) bool {
	value, err := h.GetSetting(key)
	if err != nil || value == "" {
		return defaultValue
	}
	return value == "true" || value == "1" || value == "yes"
}

// Security Settings Helpers
func (h *SettingsHandler) IsRateLimitEnabled() bool {
	return h.GetSettingBool("rate_limit_enabled", true)
}

func (h *SettingsHandler) GetRateLimitRPS() int {
	return h.GetSettingInt("rate_limit_rps", 100)
}

func (h *SettingsHandler) IsSecurityHeadersEnabled() bool {
	return h.GetSettingBool("security_headers_enabled", true)
}

func (h *SettingsHandler) IsXSSProtectionEnabled() bool {
	return h.GetSettingBool("xss_protection_enabled", true)
}

func (h *SettingsHandler) IsHSTSEnabled() bool {
	return h.GetSettingBool("hsts_enabled", true)
}

func (h *SettingsHandler) IsCSPEnabled() bool {
	return h.GetSettingBool("csp_enabled", true)
}

func (h *SettingsHandler) GetXFrameOptions() string {
	value, err := h.GetSetting("x_frame_options")
	if err != nil || value == "" {
		return "SAMEORIGIN"
	}
	// Validate allowed values
	switch value {
	case "DENY", "SAMEORIGIN":
		return value
	default:
		return "SAMEORIGIN"
	}
}

// InvalidateCache removes a key from cache
func (h *SettingsHandler) InvalidateCache(key string) {
	h.mu.Lock()
	delete(h.cache, key)
	h.mu.Unlock()
}

// envBackedSettingDef describes a system setting that falls back to an environment variable and default value.
type envBackedSettingDef struct {
	key          string
	envVar       string
	defaultValue string
	description  string
}

var envBackedSettings = []envBackedSettingDef{
	{key: "onlyoffice_enabled", envVar: "ONLYOFFICE_ENABLED", defaultValue: "true", description: "Enable OnlyOffice document viewer and editor"},
	{key: "onlyoffice_mode", envVar: "ONLYOFFICE_MODE", defaultValue: "docker", description: "OnlyOffice deployment mode (docker or external)"},
	{key: "onlyoffice_internal_url", envVar: "ONLYOFFICE_INTERNAL_URL", defaultValue: "http://onlyoffice", description: "Document server URL reachable by FileHatch"},
	{key: "onlyoffice_callback_base_url", envVar: "API_INTERNAL_URL", defaultValue: "http://api:8080", description: "FileHatch URL reachable by the document server"},
	{key: "onlyoffice_lang", envVar: "ONLYOFFICE_LANG", defaultValue: "ko", description: "OnlyOffice editor UI language (ko, en, ja, zh)"},
	{key: "onlyoffice_autosave", envVar: "ONLYOFFICE_AUTOSAVE", defaultValue: "true", description: "Enable OnlyOffice editor autosave"},
	{key: "onlyoffice_forcesave", envVar: "ONLYOFFICE_FORCESAVE", defaultValue: "true", description: "Enable OnlyOffice editor forcesave"},
	{key: "onlyoffice_coediting_mode", envVar: "ONLYOFFICE_COEDITING_MODE", defaultValue: "strict", description: "OnlyOffice co-editing mode (strict or fast)"},
	{
		key:          "external_url",
		envVar:       "EXTERNAL_URL",
		defaultValue: "",
		description:  "External public URL for FileHatch",
	},
	{
		key:          "cors_allowed_origins",
		envVar:       "CORS_ALLOWED_ORIGINS",
		defaultValue: "",
		description:  "Allowed CORS origins (comma-separated)",
	},
	{
		key:          "allowed_origins",
		envVar:       "ALLOWED_ORIGINS",
		defaultValue: "",
		description:  "Allowed WebSocket/API origins (comma-separated)",
	},
	{
		key:          "onlyoffice_public_url",
		envVar:       "ONLYOFFICE_PUBLIC_URL",
		defaultValue: "",
		description:  "Public URL for OnlyOffice document server",
	},
	{
		key:          "audit_log_retention_days",
		envVar:       "AUDIT_LOG_RETENTION_DAYS",
		defaultValue: "365",
		description:  "Audit log retention period in days (1-3650)",
	},
	{
		key:          "thumbnail_cache_size_mb",
		envVar:       "THUMBNAIL_CACHE_SIZE_MB",
		defaultValue: "500",
		description:  "Thumbnail cache maximum size in MB (50-10240)",
	},
	{
		key:          "log_level",
		envVar:       "LOG_LEVEL",
		defaultValue: "info",
		description:  "Application log level (debug, info, warn, error)",
	},
	{
		key:          "smb_workgroup",
		envVar:       "SMB_WORKGROUP",
		defaultValue: "WORKGROUP",
		description:  "SMB/Samba workgroup name (1-15 characters)",
	},
	{
		key:          "rhwp_enabled",
		envVar:       "RHWP_ENABLED",
		defaultValue: "true",
		description:  "Enable built-in HWP/HWPX viewer and editor (rhwp)",
	},
	{
		key:          "rhwp_studio_url",
		envVar:       "RHWP_STUDIO_URL",
		defaultValue: "/rhwp/",
		description:  "URL for rhwp HWP viewer/editor studio (relative path or HTTP(S) URL)",
	},
}

func resolveEnvBackedDefault(def envBackedSettingDef) string {
	if val, ok := os.LookupEnv(def.envVar); ok && strings.TrimSpace(val) != "" {
		return strings.TrimSpace(val)
	}
	return def.defaultValue
}

func findEnvBackedSetting(key string) (envBackedSettingDef, bool) {
	for _, def := range envBackedSettings {
		if def.key == key {
			return def, true
		}
	}
	return envBackedSettingDef{}, false
}

// GetSettingWithEnvFallback returns the setting value from DB first, falling back to its
// corresponding environment variable and default value. Safe to call on a nil handler or DB.
func (h *SettingsHandler) GetSettingWithEnvFallback(key string) string {
	if h != nil && h.db != nil {
		if val, err := h.GetSetting(key); err == nil && strings.TrimSpace(val) != "" {
			return strings.TrimSpace(val)
		}
	}
	if def, ok := findEnvBackedSetting(key); ok {
		return resolveEnvBackedDefault(def)
	}
	return ""
}

// GetSettingWithEnvFallback resolves a system setting with priority: DB > env var > default.
// When db is nil, it uses the global SettingsHandler if initialized. When db is non-nil and
// matches the global SettingsHandler's DB, it uses the cached SettingsHandler; otherwise it
// queries db directly. Any DB nil/error safely falls back to the environment variable and default.
func GetSettingWithEnvFallback(db *sql.DB, key string) string {
	if db != nil {
		if sh := GetGlobalSettingsHandler(); sh != nil && sh.db == db {
			return sh.GetSettingWithEnvFallback(key)
		}
		var value string
		if err := db.QueryRow("SELECT value FROM system_settings WHERE key = $1", key).Scan(&value); err == nil {
			if trimmed := strings.TrimSpace(value); trimmed != "" {
				return trimmed
			}
		}
	} else if sh := GetGlobalSettingsHandler(); sh != nil && sh.db != nil {
		return sh.GetSettingWithEnvFallback(key)
	}

	if def, ok := findEnvBackedSetting(key); ok {
		return resolveEnvBackedDefault(def)
	}
	return ""
}

// GetSettingIntWithEnvFallback resolves an integer system setting with priority: DB > env var > default.
func GetSettingIntWithEnvFallback(db *sql.DB, key string, defaultValue int) int {
	raw := GetSettingWithEnvFallback(db, key)
	if raw == "" {
		return defaultValue
	}
	val, err := strconv.Atoi(raw)
	if err != nil {
		return defaultValue
	}
	return val
}

func parseOriginList(raw string) []string {
	parts := strings.Split(raw, ",")
	result := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			result = append(result, strings.TrimRight(trimmed, "/"))
		}
	}
	return result
}

// GetCORSAllowedOrigins returns allowed HTTP CORS origins with DB > env > default priority.
// It checks cors_allowed_origins first, then falls back to allowed_origins, then appconfig defaults.
func GetCORSAllowedOrigins(db *sql.DB) []string {
	raw := GetSettingWithEnvFallback(db, "cors_allowed_origins")
	if raw == "" {
		raw = GetSettingWithEnvFallback(db, "allowed_origins")
	}
	if raw != "" {
		return parseOriginList(raw)
	}
	return appconfig.AllowedOrigins()
}

// GetWebSocketAllowedOrigins returns allowed WebSocket origins with DB > env > default priority.
// It checks allowed_origins first, then falls back to cors_allowed_origins, then appconfig defaults.
func GetWebSocketAllowedOrigins(db *sql.DB) []string {
	raw := GetSettingWithEnvFallback(db, "allowed_origins")
	if raw == "" {
		raw = GetSettingWithEnvFallback(db, "cors_allowed_origins")
	}
	if raw != "" {
		return parseOriginList(raw)
	}
	return appconfig.AllowedOrigins()
}

// IsCORSOriginAllowed checks whether an HTTP Origin header matches any entry in allowed.
func IsCORSOriginAllowed(origin string, allowed []string) bool {
	origin = strings.TrimRight(strings.TrimSpace(origin), "/")
	if origin == "" {
		return false
	}
	for _, entry := range allowed {
		entry = strings.TrimRight(strings.TrimSpace(entry), "/")
		if entry == "" {
			continue
		}
		if entry == "*" || entry == origin {
			return true
		}
		// Match scheme + wildcard subdomain, e.g. https://*.example.com
		if idx := strings.Index(entry, "://*."); idx != -1 {
			prefix := entry[:idx+3] // "https://"
			suffix := entry[idx+4:] // ".example.com"
			if strings.HasPrefix(origin, prefix) && strings.HasSuffix(origin, suffix) && len(origin) > len(prefix)+len(suffix) {
				return true
			}
		}
	}
	return false
}

func validateSettingValue(key, value string) error {
	switch key {
	case "onlyoffice_enabled", "onlyoffice_autosave", "onlyoffice_forcesave":
		if value != "true" && value != "false" {
			return fmt.Errorf("%s must be true or false", key)
		}
	case "onlyoffice_mode":
		if value != "docker" && value != "external" {
			return fmt.Errorf("onlyoffice_mode must be docker or external")
		}
	case "onlyoffice_lang":
		switch value {
		case "ko", "en", "ja", "zh":
		default:
			return fmt.Errorf("onlyoffice_lang must be one of ko, en, ja, zh")
		}
	case "onlyoffice_coediting_mode":
		if value != "strict" && value != "fast" {
			return fmt.Errorf("onlyoffice_coediting_mode must be strict or fast")
		}
	case "onlyoffice_public_url", "onlyoffice_internal_url", "onlyoffice_callback_base_url":
		value = strings.TrimSpace(value)
		if value == "" {
			return nil
		}
		u, err := url.Parse(value)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
			return fmt.Errorf("%s requires an HTTP(S) base URL without credentials, query or fragment", key)
		}
	case "audit_log_retention_days":
		days, err := strconv.Atoi(value)
		if err != nil || days < 1 || days > 3650 {
			return fmt.Errorf("audit_log_retention_days must be an integer between 1 and 3650")
		}
	case "thumbnail_cache_size_mb":
		sizeMB, err := strconv.Atoi(value)
		if err != nil || sizeMB < 50 || sizeMB > 10240 {
			return fmt.Errorf("thumbnail_cache_size_mb must be an integer between 50 and 10240")
		}
	case "log_level":
		switch value {
		case "debug", "info", "warn", "error":
		default:
			return fmt.Errorf("log_level must be one of debug, info, warn, error")
		}
	case "smb_workgroup":
		trimmed := strings.TrimSpace(value)
		if len(trimmed) < 1 || len(trimmed) > 15 {
			return fmt.Errorf("smb_workgroup must be between 1 and 15 characters")
		}
	case "rhwp_enabled":
		if value != "true" && value != "false" {
			return fmt.Errorf("rhwp_enabled must be true or false")
		}
	case "rhwp_studio_url":
		trimmed := strings.TrimSpace(value)
		if trimmed == "" {
			return nil
		}
		if strings.HasPrefix(trimmed, "/") {
			if strings.HasPrefix(trimmed, "//") || strings.ContainsAny(trimmed, "?#") {
				return fmt.Errorf("rhwp_studio_url relative path must start with a single / without query or fragment")
			}
			return nil
		}
		u, err := url.Parse(trimmed)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
			return fmt.Errorf("rhwp_studio_url requires a relative path (e.g. /rhwp/) or an HTTP(S) URL without credentials, query or fragment")
		}
	}
	return nil
}

// GetAllSettings returns all system settings (admin only)
func (h *SettingsHandler) GetAllSettings(c echo.Context) error {
	rows, err := h.db.Query(`
		SELECT key, value, COALESCE(description, ''), updated_at
		FROM system_settings
		ORDER BY key
	`)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{
			"error": "Failed to load settings",
		})
	}
	defer rows.Close()

	settings := make([]SystemSetting, 0)
	existingKeys := make(map[string]bool)
	for rows.Next() {
		var s SystemSetting
		if err := rows.Scan(&s.Key, &s.Value, &s.Description, &s.UpdatedAt); err != nil {
			continue
		}
		existingKeys[s.Key] = true
		settings = append(settings, s)
	}

	for _, def := range envBackedSettings {
		if !existingKeys[def.key] {
			settings = append(settings, SystemSetting{
				Key:         def.key,
				Value:       resolveEnvBackedDefault(def),
				Description: def.description,
			})
		}
	}

	sort.Slice(settings, func(i, j int) bool {
		return settings[i].Key < settings[j].Key
	})

	return c.JSON(http.StatusOK, map[string]interface{}{
		"settings": settings,
	})
}

// UpdateSetting updates a single setting (admin only)
func (h *SettingsHandler) UpdateSetting(c echo.Context) error {
	claims, ok := c.Get("user").(*JWTClaims)
	if !ok || claims == nil {
		return c.JSON(http.StatusUnauthorized, map[string]string{
			"error": "Authentication required",
		})
	}

	var req struct {
		Key   string `json:"key"`
		Value string `json:"value"`
	}

	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{
			"error": "Invalid request body",
		})
	}

	if req.Key == "" {
		return c.JSON(http.StatusBadRequest, map[string]string{
			"error": "Key is required",
		})
	}

	if err := validateSettingValue(req.Key, req.Value); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{
			"error": err.Error(),
		})
	}

	// Update in database
	result, err := h.db.Exec(`
		UPDATE system_settings
		SET value = $1, updated_by = $2, updated_at = NOW()
		WHERE key = $3
	`, req.Value, claims.UserID, req.Key)

	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{
			"error": "Failed to update setting",
		})
	}

	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		// Insert if not exists
		_, err = h.db.Exec(`
			INSERT INTO system_settings (key, value, updated_by, updated_at)
			VALUES ($1, $2, $3, NOW())
		`, req.Key, req.Value, claims.UserID)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{
				"error": "Failed to create setting",
			})
		}
	}

	// Invalidate cache
	h.InvalidateCache(req.Key)
	if req.Key == "log_level" {
		ApplyLogLevel(req.Value)
	}

	return c.JSON(http.StatusOK, map[string]interface{}{
		"success": true,
		"key":     req.Key,
		"value":   req.Value,
	})
}

// UpdateSettings updates multiple settings at once (admin only)
func (h *SettingsHandler) UpdateSettings(c echo.Context) error {
	claims, ok := c.Get("user").(*JWTClaims)
	if !ok || claims == nil {
		return c.JSON(http.StatusUnauthorized, map[string]string{
			"error": "Authentication required",
		})
	}

	var req struct {
		Settings map[string]string `json:"settings"`
	}

	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{
			"error": "Invalid request body",
		})
	}

	if len(req.Settings) == 0 {
		return c.JSON(http.StatusBadRequest, map[string]string{
			"error": "No settings provided",
		})
	}

	for key, value := range req.Settings {
		if err := validateSettingValue(key, value); err != nil {
			return c.JSON(http.StatusBadRequest, map[string]string{
				"error": err.Error(),
			})
		}
	}

	policySettings, err := selectPasswordPolicySettings(req.Settings)
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": err.Error()})
	}
	var oldPolicy, newPolicy PasswordPolicy
	if len(policySettings) > 0 {
		oldPolicy, err = h.GetPasswordPolicy(c.Request().Context())
		if err != nil {
			return c.JSON(http.StatusServiceUnavailable, map[string]string{
				"error": "Password policy is temporarily unavailable",
			})
		}
		newPolicy = oldPolicy
		if err := applyPasswordPolicyValues(&newPolicy, policySettings); err != nil {
			return c.JSON(http.StatusBadRequest, map[string]string{"error": err.Error()})
		}
		if err := ValidatePasswordPolicy(newPolicy); err != nil {
			return c.JSON(http.StatusBadRequest, map[string]string{"error": err.Error()})
		}
	}

	tx, err := h.db.BeginTx(c.Request().Context(), nil)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{
			"error": "Failed to update settings",
		})
	}
	defer tx.Rollback()

	for key, value := range req.Settings {
		_, err := tx.ExecContext(c.Request().Context(), `
			INSERT INTO system_settings (key, value, updated_by, updated_at)
			VALUES ($1, $2, $3, NOW())
			ON CONFLICT (key) DO UPDATE
			SET value = EXCLUDED.value, updated_by = EXCLUDED.updated_by, updated_at = NOW()
		`, key, value, claims.UserID)

		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{
				"error": "Failed to update settings",
			})
		}
	}
	if err := tx.Commit(); err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{
			"error": "Failed to update settings",
		})
	}

	if len(policySettings) > 0 {
		newPolicy.Revision = time.Now().UTC().Format(time.RFC3339Nano)
		h.passwordPolicy.Store(&newPolicy)
	}
	for key, value := range req.Settings {
		h.InvalidateCache(key)
		if key == "log_level" {
			ApplyLogLevel(value)
		}
		if key == "smb_enabled" {
			if err := controlSambaContainer(value == "true"); err != nil {
				fmt.Printf("Warning: Failed to control Samba container: %v\n", err)
			}
		}
	}

	if h.auditHandler != nil && len(policySettings) > 0 && passwordPolicyChanged(oldPolicy, newPolicy) {
		h.auditHandler.LogEventFromContext(
			c,
			"security.password_policy_updated",
			"password_policy",
			map[string]interface{}{
				"before": passwordPolicyAuditDetails(oldPolicy),
				"after":  passwordPolicyAuditDetails(newPolicy),
			},
		)
	}

	return c.JSON(http.StatusOK, map[string]interface{}{
		"success": true,
		"updated": len(req.Settings),
	})
}

func selectPasswordPolicySettings(settings map[string]string) (map[string]string, error) {
	knownKeys := make(map[string]struct{}, len(passwordPolicyKeys))
	for _, key := range passwordPolicyKeys {
		knownKeys[key] = struct{}{}
	}

	selected := make(map[string]string, len(passwordPolicyKeys))
	for key, value := range settings {
		_, known := knownKeys[key]
		if strings.HasPrefix(key, "password_") && !known {
			return nil, fmt.Errorf("unsupported password policy setting: %s", key)
		}
		if known {
			selected[key] = value
		}
	}
	return selected, nil
}

func passwordPolicyChanged(before, after PasswordPolicy) bool {
	before.Revision = ""
	after.Revision = ""
	return before != after
}

func passwordPolicyAuditDetails(policy PasswordPolicy) map[string]interface{} {
	return map[string]interface{}{
		"minLength":         policy.MinLength,
		"maxLength":         policy.MaxLength,
		"requireUppercase":  policy.RequireUppercase,
		"requireLowercase":  policy.RequireLowercase,
		"requireNumber":     policy.RequireNumber,
		"requireSpecial":    policy.RequireSpecial,
		"minCharacterTypes": policy.MinCharacterTypes,
	}
}

// GetTrashSettings returns trash-related settings for the stats API
func (h *SettingsHandler) GetTrashRetentionDays() int {
	return h.GetSettingInt("trash_retention_days", 30)
}

// GetAuditLogRetentionDays returns the audit log retention period in days.
func (h *SettingsHandler) GetAuditLogRetentionDays() int {
	days := GetSettingIntWithEnvFallback(h.db, "audit_log_retention_days", 365)
	if days < 1 {
		return 365
	}
	return days
}

// Global settings handler instance
var globalSettingsHandler *SettingsHandler

// GetGlobalSettingsHandler returns the global settings handler
func GetGlobalSettingsHandler() *SettingsHandler {
	return globalSettingsHandler
}

// SetGlobalSettingsHandler sets the global settings handler
func SetGlobalSettingsHandler(h *SettingsHandler) {
	globalSettingsHandler = h
}

// controlSambaContainer starts or stops the Samba container based on the enabled flag
func controlSambaContainer(enabled bool) error {
	var cmd *exec.Cmd
	if enabled {
		cmd = exec.Command("docker", "start", "fh-samba")
		fmt.Println("[SMB] Starting Samba container...")
	} else {
		cmd = exec.Command("docker", "stop", "fh-samba")
		fmt.Println("[SMB] Stopping Samba container...")
	}

	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("docker command failed: %v, output: %s", err, string(output))
	}

	fmt.Printf("[SMB] Container control successful: %s\n", string(output))
	return nil
}
