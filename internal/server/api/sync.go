package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/futuretea/tickgo/internal/server/auth"
	"github.com/futuretea/tickgo/internal/server/hub"
	"github.com/futuretea/tickgo/internal/server/store"
	"github.com/futuretea/tickgo/internal/syncproto"
)

const maxSyncPushBodyBytes = 4 * 1024 * 1024

var errUnauthorized = errors.New("unauthorized")

func (s *Server) authenticateRequest(r *http.Request) (auth.Claims, error) {
	header := r.Header.Get("Authorization")
	if !strings.HasPrefix(header, "Bearer ") {
		return auth.Claims{}, errUnauthorized
	}
	token := strings.TrimSpace(strings.TrimPrefix(header, "Bearer "))
	if token == "" {
		return auth.Claims{}, errUnauthorized
	}
	claims, err := s.tokens.VerifyAccessToken(token)
	if err != nil {
		return auth.Claims{}, errUnauthorized
	}
	if _, err := s.store.GetUserByID(r.Context(), claims.Subject); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return auth.Claims{}, errUnauthorized
		}
		return auth.Claims{}, err
	}
	return claims, nil
}

func (s *Server) authenticateOrWriteError(w http.ResponseWriter, r *http.Request) (auth.Claims, bool) {
	claims, err := s.authenticateRequest(r)
	if err == nil {
		return claims, true
	}
	if errors.Is(err, errUnauthorized) {
		writeError(w, http.StatusUnauthorized, syncproto.CodeUnauthorized, "unauthorized")
		return auth.Claims{}, false
	}
	s.writeInternalError(w, r, "auth_verify_user", "authentication check failed", err)
	return auth.Claims{}, false
}

func (s *Server) handleSyncPush(w http.ResponseWriter, r *http.Request) {
	if !s.allowSyncIPRate(r) {
		writeRateLimited(w, rateLimitRetryAfterSeconds, "too many sync requests")
		return
	}
	claims, ok := s.authenticateOrWriteError(w, r)
	if !ok {
		return
	}
	if !s.allowSyncUserRate(claims.Subject) {
		writeRateLimited(w, rateLimitRetryAfterSeconds, "too many sync requests")
		return
	}

	var req syncproto.PushRequest
	if err := decodeJSONBody(w, r, maxSyncPushBodyBytes, &req); err != nil {
		writeError(w, http.StatusBadRequest, syncproto.CodeInvalidInput, err.Error())
		return
	}

	res, err := s.store.ApplyPush(r.Context(), claims.Subject, req.Changes)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusUnauthorized, syncproto.CodeUnauthorized, "unauthorized")
		return
	}
	if errors.Is(err, store.ErrInvalidInput) {
		writeError(w, http.StatusBadRequest, syncproto.CodeInvalidInput, err.Error())
		return
	}
	if err != nil {
		s.writeInternalError(w, r, "sync_push", "sync push failed", err)
		return
	}

	if len(res.AcceptedIDs) > 0 && s.hub != nil {
		excludeDev := claims.DeviceID
		if excludeDev == "" {
			excludeDev = req.DeviceID
		}
		s.hub.NotifyUser(claims.Subject, excludeDev, res.LatestServerSeq)
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleSyncPull(w http.ResponseWriter, r *http.Request) {
	if !s.allowSyncIPRate(r) {
		writeRateLimited(w, rateLimitRetryAfterSeconds, "too many sync requests")
		return
	}
	claims, ok := s.authenticateOrWriteError(w, r)
	if !ok {
		return
	}
	if !s.allowSyncUserRate(claims.Subject) {
		writeRateLimited(w, rateLimitRetryAfterSeconds, "too many sync requests")
		return
	}

	afterSeq, err := parseOptionalInt64Query(r, "after_seq", 0)
	if err != nil || afterSeq < 0 {
		writeError(w, http.StatusBadRequest, syncproto.CodeInvalidInput, "invalid after_seq")
		return
	}
	limit, err := parseOptionalInt64Query(r, "limit", store.DefaultPullLimit)
	if err != nil || limit < 1 {
		writeError(w, http.StatusBadRequest, syncproto.CodeInvalidInput, "invalid limit")
		return
	}

	fullSnapshot := r.URL.Query().Get("full") == "1" || r.URL.Query().Get("full") == "true"

	res, err := s.store.PullChanges(r.Context(), claims.Subject, afterSeq, int(limit), fullSnapshot)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusUnauthorized, syncproto.CodeUnauthorized, "unauthorized")
		return
	}
	if errors.Is(err, store.ErrResyncRequired) {
		writeError(w, http.StatusConflict, syncproto.CodeResyncRequired, "sync cursor expired; full resync required")
		return
	}
	if err != nil {
		s.writeInternalError(w, r, "sync_pull", "pull failed", err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleSyncWS(w http.ResponseWriter, r *http.Request) {
	if !s.allowSyncIPRate(r) {
		writeRateLimited(w, rateLimitRetryAfterSeconds, "too many sync requests")
		return
	}
	claims, ok := s.authenticateOrWriteError(w, r)
	if !ok {
		return
	}
	if !s.allowSyncUserRate(claims.Subject) {
		writeRateLimited(w, rateLimitRetryAfterSeconds, "too many sync requests")
		return
	}

	// Bound WS lifetime to both server graceful shutdown and the access JWT's expiration timestamp,
	// and atomically enforce per-user/global caps before HTTP 101 protocol upgrade.
	wsCtx, cancel := context.WithDeadline(s.shutdownCtx, time.Unix(claims.Expires, 0))
	client, unregister, ok := s.hub.TryRegister(claims.Subject, claims.DeviceID, cancel)
	if !ok {
		cancel()
		writeRateLimited(w, rateLimitRetryAfterSeconds, "too many active websocket connections")
		return
	}
	defer unregister()
	defer cancel()

	// AuthTimeout set in ServeHTTP remains active across websocket.Accept error writes and 101 flush;
	// Go net/http's Hijack() atomically clears the hijacked net.Conn deadlines after flushing 101.
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		s.logger.Warn(
			"websocket accept failed",
			"user_id", claims.Subject,
			"device_id", claims.DeviceID,
			"client_ip", s.clientIP(r),
			"err", err,
		)
		return
	}
	defer func() { _ = conn.CloseNow() }()
	serveWSConn(wsCtx, cancel, conn, client)
}

func serveWSConn(wsCtx context.Context, cancel context.CancelFunc, conn *websocket.Conn, client *hub.Client) {
	go func() {
		defer cancel()
		for {
			if _, _, err := conn.Read(wsCtx); err != nil {
				return
			}
		}
	}()

	pingTicker := time.NewTicker(30 * time.Second)
	defer pingTicker.Stop()

	for {
		select {
		case <-wsCtx.Done():
			return
		case msg, ok := <-client.Send:
			if !ok {
				return
			}
			b, err := json.Marshal(msg)
			if err != nil {
				continue
			}
			writeCtx, writeCancel := context.WithTimeout(wsCtx, 5*time.Second)
			err = conn.Write(writeCtx, websocket.MessageText, b)
			writeCancel()
			if err != nil {
				return
			}
		case <-pingTicker.C:
			pingCtx, pingCancel := context.WithTimeout(wsCtx, 5*time.Second)
			err := conn.Ping(pingCtx)
			pingCancel()
			if err != nil {
				return
			}
		}
	}
}

func parseOptionalInt64Query(r *http.Request, key string, fallback int64) (int64, error) {
	raw := r.URL.Query().Get(key)
	if raw == "" {
		return fallback, nil
	}
	return strconv.ParseInt(raw, 10, 64)
}
