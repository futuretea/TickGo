package syncproto

// Error codes returned by the self-hosted sync server.
const (
	CodeUnauthorized         = "UNAUTHORIZED"
	CodeRegistrationDisabled = "REGISTRATION_DISABLED"
	CodeRateLimited          = "RATE_LIMITED"
	CodeResyncRequired       = "RESYNC_REQUIRED"
	CodeInvalidInput         = "INVALID_INPUT"
	CodeConflict             = "CONFLICT"
)

// APIError is the uniform JSON error envelope returned by the server.
type APIError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// UserInfo identifies an authenticated user without exposing credentials.
type UserInfo struct {
	ID    string `json:"id"`
	Email string `json:"email"`
}

// AuthCredentialsRequest is used by POST /api/v1/auth/register and /api/v1/auth/login.
type AuthCredentialsRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	DeviceID string `json:"deviceId"`
}

// AuthRefreshRequest rotates a refresh token for a fresh token pair.
type AuthRefreshRequest struct {
	RefreshToken string `json:"refreshToken"`
	DeviceID     string `json:"deviceId"`
}

// AuthLogoutRequest revokes the supplied refresh token session.
type AuthLogoutRequest struct {
	RefreshToken string `json:"refreshToken"`
}

// AuthResponse returns a newly issued short-lived access JWT and opaque refresh token.
type AuthResponse struct {
	AccessToken  string   `json:"accessToken"`
	RefreshToken string   `json:"refreshToken"`
	ExpiresAtMs  int64    `json:"expiresAtMs"`
	User         UserInfo `json:"user"`
}

// ValidEntityType reports whether t is a supported syncable entity type.
func ValidEntityType(t EntityType) bool {
	switch t {
	case EntityList, EntityTask, EntitySubtask, EntityTag, EntityTaskTag, EntityFocusSession:
		return true
	default:
		return false
	}
}
