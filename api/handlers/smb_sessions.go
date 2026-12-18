package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
)

const sambaContainerName = "fh-samba"

// SMBSessionInfo represents an active SMB client session.
type SMBSessionInfo struct {
	SessionID   string   `json:"sessionId"`
	PID         string   `json:"pid"`
	Username    string   `json:"username"`
	Groupname   string   `json:"groupname"`
	ClientIP    string   `json:"clientIp"`
	Hostname    string   `json:"hostname"`
	Protocol    string   `json:"protocol"`
	Encryption  string   `json:"encryption"`
	Signing     string   `json:"signing"`
	Shares      []string `json:"shares"`
	ConnectedAt string   `json:"connectedAt,omitempty"`
}

// SMBOpenFileInfo represents an open/locked file over SMB.
type SMBOpenFileInfo struct {
	PID         string `json:"pid"`
	Username    string `json:"username,omitempty"`
	ClientIP    string `json:"clientIp,omitempty"`
	ServicePath string `json:"servicePath"`
	Filename    string `json:"filename"`
	AccessMask  string `json:"accessMask"`
	DenyMode    string `json:"denyMode"`
	OpenedAt    string `json:"openedAt,omitempty"`
}

// SMBSessionsSummary holds aggregate counts for the SMB monitor UI.
type SMBSessionsSummary struct {
	ActiveSessions int `json:"activeSessions"`
	UniqueClients  int `json:"uniqueClients"`
	OpenFiles      int `json:"openFiles"`
}

// SMBSessionsResponse is returned by GET /api/admin/smb/sessions.
type SMBSessionsResponse struct {
	Running   bool               `json:"running"`
	Version   string             `json:"version,omitempty"`
	Timestamp string             `json:"timestamp"`
	Summary   SMBSessionsSummary `json:"summary"`
	Sessions  []SMBSessionInfo   `json:"sessions"`
	OpenFiles []SMBOpenFileInfo  `json:"openFiles"`
	Message   string             `json:"message,omitempty"`
}

// raw structures matching `smbstatus --json` (Samba 4.18+)
type rawSMBStatus struct {
	Timestamp string                    `json:"timestamp"`
	Version   string                    `json:"version"`
	Sessions  map[string]rawSMBSession  `json:"sessions"`
	Tcons     map[string]rawSMBTcon     `json:"tcons"`
	OpenFiles map[string]rawSMBOpenFile `json:"open_files"`
}

type rawSMBSession struct {
	SessionID string `json:"session_id"`
	ServerID  struct {
		PID string `json:"pid"`
	} `json:"server_id"`
	Username        string `json:"username"`
	Groupname       string `json:"groupname"`
	RemoteMachine   string `json:"remote_machine"`
	Hostname        string `json:"hostname"`
	ProtocolVersion string `json:"session_dialect"`
	Encryption      struct {
		Cipher string `json:"cipher"`
	} `json:"encryption"`
	Signing struct {
		Cipher string `json:"cipher"`
	} `json:"signing"`
}

type rawSMBTcon struct {
	Service  string `json:"service"`
	ServerID struct {
		PID string `json:"pid"`
	} `json:"server_id"`
	Machine     string `json:"machine"`
	ConnectedAt string `json:"connected_at"`
}

type rawSMBOpenFile struct {
	ServicePath string `json:"service_path"`
	Filename    string `json:"filename"`
	Opens       map[string]struct {
		ServerID struct {
			PID string `json:"pid"`
		} `json:"server_id"`
		AccessMask struct {
			Text string `json:"text"`
			Raw  string `json:"raw"`
		} `json:"access_mask"`
		ShareAccess struct {
			Text string `json:"text"`
		} `json:"share_access"`
		OpenedAt string `json:"opened_at"`
	} `json:"opens"`
}

// parseSMBStatusJSON parses the JSON output of `smbstatus --json`.
func parseSMBStatusJSON(data []byte) (*SMBSessionsResponse, error) {
	var raw rawSMBStatus
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("failed to parse smbstatus json: %w", err)
	}

	// Map PID -> shares and earliest connected_at from tcons
	sharesByPID := make(map[string]map[string]struct{})
	connectedAtByPID := make(map[string]string)
	for _, tc := range raw.Tcons {
		pid := strings.TrimSpace(tc.ServerID.PID)
		if pid == "" {
			continue
		}
		if tc.Service != "" && tc.Service != "IPC$" {
			if sharesByPID[pid] == nil {
				sharesByPID[pid] = make(map[string]struct{})
			}
			sharesByPID[pid][tc.Service] = struct{}{}
		}
		if tc.ConnectedAt != "" && connectedAtByPID[pid] == "" {
			connectedAtByPID[pid] = tc.ConnectedAt
		}
	}

	sessions := make([]SMBSessionInfo, 0, len(raw.Sessions))
	sessionByPID := make(map[string]SMBSessionInfo, len(raw.Sessions))
	uniqueIPs := make(map[string]struct{})

	for id, s := range raw.Sessions {
		pid := strings.TrimSpace(s.ServerID.PID)
		sid := s.SessionID
		if sid == "" {
			sid = id
		}
		clientIP := strings.TrimSpace(s.RemoteMachine)
		if clientIP != "" {
			uniqueIPs[clientIP] = struct{}{}
		}

		shares := make([]string, 0, len(sharesByPID[pid]))
		for sh := range sharesByPID[pid] {
			shares = append(shares, sh)
		}
		sort.Strings(shares)

		info := SMBSessionInfo{
			SessionID:   sid,
			PID:         pid,
			Username:    s.Username,
			Groupname:   s.Groupname,
			ClientIP:    clientIP,
			Hostname:    s.Hostname,
			Protocol:    s.ProtocolVersion,
			Encryption:  s.Encryption.Cipher,
			Signing:     s.Signing.Cipher,
			Shares:      shares,
			ConnectedAt: connectedAtByPID[pid],
		}
		sessions = append(sessions, info)
		if pid != "" {
			sessionByPID[pid] = info
		}
	}

	sort.Slice(sessions, func(i, j int) bool {
		if sessions[i].Username != sessions[j].Username {
			return sessions[i].Username < sessions[j].Username
		}
		return sessions[i].ClientIP < sessions[j].ClientIP
	})

	openFiles := make([]SMBOpenFileInfo, 0)
	for _, of := range raw.OpenFiles {
		if len(of.Opens) == 0 {
			continue
		}
		for _, op := range of.Opens {
			pid := strings.TrimSpace(op.ServerID.PID)
			access := op.AccessMask.Text
			if access == "" {
				access = op.AccessMask.Raw
			}
			sess := sessionByPID[pid]
			openFiles = append(openFiles, SMBOpenFileInfo{
				PID:         pid,
				Username:    sess.Username,
				ClientIP:    sess.ClientIP,
				ServicePath: of.ServicePath,
				Filename:    of.Filename,
				AccessMask:  access,
				DenyMode:    op.ShareAccess.Text,
				OpenedAt:    op.OpenedAt,
			})
		}
	}

	sort.Slice(openFiles, func(i, j int) bool {
		if openFiles[i].ServicePath != openFiles[j].ServicePath {
			return openFiles[i].ServicePath < openFiles[j].ServicePath
		}
		return openFiles[i].Filename < openFiles[j].Filename
	})

	ts := raw.Timestamp
	if ts == "" {
		ts = time.Now().Format(time.RFC3339)
	}

	return &SMBSessionsResponse{
		Running:   true,
		Version:   raw.Version,
		Timestamp: ts,
		Summary: SMBSessionsSummary{
			ActiveSessions: len(sessions),
			UniqueClients:  len(uniqueIPs),
			OpenFiles:      len(openFiles),
		},
		Sessions:  sessions,
		OpenFiles: openFiles,
	}, nil
}

func fetchSMBSessionsFromContainer(ctx context.Context) (*SMBSessionsResponse, error) {
	cmdCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	cmd := exec.CommandContext(cmdCtx, "docker", "exec", sambaContainerName, "smbstatus", "--json")
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		lower := strings.ToLower(msg)
		if strings.Contains(lower, "is not running") || strings.Contains(lower, "no such container") {
			return &SMBSessionsResponse{
				Running:   false,
				Timestamp: time.Now().Format(time.RFC3339),
				Sessions:  []SMBSessionInfo{},
				OpenFiles: []SMBOpenFileInfo{},
				Message:   "SMB(Samba) 컨테이너가 실행 중이 아닙니다.",
			}, nil
		}
		return nil, fmt.Errorf("smbstatus failed: %v (%s)", err, msg)
	}

	return parseSMBStatusJSON(out)
}

// GetSMBSessions returns active SMB sessions and open files (admin only).
func (h *SMBHandler) GetSMBSessions(c echo.Context) error {
	claims, ok := c.Get("user").(*JWTClaims)
	if !ok || claims == nil || !claims.IsAdmin {
		return c.JSON(http.StatusForbidden, map[string]string{
			"error": "Admin privileges required",
		})
	}

	resp, err := fetchSMBSessionsFromContainer(c.Request().Context())
	if err != nil {
		return c.JSON(http.StatusServiceUnavailable, map[string]interface{}{
			"running":   false,
			"error":     "SMB 세션 정보를 불러올 수 없습니다.",
			"detail":    err.Error(),
			"sessions":  []SMBSessionInfo{},
			"openFiles": []SMBOpenFileInfo{},
		})
	}

	return c.JSON(http.StatusOK, resp)
}

type disconnectSMBSessionRequest struct {
	PID      string `json:"pid"`
	ClientIP string `json:"clientIp"`
}

func validateDisconnectRequest(req disconnectSMBSessionRequest, activeSessions []SMBSessionInfo) (mode string, target string, err error) {
	pidStr := strings.TrimSpace(req.PID)
	ipStr := strings.TrimSpace(req.ClientIP)

	if pidStr != "" {
		pidNum, convErr := strconv.Atoi(pidStr)
		if convErr != nil || pidNum <= 1 {
			return "", "", fmt.Errorf("유효하지 않은 PID입니다")
		}
		found := false
		for _, s := range activeSessions {
			if s.PID == pidStr {
				found = true
				break
			}
		}
		if !found {
			return "", "", fmt.Errorf("활성 SMB 세션에서 해당 PID를 찾을 수 없습니다")
		}
		return "pid", pidStr, nil
	}

	if ipStr != "" {
		parsed := net.ParseIP(ipStr)
		if parsed == nil {
			return "", "", fmt.Errorf("유효하지 않은 IP 주소입니다")
		}
		return "ip", parsed.String(), nil
	}

	return "", "", fmt.Errorf("pid 또는 clientIp 중 하나는 필수입니다")
}

// DisconnectSMBSession forcibly terminates an SMB session by PID or client IP (admin only).
func (h *SMBHandler) DisconnectSMBSession(c echo.Context) error {
	claims, ok := c.Get("user").(*JWTClaims)
	if !ok || claims == nil || !claims.IsAdmin {
		return c.JSON(http.StatusForbidden, map[string]string{
			"error": "Admin privileges required",
		})
	}

	var req disconnectSMBSessionRequest
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{
			"error": "잘못된 요청 형식입니다",
		})
	}

	status, err := fetchSMBSessionsFromContainer(c.Request().Context())
	if err != nil || !status.Running {
		return c.JSON(http.StatusServiceUnavailable, map[string]string{
			"error": "SMB(Samba) 서비스가 실행 중이 아닙니다",
		})
	}

	mode, target, err := validateDisconnectRequest(req, status.Sessions)
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{
			"error": err.Error(),
		})
	}

	cmdCtx, cancel := context.WithTimeout(c.Request().Context(), 5*time.Second)
	defer cancel()

	var cmd *exec.Cmd
	if mode == "pid" {
		cmd = exec.CommandContext(cmdCtx, "docker", "exec", sambaContainerName, "smbcontrol", target, "shutdown")
	} else {
		cmd = exec.CommandContext(cmdCtx, "docker", "exec", sambaContainerName, "smbcontrol", "smbd", "kill-client-ip", target)
	}

	out, execErr := cmd.CombinedOutput()
	if execErr != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{
			"error": fmt.Sprintf("SMB 세션 종료에 실패했습니다: %s", strings.TrimSpace(string(out))),
		})
	}

	// Record admin disconnect event in audit_logs
	if h.db != nil {
		auditHandler := NewAuditHandler(h.db, h.dataRoot)
		_ = auditHandler.LogEvent(&claims.UserID, c.RealIP(), "admin.smb.disconnect", target, map[string]interface{}{
			"mode":     mode,
			"target":   target,
			"pid":      strings.TrimSpace(req.PID),
			"clientIp": strings.TrimSpace(req.ClientIP),
		})
	}

	return c.JSON(http.StatusOK, map[string]interface{}{
		"success": true,
		"mode":    mode,
		"target":  target,
	})
}
