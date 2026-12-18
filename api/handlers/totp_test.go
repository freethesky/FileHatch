package handlers

import (
	"testing"
)

func TestNewTOTPHandler_InitializesWithKeyring(t *testing.T) {
	t.Setenv("TOTP_ENCRYPTION_KEY", "12345678901234567890123456789012")
	t.Setenv("FH_CONFIG_PATH", t.TempDir())

	h := NewTOTPHandler(nil, nil)
	if h == nil {
		t.Fatal("NewTOTPHandler() returned nil")
	}
	if h.keyring == nil {
		t.Fatal("NewTOTPHandler() keyring is nil")
	}
}
