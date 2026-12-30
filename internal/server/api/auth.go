package api

import (
	"errors"
	"net/http"
	"time"

	"github.com/futuretea/tickgo/internal/server/auth"
	"github.com/futuretea/tickgo/internal/server/store"
	"github.com/futuretea/tickgo/internal/syncproto"
)

const maxAuthBodyBytes = 16 * 1024

func (s *Server) hashPasswordBounded(password string) (hash string, acquired bool, err error) {
	select {
	case s.kdfSem <- struct{}{}:
		defer func() { <-s.kdfSem }()
	default:
		return "", false, nil
	}
	hash, err = s.hashPasswordFn(password)
	return hash, true, err
}

func (s *Server) verifyPasswordBounded(password, encoded string) (matched, acquired bool) {
	select {
	case s.kdfSem <- struct{}{}:
		defer func() { <-s.kdfSem }()
	default:
		return false, false
	}
	return s.verifyPasswordFn(password, encoded), true
}

func (s *Server) handleRegister(w http.ResponseWriter, r *http.Request) {
	if !s.allowAuthIPRate(r) {
		writeRateLimited(w, rateLimitRetryAfterSeconds, "too many authentication requests")
		return
	}
	if !s.cfg.AllowRegistration {
		writeError(w, http.StatusForbidden, syncproto.CodeRegistrationDisabled, "registration is disabled on this server")
		return
	}

	var req syncproto.AuthCredentialsRequest
	if err := decodeJSONBody(w, r, maxAuthBodyBytes, &req); err != nil {
		writeError(w, http.StatusBadRequest, syncproto.CodeInvalidInput, err.Error())
		return
	}
	email, err := auth.NormalizeEmail(req.Email)
	if err != nil {
		writeError(w, http.StatusBadRequest, syncproto.CodeInvalidInput, err.Error())
		return
	}
	if err := auth.ValidatePassword(req.Password); err != nil {
		writeError(w, http.StatusBadRequest, syncproto.CodeInvalidInput, err.Error())
		return
	}
	if req.DeviceID == "" || len(req.DeviceID) > 128 {
		writeError(w, http.StatusBadRequest, syncproto.CodeInvalidInput, "deviceId is required")
		return
	}

	hash, acquired, err := s.hashPasswordBounded(req.Password)
	if !acquired {
		writeRateLimited(w, kdfBusyRetryAfterSeconds, "server busy; too many authentication requests")
		return
	}
	if err != nil {
		s.writeInternalError(w, r, "auth_hash_password", "failed to secure password", err)
		return
	}
	user, err := s.store.CreateUser(r.Context(), email, hash)
	if errors.Is(err, store.ErrUserExists) {
		writeError(w, http.StatusConflict, syncproto.CodeConflict, "an account with this email already exists")
		return
	}
	if err != nil {
		s.writeInternalError(w, r, "auth_create_user", "failed to create account", err)
		return
	}

	s.issueSessionResponse(w, r, user, req.DeviceID, http.StatusCreated)
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if !s.allowAuthIPRate(r) {
		writeRateLimited(w, rateLimitRetryAfterSeconds, "too many authentication requests")
		return
	}
	var req syncproto.AuthCredentialsRequest
	if err := decodeJSONBody(w, r, maxAuthBodyBytes, &req); err != nil {
		writeError(w, http.StatusBadRequest, syncproto.CodeInvalidInput, err.Error())
		return
	}
	email, err := auth.NormalizeEmail(req.Email)
	if err != nil || req.Password == "" || req.DeviceID == "" || len(req.DeviceID) > 128 {
		writeError(w, http.StatusUnauthorized, syncproto.CodeUnauthorized, "invalid email or password")
		return
	}
	if !s.allowLoginEmailRate(email) {
		writeRateLimited(w, rateLimitRetryAfterSeconds, "too many authentication requests")
		return
	}

	user, err := s.store.GetUserByEmail(r.Context(), email)
	if errors.Is(err, store.ErrNotFound) {
		// Execute Argon2id work against a dummy hash under the same concurrency cap to avoid timing/OOM oracles.
		if _, acquired := s.verifyPasswordBounded(req.Password, dummyArgonHash); !acquired {
			writeRateLimited(w, kdfBusyRetryAfterSeconds, "server busy; too many authentication requests")
			return
		}
		writeError(w, http.StatusUnauthorized, syncproto.CodeUnauthorized, "invalid email or password")
		return
	}
	if err != nil {
		s.writeInternalError(w, r, "auth_login_lookup", "failed to load account", err)
		return
	}
	matched, acquired := s.verifyPasswordBounded(req.Password, user.PasswordHash)
	if !acquired {
		writeRateLimited(w, kdfBusyRetryAfterSeconds, "server busy; too many authentication requests")
		return
	}
	if !matched {
		writeError(w, http.StatusUnauthorized, syncproto.CodeUnauthorized, "invalid email or password")
		return
	}

	s.issueSessionResponse(w, r, user, req.DeviceID, http.StatusOK)
}

func (s *Server) handleRefresh(w http.ResponseWriter, r *http.Request) {
	if !s.allowAuthIPRate(r) {
		writeRateLimited(w, rateLimitRetryAfterSeconds, "too many authentication requests")
		return
	}
	var req syncproto.AuthRefreshRequest
	if err := decodeJSONBody(w, r, maxAuthBodyBytes, &req); err != nil {
		writeError(w, http.StatusBadRequest, syncproto.CodeInvalidInput, err.Error())
		return
	}
	if req.RefreshToken == "" || req.DeviceID == "" || len(req.DeviceID) > 128 {
		writeError(w, http.StatusUnauthorized, syncproto.CodeUnauthorized, "refresh token and deviceId are required")
		return
	}

	newRefresh, err := auth.GenerateOpaqueToken()
	if err != nil {
		s.writeInternalError(w, r, "auth_refresh_generate_token", "failed to generate refresh token", err)
		return
	}
	now := time.Now().UTC()
	sess, err := s.store.RotateSession(
		r.Context(),
		auth.HashOpaqueToken(req.RefreshToken),
		auth.HashOpaqueToken(newRefresh),
		req.DeviceID,
		now.UnixMilli(),
		now.Add(auth.RefreshTokenTTL).UnixMilli(),
	)
	if errors.Is(err, store.ErrTokenReuse) {
		s.logger.Warn(
			"refresh token reuse detected; session family revoked",
			"user_id", sess.UserID,
			"device_id", sess.DeviceID,
			"client_ip", s.clientIP(r),
		)
		if sess.UserID != "" {
			s.hub.Disconnect(sess.UserID, sess.DeviceID)
		}
		writeError(w, http.StatusUnauthorized, syncproto.CodeUnauthorized, "session expired or revoked")
		return
	}
	if errors.Is(err, store.ErrInvalidSession) {
		writeError(w, http.StatusUnauthorized, syncproto.CodeUnauthorized, "session expired or revoked")
		return
	}
	if err != nil {
		s.writeInternalError(w, r, "auth_refresh_rotate", "failed to rotate session", err)
		return
	}

	user, err := s.store.GetUserByID(r.Context(), sess.UserID)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusUnauthorized, syncproto.CodeUnauthorized, "account not found")
		return
	}
	if err != nil {
		s.writeInternalError(w, r, "auth_refresh_lookup_user", "failed to load account", err)
		return
	}
	access, expMs, err := s.tokens.IssueAccessToken(user.ID, sess.DeviceID)
	if err != nil {
		s.writeInternalError(w, r, "auth_refresh_issue_access", "failed to issue access token", err)
		return
	}
	writeJSON(w, http.StatusOK, syncproto.AuthResponse{
		AccessToken:  access,
		RefreshToken: newRefresh,
		ExpiresAtMs:  expMs,
		User:         syncproto.UserInfo{ID: user.ID, Email: user.Email},
	})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if !s.allowAuthIPRate(r) {
		writeRateLimited(w, rateLimitRetryAfterSeconds, "too many authentication requests")
		return
	}
	var req syncproto.AuthLogoutRequest
	if err := decodeJSONBody(w, r, maxAuthBodyBytes, &req); err != nil {
		writeError(w, http.StatusBadRequest, syncproto.CodeInvalidInput, err.Error())
		return
	}
	if req.RefreshToken != "" {
		userID, deviceID, err := s.store.RevokeSessionByHash(r.Context(), auth.HashOpaqueToken(req.RefreshToken))
		if err != nil {
			s.writeInternalError(w, r, "auth_logout_revoke", "failed to revoke session", err)
			return
		}
		if userID != "" {
			s.hub.Disconnect(userID, deviceID)
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) issueSessionResponse(w http.ResponseWriter, r *http.Request, user store.User, deviceID string, status int) {
	refreshRaw, err := auth.GenerateOpaqueToken()
	if err != nil {
		s.writeInternalError(w, r, "auth_session_generate_token", "failed to generate refresh token", err)
		return
	}
	expRefreshMs := time.Now().UTC().Add(auth.RefreshTokenTTL).UnixMilli()
	if _, err := s.store.CreateSession(r.Context(), user.ID, deviceID, auth.HashOpaqueToken(refreshRaw), expRefreshMs); err != nil {
		s.writeInternalError(w, r, "auth_session_create", "failed to create session", err)
		return
	}
	access, expMs, err := s.tokens.IssueAccessToken(user.ID, deviceID)
	if err != nil {
		s.writeInternalError(w, r, "auth_session_issue_access", "failed to issue access token", err)
		return
	}
	writeJSON(w, status, syncproto.AuthResponse{
		AccessToken:  access,
		RefreshToken: refreshRaw,
		ExpiresAtMs:  expMs,
		User:         syncproto.UserInfo{ID: user.ID, Email: user.Email},
	})
}

// Valid PHC format hash used only to equalize login timing on unknown accounts.
const dummyArgonHash = "$argon2id$v=19$m=65536,t=3,p=2$AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
