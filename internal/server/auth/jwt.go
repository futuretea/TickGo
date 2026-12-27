package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	// AccessTokenTTL is the lifetime of a short-lived HS256 JWT access token.
	AccessTokenTTL = 15 * time.Minute
	// RefreshTokenTTL is the lifetime of a rotating opaque refresh token.
	RefreshTokenTTL = 30 * 24 * time.Hour
)

// Claims contains the authenticated subject and device bound to an access JWT.
type Claims struct {
	Subject  string `json:"sub"`
	DeviceID string `json:"dev"`
	IssuedAt int64  `json:"iat"`
	Expires  int64  `json:"exp"`
}

type jwtHeader struct {
	Alg string `json:"alg"`
	Typ string `json:"typ"`
}

// TokenManager issues and validates HS256 access JWTs.
type TokenManager struct {
	secret []byte
	nowFn  func() time.Time
}

// NewTokenManager constructs a TokenManager requiring a signing key of at least 32 bytes.
func NewTokenManager(secret []byte, nowFn func() time.Time) (*TokenManager, error) {
	if len(secret) < 32 {
		return nil, errors.New("JWT signing secret must be at least 32 bytes")
	}
	if nowFn == nil {
		nowFn = time.Now
	}
	keyCopy := make([]byte, len(secret))
	copy(keyCopy, secret)
	return &TokenManager{secret: keyCopy, nowFn: nowFn}, nil
}

// IssueAccessToken signs a new HS256 JWT valid for AccessTokenTTL.
func (m *TokenManager) IssueAccessToken(userID, deviceID string) (token string, expiresAtMs int64, err error) {
	if userID == "" {
		return "", 0, errors.New("userID cannot be empty")
	}
	now := m.nowFn().UTC()
	exp := now.Add(AccessTokenTTL)

	hdrBytes, err := json.Marshal(jwtHeader{Alg: "HS256", Typ: "JWT"})
	if err != nil {
		return "", 0, err
	}
	payloadBytes, err := json.Marshal(Claims{
		Subject:  userID,
		DeviceID: deviceID,
		IssuedAt: now.Unix(),
		Expires:  exp.Unix(),
	})
	if err != nil {
		return "", 0, err
	}

	signingInput := base64.RawURLEncoding.EncodeToString(hdrBytes) + "." + base64.RawURLEncoding.EncodeToString(payloadBytes)
	sig := m.sign(signingInput)
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(sig), exp.UnixMilli(), nil
}

// VerifyAccessToken validates signature, algorithm, and expiration of a bearer JWT.
func (m *TokenManager) VerifyAccessToken(token string) (Claims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return Claims{}, errors.New("malformed token")
	}
	hdrBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return Claims{}, errors.New("invalid token header encoding")
	}
	var hdr jwtHeader
	if err := json.Unmarshal(hdrBytes, &hdr); err != nil {
		return Claims{}, errors.New("invalid token header JSON")
	}
	if hdr.Alg != "HS256" || hdr.Typ != "JWT" {
		return Claims{}, errors.New("unsupported token algorithm")
	}

	gotSig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return Claims{}, errors.New("invalid token signature encoding")
	}
	expectedSig := m.sign(parts[0] + "." + parts[1])
	if !hmac.Equal(gotSig, expectedSig) {
		return Claims{}, errors.New("invalid token signature")
	}

	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return Claims{}, errors.New("invalid token payload encoding")
	}
	var claims Claims
	if err := json.Unmarshal(payloadBytes, &claims); err != nil {
		return Claims{}, errors.New("invalid token payload JSON")
	}
	if claims.Subject == "" {
		return Claims{}, errors.New("token missing subject")
	}
	nowUnix := m.nowFn().UTC().Unix()
	if claims.Expires <= nowUnix {
		return Claims{}, errors.New("token expired")
	}
	return claims, nil
}

func (m *TokenManager) sign(input string) []byte {
	mac := hmac.New(sha256.New, m.secret)
	mac.Write([]byte(input))
	return mac.Sum(nil)
}

// GenerateOpaqueToken generates a 256-bit cryptographically random URL-safe token.
func GenerateOpaqueToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate random token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// HashOpaqueToken returns the hex-encoded SHA-256 digest stored in the database.
func HashOpaqueToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}
