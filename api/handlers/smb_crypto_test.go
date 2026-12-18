package handlers

import (
	"testing"
)

func TestNewSMBCrypto_RoundTrip(t *testing.T) {
	t.Setenv("SMB_ENCRYPTION_KEY", "12345678901234567890123456789012")
	t.Setenv("FH_CONFIG_PATH", t.TempDir())

	configDir := t.TempDir()
	sc, err := NewSMBCrypto(configDir)
	if err != nil {
		t.Fatalf("NewSMBCrypto() unexpected error: %v", err)
	}

	if err := sc.SaveUser("alice", "s3cr3t-pass"); err != nil {
		t.Fatalf("SaveUser() unexpected error: %v", err)
	}

	users, err := sc.LoadUsers()
	if err != nil {
		t.Fatalf("LoadUsers() unexpected error: %v", err)
	}
	if users["alice"] != "s3cr3t-pass" {
		t.Fatalf("LoadUsers()[alice] = %q, want %q", users["alice"], "s3cr3t-pass")
	}

	if err := sc.RemoveUser("alice"); err != nil {
		t.Fatalf("RemoveUser() unexpected error: %v", err)
	}
	users, err = sc.LoadUsers()
	if err != nil {
		t.Fatalf("LoadUsers() after remove unexpected error: %v", err)
	}
	if _, exists := users["alice"]; exists {
		t.Fatal("expected alice to be removed")
	}
}
