package handlers

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/labstack/echo/v4"
)

var (
	revokedTokenCache sync.Map // tokenID(string) -> struct{}
	sessionTouchCache sync.Map // tokenID(string) -> time.Time
)

func generateSessionTokenID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("sess-%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

// RecordUserSessionFromToken persists a newly issued JWT session into user_sessions.
// Safe to call when db is nil (unit tests).
func RecordUserSessionFromToken(
	db *sql.DB,
	tokenString string,
	userID string,
	username string,
	isAdmin bool,
	ipAddress string,
	userAgent string,
	loginMethod string,
	rememberMe bool,
	expiresAt time.Time,
) {
	if db == nil || tokenString == "" {
		return
	}
	parsed, err := ValidateJWTToken(tokenString)
	if err != nil || parsed == nil {
		return
	}
	claims, ok := parsed.Claims.(*JWTClaims)
	if !ok || claims.ID == "" {
		return
	}
	if loginMethod == "" {
		loginMethod = "password"
	}
	if len(userAgent) > 512 {
		userAgent = userAgent[:512]
	}

	_, _ = db.Exec(`
		INSERT INTO user_sessions (
			token_id, user_id, username, is_admin, ip_address, user_agent,
			login_method, remember_me, created_at, last_activity_at, expires_at
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, NOW(), NOW(), $9)
		ON CONFLICT (token_id) DO NOTHING
	`, claims.ID, userID, username, isAdmin, ipAddress, userAgent, loginMethod, rememberMe, expiresAt)
}

// MarkTokenRevoked caches a token ID as revoked so middleware rejects it immediately.
func MarkTokenRevoked(tokenID string) {
	if tokenID != "" {
		revokedTokenCache.Store(tokenID, struct{}{})
	}
}

// IsSessionRevoked checks if a JWT session token ID has been revoked by an admin.
func IsSessionRevoked(db *sql.DB, tokenID string) bool {
	if tokenID == "" {
		return false
	}
	if _, cached := revokedTokenCache.Load(tokenID); cached {
		return true
	}
	if db == nil {
		return false
	}
	var revokedAt sql.NullTime
	err := db.QueryRow("SELECT revoked_at FROM user_sessions WHERE token_id = $1", tokenID).Scan(&revokedAt)
	if err != nil {
		return false
	}
	if revokedAt.Valid {
		revokedTokenCache.Store(tokenID, struct{}{})
		return true
	}
	return false
}

// TouchSessionActivity updates last_activity_at at most once per minute per session.
func TouchSessionActivity(db *sql.DB, tokenID string) {
	if db == nil || tokenID == "" {
		return
	}
	now := time.Now()
	if prev, ok := sessionTouchCache.Load(tokenID); ok {
		if prevTime, valid := prev.(time.Time); valid && now.Sub(prevTime) < time.Minute {
			return
		}
	}
	sessionTouchCache.Store(tokenID, now)
	go func(id string) {
		_, _ = db.Exec("UPDATE user_sessions SET last_activity_at = NOW() WHERE token_id = $1 AND revoked_at IS NULL", id)
	}(tokenID)
}

// SessionHandler handles admin session monitoring and revocation endpoints.
type SessionHandler struct {
	db           *sql.DB
	auditHandler *AuditHandler
}

// NewSessionHandler creates a new SessionHandler.
func NewSessionHandler(db *sql.DB, dataRoot string) *SessionHandler {
	return &SessionHandler{
		db:           db,
		auditHandler: NewAuditHandler(db, dataRoot),
	}
}

// AdminSessionItem is a single row in the admin session management table.
type AdminSessionItem struct {
	ID              string     `json:"id"`
	TokenID         string     `json:"tokenId"`
	UserID          string     `json:"userId"`
	Username        string     `json:"username"`
	IsAdmin         bool       `json:"isAdmin"`
	IPAddress       string     `json:"ipAddress"`
	UserAgent       string     `json:"userAgent"`
	LoginMethod     string     `json:"loginMethod"`
	RememberMe      bool       `json:"rememberMe"`
	CreatedAt       time.Time  `json:"createdAt"`
	LastActivityAt  time.Time  `json:"lastActivityAt"`
	ExpiresAt       time.Time  `json:"expiresAt"`
	RevokedAt       *time.Time `json:"revokedAt,omitempty"`
	RevokeReason    string     `json:"revokeReason,omitempty"`
	Status          string     `json:"status"` // "active" | "expired" | "revoked"
	DurationSeconds int64      `json:"durationSeconds"`
	IsCurrent       bool       `json:"isCurrent"`
}

// AdminSessionSummary holds aggregate metrics for the 4 summary cards.
type AdminSessionSummary struct {
	ActiveSessions    int   `json:"activeSessions"`
	TodayLogins       int   `json:"todayLogins"`
	AvgSessionSeconds int64 `json:"avgSessionSeconds"`
	ExpiredSessions   int   `json:"expiredSessions"`
	RevokedSessions   int   `json:"revokedSessions"`
}

func computeSessionStatus(now time.Time, expiresAt time.Time, revokedAt *time.Time) string {
	if revokedAt != nil {
		return "revoked"
	}
	if !expiresAt.After(now) {
		return "expired"
	}
	return "active"
}

func computeSessionDurationSeconds(now, createdAt, lastActivityAt, expiresAt time.Time, revokedAt *time.Time) int64 {
	var end time.Time
	switch {
	case revokedAt != nil:
		end = *revokedAt
	case !expiresAt.After(now):
		if lastActivityAt.After(createdAt) && lastActivityAt.Before(expiresAt) {
			end = lastActivityAt
		} else {
			end = expiresAt
		}
	default:
		end = now
	}
	if end.Before(createdAt) {
		return 0
	}
	return int64(end.Sub(createdAt).Seconds())
}

// ListSessions returns session summary metrics and a filtered list of user sessions (admin only).
func (h *SessionHandler) ListSessions(c echo.Context) error {
	claims, ok := c.Get("user").(*JWTClaims)
	if !ok || claims == nil || !claims.IsAdmin {
		return c.JSON(http.StatusForbidden, map[string]string{"error": "Admin privileges required"})
	}

	statusFilter := strings.ToLower(strings.TrimSpace(c.QueryParam("status")))
	roleFilter := strings.ToLower(strings.TrimSpace(c.QueryParam("role")))
	search := strings.TrimSpace(c.QueryParam("search"))
	limit, _ := strconv.Atoi(c.QueryParam("limit"))
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	offset, _ := strconv.Atoi(c.QueryParam("offset"))
	if offset < 0 {
		offset = 0
	}

	// Summary stats
	var summary AdminSessionSummary
	var avgSec sql.NullFloat64
	_ = h.db.QueryRow(`
		SELECT
			COUNT(*) FILTER (WHERE revoked_at IS NULL AND expires_at > NOW()) AS active_sessions,
			COUNT(*) FILTER (WHERE created_at >= date_trunc('day', NOW())) AS today_logins,
			COALESCE(AVG(
				GREATEST(0, EXTRACT(EPOCH FROM (
					COALESCE(revoked_at, LEAST(NOW(), expires_at)) - created_at
				)))
			) FILTER (WHERE created_at >= NOW() - INTERVAL '30 days'), 0) AS avg_session_seconds,
			COUNT(*) FILTER (WHERE revoked_at IS NULL AND expires_at <= NOW()) AS expired_sessions,
			COUNT(*) FILTER (WHERE revoked_at IS NOT NULL) AS revoked_sessions
		FROM user_sessions
	`).Scan(
		&summary.ActiveSessions,
		&summary.TodayLogins,
		&avgSec,
		&summary.ExpiredSessions,
		&summary.RevokedSessions,
	)
	if avgSec.Valid {
		summary.AvgSessionSeconds = int64(avgSec.Float64)
	}

	// Build filtered query
	whereClauses := []string{"1=1"}
	args := []interface{}{}
	argIdx := 1

	switch statusFilter {
	case "active":
		whereClauses = append(whereClauses, "revoked_at IS NULL AND expires_at > NOW()")
	case "expired":
		whereClauses = append(whereClauses, "(revoked_at IS NULL AND expires_at <= NOW())")
	case "revoked":
		whereClauses = append(whereClauses, "revoked_at IS NOT NULL")
	case "ended":
		whereClauses = append(whereClauses, "(revoked_at IS NOT NULL OR expires_at <= NOW())")
	case "today":
		whereClauses = append(whereClauses, "created_at >= date_trunc('day', NOW())")
	}

	switch roleFilter {
	case "admin":
		whereClauses = append(whereClauses, "is_admin = TRUE")
	case "user":
		whereClauses = append(whereClauses, "is_admin = FALSE")
	}

	if search != "" {
		whereClauses = append(whereClauses, fmt.Sprintf("(username ILIKE $%d OR ip_address ILIKE $%d)", argIdx, argIdx))
		args = append(args, "%"+search+"%")
		argIdx++
	}

	whereSQL := strings.Join(whereClauses, " AND ")

	var total int
	_ = h.db.QueryRow("SELECT COUNT(*) FROM user_sessions WHERE "+whereSQL, args...).Scan(&total)

	query := fmt.Sprintf(`
		SELECT id, token_id, user_id, username, is_admin, ip_address, user_agent,
		       login_method, remember_me, created_at, last_activity_at, expires_at,
		       revoked_at, revoke_reason
		FROM user_sessions
		WHERE %s
		ORDER BY
			CASE WHEN revoked_at IS NULL AND expires_at > NOW() THEN 0 ELSE 1 END ASC,
			created_at DESC
		LIMIT $%d OFFSET $%d
	`, whereSQL, argIdx, argIdx+1)
	args = append(args, limit, offset)

	rows, err := h.db.Query(query, args...)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "세션 목록을 불러오지 못했습니다"})
	}
	defer rows.Close()

	now := time.Now()
	sessions := make([]AdminSessionItem, 0)
	for rows.Next() {
		var item AdminSessionItem
		var revokedAt sql.NullTime
		if err := rows.Scan(
			&item.ID,
			&item.TokenID,
			&item.UserID,
			&item.Username,
			&item.IsAdmin,
			&item.IPAddress,
			&item.UserAgent,
			&item.LoginMethod,
			&item.RememberMe,
			&item.CreatedAt,
			&item.LastActivityAt,
			&item.ExpiresAt,
			&revokedAt,
			&item.RevokeReason,
		); err != nil {
			continue
		}
		if revokedAt.Valid {
			t := revokedAt.Time
			item.RevokedAt = &t
		}
		item.Status = computeSessionStatus(now, item.ExpiresAt, item.RevokedAt)
		item.DurationSeconds = computeSessionDurationSeconds(now, item.CreatedAt, item.LastActivityAt, item.ExpiresAt, item.RevokedAt)
		item.IsCurrent = claims.ID != "" && item.TokenID == claims.ID
		sessions = append(sessions, item)
	}

	return c.JSON(http.StatusOK, map[string]interface{}{
		"summary":  summary,
		"sessions": sessions,
		"total":    total,
		"limit":    limit,
		"offset":   offset,
	})
}

// RevokeSession forcibly terminates a single web session by ID (admin only).
func (h *SessionHandler) RevokeSession(c echo.Context) error {
	claims, ok := c.Get("user").(*JWTClaims)
	if !ok || claims == nil || !claims.IsAdmin {
		return c.JSON(http.StatusForbidden, map[string]string{"error": "Admin privileges required"})
	}

	sessionID := strings.TrimSpace(c.Param("id"))
	if sessionID == "" {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "세션 ID가 필요합니다"})
	}

	var tokenID, targetUsername string
	err := h.db.QueryRow(`
		UPDATE user_sessions
		SET revoked_at = NOW(), revoked_by = $1, revoke_reason = '관리자 강제 종료'
		WHERE id = $2 AND revoked_at IS NULL
		RETURNING token_id, username
	`, claims.UserID, sessionID).Scan(&tokenID, &targetUsername)
	if err == sql.ErrNoRows {
		return c.JSON(http.StatusNotFound, map[string]string{"error": "활성 세션을 찾을 수 없습니다"})
	}
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "세션 종료에 실패했습니다"})
	}

	MarkTokenRevoked(tokenID)

	if h.auditHandler != nil {
		_ = h.auditHandler.LogEvent(&claims.UserID, c.RealIP(), "admin.session.revoke", targetUsername, map[string]interface{}{
			"sessionId": sessionID,
			"username":  targetUsername,
		})
	}

	return c.JSON(http.StatusOK, map[string]interface{}{
		"success":   true,
		"sessionId": sessionID,
	})
}

// RevokeUserSessions revokes all active sessions for a specific user (admin only).
func (h *SessionHandler) RevokeUserSessions(c echo.Context) error {
	claims, ok := c.Get("user").(*JWTClaims)
	if !ok || claims == nil || !claims.IsAdmin {
		return c.JSON(http.StatusForbidden, map[string]string{"error": "Admin privileges required"})
	}

	var req struct {
		UserID string `json:"userId"`
	}
	if err := c.Bind(&req); err != nil || strings.TrimSpace(req.UserID) == "" {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "userId가 필요합니다"})
	}

	rows, err := h.db.Query(`
		UPDATE user_sessions
		SET revoked_at = NOW(), revoked_by = $1, revoke_reason = '사용자 전체 세션 종료'
		WHERE user_id = $2 AND revoked_at IS NULL AND expires_at > NOW()
		RETURNING token_id, username
	`, claims.UserID, strings.TrimSpace(req.UserID))
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "사용자 세션 종료에 실패했습니다"})
	}
	defer rows.Close()

	revokedCount := 0
	targetUsername := ""
	for rows.Next() {
		var tid, uname string
		if err := rows.Scan(&tid, &uname); err == nil {
			MarkTokenRevoked(tid)
			revokedCount++
			targetUsername = uname
		}
	}

	if h.auditHandler != nil && revokedCount > 0 {
		_ = h.auditHandler.LogEvent(&claims.UserID, c.RealIP(), "admin.session.revoke", targetUsername, map[string]interface{}{
			"scope":   "user",
			"userId":  req.UserID,
			"revoked": revokedCount,
		})
	}

	return c.JSON(http.StatusOK, map[string]interface{}{
		"success": true,
		"revoked": revokedCount,
	})
}

// RevokeOtherSessions revokes all active sessions except the current admin's session.
func (h *SessionHandler) RevokeOtherSessions(c echo.Context) error {
	claims, ok := c.Get("user").(*JWTClaims)
	if !ok || claims == nil || !claims.IsAdmin {
		return c.JSON(http.StatusForbidden, map[string]string{"error": "Admin privileges required"})
	}

	rows, err := h.db.Query(`
		UPDATE user_sessions
		SET revoked_at = NOW(), revoked_by = $1, revoke_reason = '관리자 일괄 종료'
		WHERE revoked_at IS NULL AND expires_at > NOW() AND token_id <> $2
		RETURNING token_id
	`, claims.UserID, claims.ID)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "일괄 세션 종료에 실패했습니다"})
	}
	defer rows.Close()

	revokedCount := 0
	for rows.Next() {
		var tid string
		if err := rows.Scan(&tid); err == nil {
			MarkTokenRevoked(tid)
			revokedCount++
		}
	}

	if h.auditHandler != nil && revokedCount > 0 {
		_ = h.auditHandler.LogEvent(&claims.UserID, c.RealIP(), "admin.session.revoke", "all-other-sessions", map[string]interface{}{
			"scope":   "others",
			"revoked": revokedCount,
		})
	}

	return c.JSON(http.StatusOK, map[string]interface{}{
		"success": true,
		"revoked": revokedCount,
	})
}

// CleanupSessions deletes expired and revoked sessions from user_sessions (admin only).
func (h *SessionHandler) CleanupSessions(c echo.Context) error {
	claims, ok := c.Get("user").(*JWTClaims)
	if !ok || claims == nil || !claims.IsAdmin {
		return c.JSON(http.StatusForbidden, map[string]string{"error": "Admin privileges required"})
	}

	res, err := h.db.Exec(`
		DELETE FROM user_sessions
		WHERE revoked_at IS NOT NULL OR expires_at <= NOW()
	`)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "만료 세션 정리에 실패했습니다"})
	}
	deleted, _ := res.RowsAffected()

	if h.auditHandler != nil && deleted > 0 {
		_ = h.auditHandler.LogEvent(&claims.UserID, c.RealIP(), "admin.session.cleanup", "expired-sessions", map[string]interface{}{
			"deleted": deleted,
		})
	}

	return c.JSON(http.StatusOK, map[string]interface{}{
		"success": true,
		"deleted": deleted,
	})
}
