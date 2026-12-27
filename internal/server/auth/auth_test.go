package auth

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"
)

func TestPasswordHashAndVerify(t *testing.T) {
	hash, err := HashPassword("correct horse battery staple")
	if err != nil {
		t.Fatalf("HashPassword failed: %v", err)
	}
	if !VerifyPassword("correct horse battery staple", hash) {
		t.Fatal("expected valid password to verify")
	}
	if VerifyPassword("wrong password", hash) {
		t.Fatal("expected wrong password to fail verification")
	}
	if _, err := HashPassword("short"); err == nil {
		t.Fatal("expected short password to fail validation")
	}
}

func TestNormalizeEmail(t *testing.T) {
	got, err := NormalizeEmail("  User@Example.COM ")
	if err != nil || got != "user@example.com" {
		t.Fatalf("NormalizeEmail = (%q, %v), want user@example.com", got, err)
	}
	for _, bad := range []string{"", "no-at", "a@b", "a@b.", "a @example.com", "a@b@c.com"} {
		if _, err := NormalizeEmail(bad); err == nil {
			t.Errorf("expected %q to fail validation", bad)
		}
	}
}

func TestJWTIssueVerifyTamperAndExpiry(t *testing.T) {
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	secret := []byte("0123456789abcdef0123456789abcdef")

	tm, err := NewTokenManager(secret, func() time.Time { return now })
	if err != nil {
		t.Fatalf("NewTokenManager: %v", err)
	}

	tok, expMs, err := tm.IssueAccessToken("user-123", "dev-abc")
	if err != nil || expMs <= now.UnixMilli() {
		t.Fatalf("IssueAccessToken = (%q, %d, %v)", tok, expMs, err)
	}

	claims, err := tm.VerifyAccessToken(tok)
	if err != nil {
		t.Fatalf("VerifyAccessToken failed: %v", err)
	}
	if claims.Subject != "user-123" || claims.DeviceID != "dev-abc" {
		t.Fatalf("unexpected claims: %+v", claims)
	}

	// Tampered payload rejected
	parts := strings.Split(tok, ".")
	tamperedPayload := base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"admin","dev":"dev-abc","iat":1,"exp":9999999999}`))
	if _, err := tm.VerifyAccessToken(parts[0] + "." + tamperedPayload + "." + parts[2]); err == nil {
		t.Fatal("expected tampered token to be rejected")
	}

	// alg:none rejected
	noneHdr := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","typ":"JWT"}`))
	if _, err := tm.VerifyAccessToken(noneHdr + "." + parts[1] + "."); err == nil {
		t.Fatal("expected alg:none token to be rejected")
	}

	// Expired token rejected
	now = now.Add(AccessTokenTTL + time.Second)
	if _, err := tm.VerifyAccessToken(tok); err == nil {
		t.Fatal("expected expired token to be rejected")
	}
}

func TestRateLimiterEnforcesBurstAndRefill(t *testing.T) {
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	rl := NewRateLimiter(60, 2, func() time.Time { return now })

	if !rl.Allow("1.2.3.4") || !rl.Allow("1.2.3.4") {
		t.Fatal("expected first 2 requests within burst to pass")
	}
	if rl.Allow("1.2.3.4") {
		t.Fatal("expected 3rd immediate request to be rate-limited")
	}
	now = now.Add(2 * time.Second)
	if !rl.Allow("1.2.3.4") {
		t.Fatal("expected token refill after 2s")
	}
}

func TestRateLimiterSaturationDoesNotResetExistingBuckets(t *testing.T) {
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	rl := NewRateLimiter(60, 1, func() time.Time { return now })
	rl.maxKeys = 3

	// Exhaust attacker bucket
	if !rl.Allow("attacker") {
		t.Fatal("first request should pass")
	}
	if rl.Allow("attacker") {
		t.Fatal("second immediate request must be denied")
	}

	// Fill table to capacity with fresh spoofed keys
	_ = rl.Allow("spoof-1")
	_ = rl.Allow("spoof-2")

	// Additional unknown key fails closed AND attacker's exhausted bucket is NOT wiped
	if rl.Allow("spoof-3") {
		t.Fatal("expected unknown key to fail closed under saturation")
	}
	if rl.Allow("attacker") {
		t.Fatal("expected existing exhausted bucket to remain throttled")
	}
}
