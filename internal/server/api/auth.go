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

func (s *Server) handleRegister(w http.ResponseWriter, r *http.Request) {
	if !s.allowRate(r) {
		writeError(w, http.StatusTooManyRequests, syncproto.CodeRateLimited, "too many authentication requests")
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

	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL", "failed to secure password")
		return
	}
	user, err := s.store.CreateUser(r.Context(), email, hash)
	if errors.Is(err, store.ErrUserExists) {
		writeError(w, http.StatusConflict, syncproto.CodeConflict, "an account with this email already exists")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL", "failed to create account")
		return
	}

	s.issueSessionResponse(w, r, user, req.DeviceID, http.StatusCreated)
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if !s.allowRate(r) {
		writeError(w, http.StatusTooManyRequests, syncproto.CodeRateLimited, "too many authentication requests")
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

	user, err := s.store.GetUserByEmail(r.Context(), email)
	if errors.Is(err, store.ErrNotFound) {
		// Execute Argon2id work against a dummy hash to reduce timing oracle on non-existent emails.
		_ = auth.VerifyPassword(req.Password, dummyArgonHash)
		writeError(w, http.StatusUnauthorized, syncproto.CodeUnauthorized, "invalid email or password")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL", "failed to load account")
		return
	}
	if !auth.VerifyPassword(req.Password, user.PasswordHash) {
		writeError(w, http.StatusUnauthorized, syncproto.CodeUnauthorized, "invalid email or password")
		return
	}

	s.issueSessionResponse(w, r, user, req.DeviceID, http.StatusOK)
}

func (s *Server) handleRefresh(w http.ResponseWriter, r *http.Request) {
	if !s.allowRate(r) {
		writeError(w, http.StatusTooManyRequests, syncproto.CodeRateLimited, "too many authentication requests")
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
		writeError(w, http.StatusInternalServerError, "INTERNAL", "failed to generate refresh token")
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
		writeError(w, http.StatusInternalServerError, "INTERNAL", "failed to rotate session")
		return
	}

	user, err := s.store.GetUserByID(r.Context(), sess.UserID)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusUnauthorized, syncproto.CodeUnauthorized, "account not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL", "failed to load account")
		return
	}
	access, expMs, err := s.tokens.IssueAccessToken(user.ID, sess.DeviceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL", "failed to issue access token")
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
	if !s.allowRate(r) {
		writeError(w, http.StatusTooManyRequests, syncproto.CodeRateLimited, "too many authentication requests")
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
			writeError(w, http.StatusInternalServerError, "INTERNAL", "failed to revoke session")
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
		writeError(w, http.StatusInternalServerError, "INTERNAL", "failed to generate refresh token")
		return
	}
	expRefreshMs := time.Now().UTC().Add(auth.RefreshTokenTTL).UnixMilli()
	if _, err := s.store.CreateSession(r.Context(), user.ID, deviceID, auth.HashOpaqueToken(refreshRaw), expRefreshMs); err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL", "failed to create session")
		return
	}
	access, expMs, err := s.tokens.IssueAccessToken(user.ID, deviceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL", "failed to issue access token")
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
