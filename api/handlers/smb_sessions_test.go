package handlers

import (
	"testing"
)

func TestParseSMBStatusJSON(t *testing.T) {
	sample := []byte(`{
		"timestamp": "2026-12-17T14:30:00+0900",
		"version": "4.23.14",
		"sessions": {
			"1001": {
				"session_id": "1001",
				"server_id": {"pid": "245"},
				"username": "alice",
				"groupname": "users",
				"remote_machine": "192.168.1.50",
				"hostname": "ipv4:192.168.1.50:54321",
				"session_dialect": "SMB3_11",
				"encryption": {"cipher": "AES-128-GCM"},
				"signing": {"cipher": "AES-128-GMAC"}
			}
		},
		"tcons": {
			"2001": {
				"service": "shared",
				"server_id": {"pid": "245"},
				"machine": "192.168.1.50",
				"connected_at": "2026-12-17T14:20:00+0900"
			},
			"2002": {
				"service": "IPC$",
				"server_id": {"pid": "245"},
				"machine": "192.168.1.50",
				"connected_at": "2026-12-17T14:20:00+0900"
			}
		},
		"open_files": {
			"/data/shared/team/report.docx": {
				"service_path": "/data/shared",
				"filename": "team/report.docx",
				"opens": {
					"245/1": {
						"server_id": {"pid": "245"},
						"access_mask": {"text": "RDWR", "raw": "0x0012019f"},
						"share_access": {"text": "DENY_NONE"},
						"opened_at": "2026-12-17T14:25:00+0900"
					}
				}
			}
		}
	}`)

	resp, err := parseSMBStatusJSON(sample)
	if err != nil {
		t.Fatalf("parseSMBStatusJSON failed: %v", err)
	}
	if !resp.Running || resp.Version != "4.23.14" {
		t.Fatalf("unexpected header: running=%v version=%q", resp.Running, resp.Version)
	}
	if resp.Summary.ActiveSessions != 1 || resp.Summary.UniqueClients != 1 || resp.Summary.OpenFiles != 1 {
		t.Fatalf("unexpected summary: %+v", resp.Summary)
	}
	if len(resp.Sessions[0].Shares) != 1 || resp.Sessions[0].Shares[0] != "shared" {
		t.Errorf("expected IPC$ filtered and [shared] kept, got %v", resp.Sessions[0].Shares)
	}
	if resp.OpenFiles[0].Username != "alice" || resp.OpenFiles[0].Filename != "team/report.docx" {
		t.Errorf("unexpected open file entry: %+v", resp.OpenFiles[0])
	}
}

func TestValidateDisconnectRequest(t *testing.T) {
	sessions := []SMBSessionInfo{
		{PID: "245", Username: "alice", ClientIP: "192.168.1.50"},
	}

	mode, target, err := validateDisconnectRequest(disconnectSMBSessionRequest{PID: "245"}, sessions)
	if err != nil || mode != "pid" || target != "245" {
		t.Fatalf("expected valid pid disconnect, got mode=%q target=%q err=%v", mode, target, err)
	}

	mode, target, err = validateDisconnectRequest(disconnectSMBSessionRequest{ClientIP: "192.168.1.50"}, sessions)
	if err != nil || mode != "ip" || target != "192.168.1.50" {
		t.Fatalf("expected valid ip disconnect, got mode=%q target=%q err=%v", mode, target, err)
	}

	// Reject PID 1, unknown PID, command injection in PID/IP
	for _, bad := range []disconnectSMBSessionRequest{
		{},
		{PID: "1"},
		{PID: "999"},
		{PID: "245; rm -rf /"},
		{ClientIP: "192.168.1.50; id"},
	} {
		if _, _, err := validateDisconnectRequest(bad, sessions); err == nil {
			t.Errorf("expected error for invalid request %+v", bad)
		}
	}
}

func TestParseAuditLine_FailureEvents(t *testing.T) {
	deniedLine := "2026-12-17T14:30:00.123456+09:00 fh-samba smbd_audit: SMB_AUDIT|alice|192.168.1.50|DESKTOP|shared|openat|fail (Permission denied)|r|/data/shared/secret.txt"
	entry, err := parseAuditLine(deniedLine)
	if err != nil {
		t.Fatalf("expected denied openat to be parsed, got err: %v", err)
	}
	if !entry.Failed || entry.ErrorReason != "Permission denied" || entry.FilePath != "/data/shared/secret.txt" {
		t.Errorf("unexpected failed entry: %+v", entry)
	}

	enoentLine := "2026-12-17T14:30:00.123456+09:00 fh-samba smbd_audit: SMB_AUDIT|alice|192.168.1.50|DESKTOP|shared|openat|fail (No such file or directory)|r|/data/shared/desktop.ini"
	if _, err := parseAuditLine(enoentLine); err == nil {
		t.Errorf("expected benign ENOENT failure to be skipped")
	}
}
