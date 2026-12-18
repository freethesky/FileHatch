package handlers

import (
	"testing"
	"time"
)

func TestComputeSessionStatusAndDuration(t *testing.T) {
	now := time.Now()
	created := now.Add(-2 * time.Hour)
	lastAct := now.Add(-10 * time.Minute)
	future := now.Add(22 * time.Hour)
	past := now.Add(-5 * time.Minute)
	revoked := now.Add(-30 * time.Minute)

	if st := computeSessionStatus(now, future, nil); st != "active" {
		t.Errorf("expected active, got %q", st)
	}
	if st := computeSessionStatus(now, past, nil); st != "expired" {
		t.Errorf("expected expired, got %q", st)
	}
	if st := computeSessionStatus(now, future, &revoked); st != "revoked" {
		t.Errorf("expected revoked, got %q", st)
	}

	dur := computeSessionDurationSeconds(now, created, lastAct, future, &revoked)
	if dur != int64((90 * time.Minute).Seconds()) {
		t.Errorf("expected 5400s for revoked session, got %d", dur)
	}
}

func TestRevokedTokenCache(t *testing.T) {
	tid := generateSessionTokenID()
	if tid == "" {
		t.Fatal("expected non-empty token id")
	}
	if IsSessionRevoked(nil, tid) {
		t.Fatal("fresh token should not be revoked")
	}
	MarkTokenRevoked(tid)
	if !IsSessionRevoked(nil, tid) {
		t.Fatal("marked token should be immediately detected as revoked")
	}
}
