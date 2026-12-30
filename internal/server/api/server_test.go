package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/futuretea/tickgo/internal/server/store"
	"github.com/futuretea/tickgo/internal/syncproto"
)

var testSecret = []byte("0123456789abcdef0123456789abcdef")

type failingPingStore struct {
	*store.Store
	pingErr error
}

func (f failingPingStore) Ping(context.Context) error { return f.pingErr }

func newTestServer(t *testing.T, allowReg bool) (*Server, *store.Store) {
	t.Helper()
	st, err := store.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatalf("open server store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	srv, err := New(st, Config{
		Version:           "0.1.0-test",
		AllowRegistration: allowReg,
		JWTSecret:         testSecret,
		DisableRateLimit:  true,
	})
	if err != nil {
		t.Fatalf("api.New: %v", err)
	}
	return srv, st
}

func doJSON(t *testing.T, h http.Handler, method, path, bearer string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode body: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestHealthzOKAndError(t *testing.T) {
	srv, st := newTestServer(t, true)
	rec := doJSON(t, srv, http.MethodGet, "/healthz", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}

	failSrv, err := New(failingPingStore{Store: st, pingErr: errors.New("db down")}, Config{
		Version:   "0.1.0-test",
		JWTSecret: testSecret,
	})
	if err != nil {
		t.Fatalf("api.New failing store: %v", err)
	}
	rec2 := doJSON(t, failSrv, http.MethodGet, "/healthz", "", nil)
	if rec2.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", rec2.Code)
	}
}

func TestAuthRegisterLoginRefreshReuseAndDisable(t *testing.T) {
	// Registration disabled returns 403
	closedSrv, _ := newTestServer(t, false)
	recClosed := doJSON(t, closedSrv, http.MethodPost, "/api/v1/auth/register", "", syncproto.AuthCredentialsRequest{
		Email: "a@example.com", Password: "password123", DeviceID: "dev-1",
	})
	if recClosed.Code != http.StatusForbidden {
		t.Fatalf("closed register status = %d, want 403", recClosed.Code)
	}

	srv, _ := newTestServer(t, true)
	recReg := doJSON(t, srv, http.MethodPost, "/api/v1/auth/register", "", syncproto.AuthCredentialsRequest{
		Email: "User@Example.com", Password: "password123", DeviceID: "dev-1",
	})
	if recReg.Code != http.StatusCreated {
		t.Fatalf("register status = %d body=%s", recReg.Code, recReg.Body.String())
	}
	var regResp syncproto.AuthResponse
	_ = json.Unmarshal(recReg.Body.Bytes(), &regResp)
	if regResp.AccessToken == "" || regResp.RefreshToken == "" || regResp.User.Email != "user@example.com" {
		t.Fatalf("unexpected register response: %+v", regResp)
	}

	// Wrong password rejected
	recBad := doJSON(t, srv, http.MethodPost, "/api/v1/auth/login", "", syncproto.AuthCredentialsRequest{
		Email: "user@example.com", Password: "wrong-password", DeviceID: "dev-1",
	})
	if recBad.Code != http.StatusUnauthorized {
		t.Fatalf("bad login status = %d, want 401", recBad.Code)
	}

	// Refresh missing deviceId must be rejected (P1-2)
	recNoDev := doJSON(t, srv, http.MethodPost, "/api/v1/auth/refresh", "", syncproto.AuthRefreshRequest{
		RefreshToken: regResp.RefreshToken,
	})
	if recNoDev.Code != http.StatusUnauthorized {
		t.Fatalf("refresh without deviceId status = %d, want 401", recNoDev.Code)
	}

	// Valid refresh rotates refresh token
	recRef1 := doJSON(t, srv, http.MethodPost, "/api/v1/auth/refresh", "", syncproto.AuthRefreshRequest{
		RefreshToken: regResp.RefreshToken, DeviceID: "dev-1",
	})
	if recRef1.Code != http.StatusOK {
		t.Fatalf("refresh 1 status = %d body=%s", recRef1.Code, recRef1.Body.String())
	}
	var ref1 syncproto.AuthResponse
	_ = json.Unmarshal(recRef1.Body.Bytes(), &ref1)
	if ref1.RefreshToken == regResp.RefreshToken {
		t.Fatal("expected rotated refresh token")
	}

	// Replaying old refresh token revokes the entire session family
	recReplay := doJSON(t, srv, http.MethodPost, "/api/v1/auth/refresh", "", syncproto.AuthRefreshRequest{
		RefreshToken: regResp.RefreshToken, DeviceID: "dev-1",
	})
	if recReplay.Code != http.StatusUnauthorized {
		t.Fatalf("replay status = %d, want 401", recReplay.Code)
	}
	// Now even the previously issued ref1 token must be revoked!
	recAfterReuse := doJSON(t, srv, http.MethodPost, "/api/v1/auth/refresh", "", syncproto.AuthRefreshRequest{
		RefreshToken: ref1.RefreshToken, DeviceID: "dev-1",
	})
	if recAfterReuse.Code != http.StatusUnauthorized {
		t.Fatalf("expected entire family revoked after reuse, got %d", recAfterReuse.Code)
	}
}

func TestSyncTenantIsolationLWWResyncAndWSWakeup(t *testing.T) {
	srv, st := newTestServer(t, true)
	httpSrv := httptest.NewServer(srv)
	defer httpSrv.Close()

	// Register User A (two devices) and User B (one device)
	var userADev1, userADev2, userB syncproto.AuthResponse
	recA1 := doJSON(t, srv, http.MethodPost, "/api/v1/auth/register", "", syncproto.AuthCredentialsRequest{
		Email: "alice@example.com", Password: "password123", DeviceID: "dev-a1",
	})
	_ = json.Unmarshal(recA1.Body.Bytes(), &userADev1)

	recA2 := doJSON(t, srv, http.MethodPost, "/api/v1/auth/login", "", syncproto.AuthCredentialsRequest{
		Email: "alice@example.com", Password: "password123", DeviceID: "dev-a2",
	})
	_ = json.Unmarshal(recA2.Body.Bytes(), &userADev2)

	recB := doJSON(t, srv, http.MethodPost, "/api/v1/auth/register", "", syncproto.AuthCredentialsRequest{
		Email: "bob@example.com", Password: "password123", DeviceID: "dev-b1",
	})
	_ = json.Unmarshal(recB.Body.Bytes(), &userB)

	// Connect User A's dev-a2 to WebSocket wakeup channel
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	wsURL := "ws" + strings.TrimPrefix(httpSrv.URL, "http") + "/api/v1/sync/ws"
	wsConn, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": []string{"Bearer " + userADev2.AccessToken}},
	})
	if err != nil {
		t.Fatalf("websocket dial failed: %v", err)
	}
	defer func() { _ = wsConn.CloseNow() }()

	// Both Alice and Bob push the EXACT SAME entity ID -> strict tenant isolation!
	sharedID := "01900000-0000-7000-8000-000000000001"
	recPushA := doJSON(t, srv, http.MethodPost, "/api/v1/sync/push", userADev1.AccessToken, syncproto.PushRequest{
		DeviceID: "dev-a1",
		Changes: []syncproto.ChangeRecord{{
			EntityType:      syncproto.EntityTask,
			EntityID:        sharedID,
			UpdatedAtMs:     1000,
			UpdatedByDevice: "dev-a1",
			Payload:         json.RawMessage(`{"id":"` + sharedID + `","title":"Alice Secret"}`),
		}},
	})
	if recPushA.Code != http.StatusOK {
		t.Fatalf("Alice push failed: %d %s", recPushA.Code, recPushA.Body.String())
	}

	// dev-a2 must receive wakeup frame over WebSocket
	_, wsBytes, err := wsConn.Read(ctx)
	if err != nil {
		t.Fatalf("expected WS wakeup frame: %v", err)
	}
	var wake syncproto.WakeupMessage
	if err := json.Unmarshal(wsBytes, &wake); err != nil || wake.Type != "sync_needed" || wake.ServerSeq <= 0 {
		t.Fatalf("unexpected wakeup message: %s", string(wsBytes))
	}

	// Bob pushes same ID with higher timestamp -> must NOT affect Alice
	recPushB := doJSON(t, srv, http.MethodPost, "/api/v1/sync/push", userB.AccessToken, syncproto.PushRequest{
		DeviceID: "dev-b1",
		Changes: []syncproto.ChangeRecord{{
			EntityType:      syncproto.EntityTask,
			EntityID:        sharedID,
			UpdatedAtMs:     9999,
			UpdatedByDevice: "dev-b1",
			Payload:         json.RawMessage(`{"id":"` + sharedID + `","title":"Bob Task"}`),
		}},
	})
	if recPushB.Code != http.StatusOK {
		t.Fatalf("Bob push failed: %d", recPushB.Code)
	}

	// Alice pulls and sees ONLY "Alice Secret"
	recPullA := doJSON(t, srv, http.MethodGet, "/api/v1/sync/pull?after_seq=0", userADev2.AccessToken, nil)
	var pullA syncproto.PullResponse
	_ = json.Unmarshal(recPullA.Body.Bytes(), &pullA)
	if len(pullA.Changes) != 1 || !strings.Contains(string(pullA.Changes[0].Payload), "Alice Secret") {
		t.Fatalf("tenant isolation violated! Alice pulled: %+v", pullA)
	}

	// Stale push by Alice (older timestamp) is rejected cleanly
	recStale := doJSON(t, srv, http.MethodPost, "/api/v1/sync/push", userADev2.AccessToken, syncproto.PushRequest{
		DeviceID: "dev-a2",
		Changes: []syncproto.ChangeRecord{{
			EntityType:      syncproto.EntityTask,
			EntityID:        sharedID,
			UpdatedAtMs:     500,
			UpdatedByDevice: "dev-a2",
			Payload:         json.RawMessage(`{"id":"` + sharedID + `","title":"Stale Overwrite"}`),
		}},
	})
	var staleResp syncproto.PushResponse
	_ = json.Unmarshal(recStale.Body.Bytes(), &staleResp)
	if len(staleResp.RejectedStale) != 1 || len(staleResp.AcceptedIDs) != 0 {
		t.Fatalf("expected stale push rejected, got %+v", staleResp)
	}

	// Cursor behind min_available_seq triggers 409 RESYNC_REQUIRED
	if err := st.SetMinAvailableSeq(context.Background(), 100); err != nil {
		t.Fatalf("SetMinAvailableSeq: %v", err)
	}
	recResync := doJSON(t, srv, http.MethodGet, "/api/v1/sync/pull?after_seq=1", userADev2.AccessToken, nil)
	if recResync.Code != http.StatusConflict {
		t.Fatalf("stale cursor status = %d, want 409", recResync.Code)
	}

	// Full snapshot pull (full=1) succeeds and clamps NextSeq >= min_available_seq
	recFull := doJSON(t, srv, http.MethodGet, "/api/v1/sync/pull?after_seq=0&full=1", userADev2.AccessToken, nil)
	if recFull.Code != http.StatusOK {
		t.Fatalf("full pull status = %d body=%s", recFull.Code, recFull.Body.String())
	}
	var fullResp syncproto.PullResponse
	_ = json.Unmarshal(recFull.Body.Bytes(), &fullResp)
	if fullResp.NextSeq < 100 {
		t.Fatalf("expected full pull final NextSeq >= 100, got %d", fullResp.NextSeq)
	}

	// Logout evicts live WebSocket connection immediately (P1-5)
	recLogout := doJSON(t, srv, http.MethodPost, "/api/v1/auth/logout", "", syncproto.AuthLogoutRequest{
		RefreshToken: userADev2.RefreshToken,
	})
	if recLogout.Code != http.StatusNoContent {
		t.Fatalf("logout status = %d, want 204", recLogout.Code)
	}
	readCtx, readCancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer readCancel()
	if _, _, err := wsConn.Read(readCtx); err == nil {
		t.Fatal("expected WS connection to be closed after logout")
	}
}

func TestTrustProxyUsesRightmostXFF(t *testing.T) {
	trusted, err := newTrustedProxyMatcher(true, nil)
	if err != nil {
		t.Fatalf("newTrustedProxyMatcher(true): %v", err)
	}
	untrusted, err := newTrustedProxyMatcher(false, nil)
	if err != nil {
		t.Fatalf("newTrustedProxyMatcher(false): %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", nil)
	req.RemoteAddr = "127.0.0.1:45678"
	req.Header.Set("X-Forwarded-For", "10.0.0.1, 203.0.113.9")

	if got := trusted.clientIP(req); got != "203.0.113.9" {
		t.Fatalf("clientIP(trustProxy=true) = %q, want rightmost 203.0.113.9", got)
	}
	if got := untrusted.clientIP(req); got != "127.0.0.1" {
		t.Fatalf("clientIP(trustProxy=false) = %q, want 127.0.0.1", got)
	}

	// Multi-header X-Forwarded-For (e.g., HAProxy option forwardfor) must pick the last header line.
	multiReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", nil)
	multiReq.RemoteAddr = "127.0.0.1:45678"
	multiReq.Header.Add("X-Forwarded-For", "10.0.0.1")
	multiReq.Header.Add("X-Forwarded-For", "198.51.100.42")
	if got := trusted.clientIP(multiReq); got != "198.51.100.42" {
		t.Fatalf("clientIP(multi-header XFF) = %q, want 198.51.100.42", got)
	}
}

type faultyAuthStore struct {
	*store.Store
	getUserErr  error
	getEmailErr error
	pushErr     error
	pullErr     error
}

func (f faultyAuthStore) GetUserByEmail(ctx context.Context, email string) (store.User, error) {
	if f.getEmailErr != nil {
		return store.User{}, f.getEmailErr
	}
	return f.Store.GetUserByEmail(ctx, email)
}

func (f faultyAuthStore) GetUserByID(ctx context.Context, id string) (store.User, error) {
	if f.getUserErr != nil {
		return store.User{}, f.getUserErr
	}
	return f.Store.GetUserByID(ctx, id)
}

func (f faultyAuthStore) ApplyPush(ctx context.Context, userID string, changes []syncproto.ChangeRecord) (syncproto.PushResponse, error) {
	if f.pushErr != nil {
		return syncproto.PushResponse{}, f.pushErr
	}
	return f.Store.ApplyPush(ctx, userID, changes)
}

func (f faultyAuthStore) PullChanges(ctx context.Context, userID string, afterSeq int64, limit int, fullSnapshot bool) (syncproto.PullResponse, error) {
	if f.pullErr != nil {
		return syncproto.PullResponse{}, f.pullErr
	}
	return f.Store.PullChanges(ctx, userID, afterSeq, limit, fullSnapshot)
}

func assertAPIErrorStatus(t *testing.T, rec *httptest.ResponseRecorder, wantStatus int, wantCode string) {
	t.Helper()
	if rec.Code != wantStatus {
		t.Fatalf("status = %d, want %d (body=%s)", rec.Code, wantStatus, rec.Body.String())
	}
	var apiErr syncproto.APIError
	if err := json.Unmarshal(rec.Body.Bytes(), &apiErr); err != nil {
		t.Fatalf("unmarshal error body %q: %v", rec.Body.String(), err)
	}
	if apiErr.Code != wantCode {
		t.Fatalf("error code = %q, want %q (body=%s)", apiErr.Code, wantCode, rec.Body.String())
	}
}

func TestDeletedUserRejectedAcrossSyncAndDBErrorsReturn500(t *testing.T) {
	t.Run("DeletedUserSyncEndpointsReturn401", func(t *testing.T) {
		srv, st := newTestServer(t, true)
		defer srv.Close()
		httpSrv := httptest.NewServer(srv)
		defer httpSrv.Close()

		recReg := doJSON(t, srv, http.MethodPost, "/api/v1/auth/register", "", syncproto.AuthCredentialsRequest{
			Email: "deleted@example.com", Password: "password123", DeviceID: "dev-1",
		})
		if recReg.Code != http.StatusCreated {
			t.Fatalf("register status = %d", recReg.Code)
		}
		var authResp syncproto.AuthResponse
		if err := json.Unmarshal(recReg.Body.Bytes(), &authResp); err != nil {
			t.Fatalf("decode register: %v", err)
		}

		// Seed 1 synced task and raise min_available_seq so stale-cursor path is also exercised.
		recSeed := doJSON(t, srv, http.MethodPost, "/api/v1/sync/push", authResp.AccessToken, syncproto.PushRequest{
			DeviceID: "dev-1",
			Changes: []syncproto.ChangeRecord{{
				EntityType:      syncproto.EntityTask,
				EntityID:        "task-1",
				UpdatedAtMs:     1000,
				UpdatedByDevice: "dev-1",
				Payload:         json.RawMessage(`{"id":"task-1","title":"Before delete"}`),
			}},
		})
		if recSeed.Code != http.StatusOK {
			t.Fatalf("seed push status = %d", recSeed.Code)
		}
		if err := st.SetMinAvailableSeq(context.Background(), 100); err != nil {
			t.Fatalf("SetMinAvailableSeq: %v", err)
		}
		if _, err := st.DeleteUser(context.Background(), "deleted@example.com"); err != nil {
			t.Fatalf("DeleteUser: %v", err)
		}

		// 1) Non-empty push -> 401 (never 500 FK error)
		recPush := doJSON(t, srv, http.MethodPost, "/api/v1/sync/push", authResp.AccessToken, syncproto.PushRequest{
			DeviceID: "dev-1",
			Changes: []syncproto.ChangeRecord{{
				EntityType:      syncproto.EntityTask,
				EntityID:        "task-2",
				UpdatedAtMs:     2000,
				UpdatedByDevice: "dev-1",
				Payload:         json.RawMessage(`{"id":"task-2","title":"After delete"}`),
			}},
		})
		assertAPIErrorStatus(t, recPush, http.StatusUnauthorized, syncproto.CodeUnauthorized)

		// 2) Empty push -> 401 (never 200)
		recEmptyPush := doJSON(t, srv, http.MethodPost, "/api/v1/sync/push", authResp.AccessToken, syncproto.PushRequest{
			DeviceID: "dev-1",
			Changes:  []syncproto.ChangeRecord{},
		})
		assertAPIErrorStatus(t, recEmptyPush, http.StatusUnauthorized, syncproto.CodeUnauthorized)

		// 3) Incremental pull, full=1 pull, and stale-cursor pull -> all 401 (never 200 empty snapshot or 409)
		for _, path := range []string{
			"/api/v1/sync/pull?after_seq=0",
			"/api/v1/sync/pull?after_seq=0&full=1",
			"/api/v1/sync/pull?after_seq=1",
		} {
			recPull := doJSON(t, srv, http.MethodGet, path, authResp.AccessToken, nil)
			assertAPIErrorStatus(t, recPull, http.StatusUnauthorized, syncproto.CodeUnauthorized)
		}

		// 4) WebSocket upgrade -> 401 (never 101)
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		wsURL := "ws" + strings.TrimPrefix(httpSrv.URL, "http") + "/api/v1/sync/ws"
		conn, resp, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
			HTTPHeader: http.Header{"Authorization": []string{"Bearer " + authResp.AccessToken}},
		})
		if err == nil {
			_ = conn.CloseNow()
			t.Fatal("expected WS dial for deleted user to fail with 401, but upgrade succeeded")
		}
		if resp == nil || resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("WS dial status = %v (err=%v), want 401", resp, err)
		}
	})

	t.Run("ConcurrentDeleteTOCTOUMapsStoreErrNotFoundTo401", func(t *testing.T) {
		srv, st := newTestServer(t, true)
		defer srv.Close()

		recReg := doJSON(t, srv, http.MethodPost, "/api/v1/auth/register", "", syncproto.AuthCredentialsRequest{
			Email: "toctou@example.com", Password: "password123", DeviceID: "dev-1",
		})
		var authResp syncproto.AuthResponse
		_ = json.Unmarshal(recReg.Body.Bytes(), &authResp)

		toctouSrv, err := New(faultyAuthStore{
			Store:   st,
			pushErr: store.ErrNotFound,
			pullErr: store.ErrNotFound,
		}, Config{Version: "0.1.0-test", JWTSecret: testSecret, DisableRateLimit: true})
		if err != nil {
			t.Fatalf("api.New TOCTOU store: %v", err)
		}
		defer toctouSrv.Close()

		recPush := doJSON(t, toctouSrv, http.MethodPost, "/api/v1/sync/push", authResp.AccessToken, syncproto.PushRequest{
			DeviceID: "dev-1",
			Changes:  []syncproto.ChangeRecord{},
		})
		assertAPIErrorStatus(t, recPush, http.StatusUnauthorized, syncproto.CodeUnauthorized)

		recPull := doJSON(t, toctouSrv, http.MethodGet, "/api/v1/sync/pull?after_seq=0&full=1", authResp.AccessToken, nil)
		assertAPIErrorStatus(t, recPull, http.StatusUnauthorized, syncproto.CodeUnauthorized)
	})

	t.Run("TransientDBErrorOnGetUserByIDReturns500Not401", func(t *testing.T) {
		srv, st := newTestServer(t, true)
		defer srv.Close()

		recReg := doJSON(t, srv, http.MethodPost, "/api/v1/auth/register", "", syncproto.AuthCredentialsRequest{
			Email: "dbdown@example.com", Password: "password123", DeviceID: "dev-1",
		})
		var authResp syncproto.AuthResponse
		_ = json.Unmarshal(recReg.Body.Bytes(), &authResp)

		errSrv, err := New(faultyAuthStore{
			Store:      st,
			getUserErr: errors.New("database is locked"),
		}, Config{Version: "0.1.0-test", JWTSecret: testSecret, DisableRateLimit: true})
		if err != nil {
			t.Fatalf("api.New error store: %v", err)
		}
		defer errSrv.Close()
		httpSrv := httptest.NewServer(errSrv)
		defer httpSrv.Close()

		recPush := doJSON(t, errSrv, http.MethodPost, "/api/v1/sync/push", authResp.AccessToken, syncproto.PushRequest{
			DeviceID: "dev-1",
			Changes:  []syncproto.ChangeRecord{},
		})
		assertAPIErrorStatus(t, recPush, http.StatusInternalServerError, "INTERNAL")

		recPull := doJSON(t, errSrv, http.MethodGet, "/api/v1/sync/pull?after_seq=0", authResp.AccessToken, nil)
		assertAPIErrorStatus(t, recPull, http.StatusInternalServerError, "INTERNAL")

		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		wsURL := "ws" + strings.TrimPrefix(httpSrv.URL, "http") + "/api/v1/sync/ws"
		conn, resp, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
			HTTPHeader: http.Header{"Authorization": []string{"Bearer " + authResp.AccessToken}},
		})
		if err == nil {
			_ = conn.CloseNow()
			t.Fatal("expected WS dial on DB error to fail with 500")
		}
		if resp == nil || resp.StatusCode != http.StatusInternalServerError {
			t.Fatalf("WS dial status = %v (err=%v), want 500", resp, err)
		}

		recRef := doJSON(t, errSrv, http.MethodPost, "/api/v1/auth/refresh", "", syncproto.AuthRefreshRequest{
			RefreshToken: authResp.RefreshToken,
			DeviceID:     "dev-1",
		})
		assertAPIErrorStatus(t, recRef, http.StatusInternalServerError, "INTERNAL")

		// Contrast: store.ErrNotFound during refresh account lookup must still return 401 UNAUTHORIZED.
		recReg2 := doJSON(t, srv, http.MethodPost, "/api/v1/auth/register", "", syncproto.AuthCredentialsRequest{
			Email: "vanished-refresh@example.com", Password: "password123", DeviceID: "dev-2",
		})
		var authResp2 syncproto.AuthResponse
		_ = json.Unmarshal(recReg2.Body.Bytes(), &authResp2)
		notFoundSrv, err := New(faultyAuthStore{
			Store:      st,
			getUserErr: store.ErrNotFound,
		}, Config{Version: "0.1.0-test", JWTSecret: testSecret, DisableRateLimit: true})
		if err != nil {
			t.Fatalf("api.New not-found store: %v", err)
		}
		defer notFoundSrv.Close()
		recRefNotFound := doJSON(t, notFoundSrv, http.MethodPost, "/api/v1/auth/refresh", "", syncproto.AuthRefreshRequest{
			RefreshToken: authResp2.RefreshToken,
			DeviceID:     "dev-2",
		})
		assertAPIErrorStatus(t, recRefNotFound, http.StatusUnauthorized, syncproto.CodeUnauthorized)

		// Login: transient DB error on GetUserByEmail MUST return 500 INTERNAL (never 401),
		// while store.ErrNotFound MUST still return 401 UNAUTHORIZED.
		loginErrSrv, err := New(faultyAuthStore{
			Store:       st,
			getEmailErr: errors.New("database is locked"),
		}, Config{Version: "0.1.0-test", JWTSecret: testSecret, DisableRateLimit: true})
		if err != nil {
			t.Fatalf("api.New login error store: %v", err)
		}
		defer loginErrSrv.Close()
		recLoginDBErr := doJSON(t, loginErrSrv, http.MethodPost, "/api/v1/auth/login", "", syncproto.AuthCredentialsRequest{
			Email: "dbdown@example.com", Password: "password123", DeviceID: "dev-1",
		})
		assertAPIErrorStatus(t, recLoginDBErr, http.StatusInternalServerError, "INTERNAL")

		recLoginNotFound := doJSON(t, srv, http.MethodPost, "/api/v1/auth/login", "", syncproto.AuthCredentialsRequest{
			Email: "nobody@example.com", Password: "password123", DeviceID: "dev-1",
		})
		assertAPIErrorStatus(t, recLoginNotFound, http.StatusUnauthorized, syncproto.CodeUnauthorized)

		recLoginOK := doJSON(t, srv, http.MethodPost, "/api/v1/auth/login", "", syncproto.AuthCredentialsRequest{
			Email: "dbdown@example.com", Password: "password123", DeviceID: "dev-1",
		})
		if recLoginOK.Code != http.StatusOK {
			t.Fatalf("valid login status = %d, want 200 (body=%s)", recLoginOK.Code, recLoginOK.Body.String())
		}
	})
}

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func (b *lockedBuffer) Reset() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf.Reset()
}

func TestStructuredDiagnosticLoggingAndRedaction(t *testing.T) {
	t.Run("Logs500ErrorsWithoutLeakingSecretsOrRawQuery", func(t *testing.T) {
		srv, st := newTestServer(t, true)
		defer srv.Close()

		const secretPassword = "super-secret-password-999"
		const secretPayloadTitle = "TopSecretTaskPayloadTitleXYZ"
		const secretQueryToken = "leak-query-secret-42"

		recReg := doJSON(t, srv, http.MethodPost, "/api/v1/auth/register", "", syncproto.AuthCredentialsRequest{
			Email: "logcheck@example.com", Password: secretPassword, DeviceID: "dev-log-1",
		})
		if recReg.Code != http.StatusCreated {
			t.Fatalf("register status = %d", recReg.Code)
		}
		var authResp syncproto.AuthResponse
		if err := json.Unmarshal(recReg.Body.Bytes(), &authResp); err != nil {
			t.Fatalf("decode register: %v", err)
		}

		var logBuf bytes.Buffer
		logger := slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelInfo}))
		errSrv, err := New(faultyAuthStore{
			Store:       st,
			getEmailErr: errors.New("database is locked"),
			pushErr:     errors.New("disk I/O error"),
			pullErr:     errors.New("sqlite busy"),
		}, Config{
			Version:          "0.1.0-test",
			JWTSecret:        testSecret,
			DisableRateLimit: true,
			Logger:           logger,
		})
		if err != nil {
			t.Fatalf("api.New errSrv: %v", err)
		}
		defer errSrv.Close()

		recLogin := doJSON(t, errSrv, http.MethodPost, "/api/v1/auth/login?token="+secretQueryToken, "", syncproto.AuthCredentialsRequest{
			Email: "logcheck@example.com", Password: secretPassword, DeviceID: "dev-log-1",
		})
		assertAPIErrorStatus(t, recLogin, http.StatusInternalServerError, "INTERNAL")

		recPush := doJSON(t, errSrv, http.MethodPost, "/api/v1/sync/push?token="+secretQueryToken, authResp.AccessToken, syncproto.PushRequest{
			DeviceID: "dev-log-1",
			Changes: []syncproto.ChangeRecord{{
				EntityType:      syncproto.EntityTask,
				EntityID:        "task-secret-1",
				UpdatedAtMs:     1000,
				UpdatedByDevice: "dev-log-1",
				Payload:         json.RawMessage(`{"id":"task-secret-1","title":"` + secretPayloadTitle + `"}`),
			}},
		})
		assertAPIErrorStatus(t, recPush, http.StatusInternalServerError, "INTERNAL")

		recPull := doJSON(t, errSrv, http.MethodGet, "/api/v1/sync/pull?after_seq=0&token="+secretQueryToken, authResp.AccessToken, nil)
		assertAPIErrorStatus(t, recPull, http.StatusInternalServerError, "INTERNAL")

		logs := logBuf.String()
		for _, want := range []string{"level=ERROR", "database is locked", "disk I/O error", "sqlite busy"} {
			if !strings.Contains(logs, want) {
				t.Fatalf("expected logs to contain %q, got:\n%s", want, logs)
			}
		}
		for _, forbidden := range []string{secretPassword, authResp.AccessToken, authResp.RefreshToken, secretPayloadTitle, secretQueryToken, "Bearer "} {
			if strings.Contains(logs, forbidden) {
				t.Fatalf("logs leaked sensitive value %q:\n%s", forbidden, logs)
			}
		}
	})

	t.Run("LogsTokenReuseWarningWithoutTokenPlaintext", func(t *testing.T) {
		st, err := store.Open(context.Background(), ":memory:")
		if err != nil {
			t.Fatalf("open store: %v", err)
		}
		defer st.Close()

		var logBuf bytes.Buffer
		logger := slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelInfo}))
		srv, err := New(st, Config{
			Version:           "0.1.0-test",
			AllowRegistration: true,
			JWTSecret:         testSecret,
			DisableRateLimit:  true,
			Logger:            logger,
		})
		if err != nil {
			t.Fatalf("api.New: %v", err)
		}
		defer srv.Close()

		recReg := doJSON(t, srv, http.MethodPost, "/api/v1/auth/register", "", syncproto.AuthCredentialsRequest{
			Email: "reuse@example.com", Password: "password123", DeviceID: "dev-reuse",
		})
		var regResp syncproto.AuthResponse
		_ = json.Unmarshal(recReg.Body.Bytes(), &regResp)

		recRef1 := doJSON(t, srv, http.MethodPost, "/api/v1/auth/refresh", "", syncproto.AuthRefreshRequest{
			RefreshToken: regResp.RefreshToken, DeviceID: "dev-reuse",
		})
		if recRef1.Code != http.StatusOK {
			t.Fatalf("first refresh status = %d", recRef1.Code)
		}
		var ref1Resp syncproto.AuthResponse
		_ = json.Unmarshal(recRef1.Body.Bytes(), &ref1Resp)

		logBuf.Reset()
		recReplay := doJSON(t, srv, http.MethodPost, "/api/v1/auth/refresh", "", syncproto.AuthRefreshRequest{
			RefreshToken: regResp.RefreshToken, DeviceID: "dev-reuse",
		})
		assertAPIErrorStatus(t, recReplay, http.StatusUnauthorized, syncproto.CodeUnauthorized)

		logs := logBuf.String()
		for _, want := range []string{"level=WARN", regResp.User.ID, "dev-reuse", "reuse"} {
			if !strings.Contains(logs, want) {
				t.Fatalf("expected token reuse WARN log containing %q, got:\n%s", want, logs)
			}
		}
		for _, forbidden := range []string{regResp.RefreshToken, ref1Resp.RefreshToken, regResp.AccessToken, ref1Resp.AccessToken} {
			if strings.Contains(logs, forbidden) {
				t.Fatalf("token reuse log leaked secret %q:\n%s", forbidden, logs)
			}
		}
	})

	t.Run("Healthz200SilentAtInfoAnd503LogsError", func(t *testing.T) {
		st, err := store.Open(context.Background(), ":memory:")
		if err != nil {
			t.Fatalf("open store: %v", err)
		}
		defer st.Close()

		var infoBuf bytes.Buffer
		srv, err := New(st, Config{
			Version:          "0.1.0-test",
			JWTSecret:        testSecret,
			DisableRateLimit: true,
			Logger:           slog.New(slog.NewTextHandler(&infoBuf, &slog.HandlerOptions{Level: slog.LevelInfo})),
		})
		if err != nil {
			t.Fatalf("api.New: %v", err)
		}
		defer srv.Close()

		recOK := doJSON(t, srv, http.MethodGet, "/healthz", "", nil)
		if recOK.Code != http.StatusOK {
			t.Fatalf("healthz status = %d, want 200", recOK.Code)
		}
		if infoBuf.Len() != 0 {
			t.Fatalf("expected healthy /healthz to emit no INFO logs, got:\n%s", infoBuf.String())
		}

		var errBuf bytes.Buffer
		failSrv, err := New(failingPingStore{Store: st, pingErr: errors.New("ping timeout")}, Config{
			Version:   "0.1.0-test",
			JWTSecret: testSecret,
			Logger:    slog.New(slog.NewTextHandler(&errBuf, &slog.HandlerOptions{Level: slog.LevelInfo})),
		})
		if err != nil {
			t.Fatalf("api.New failing: %v", err)
		}
		defer failSrv.Close()

		recFail := doJSON(t, failSrv, http.MethodGet, "/healthz", "", nil)
		if recFail.Code != http.StatusServiceUnavailable {
			t.Fatalf("degraded healthz status = %d, want 503", recFail.Code)
		}
		if !strings.Contains(errBuf.String(), "level=ERROR") || !strings.Contains(errBuf.String(), "ping timeout") {
			t.Fatalf("expected degraded /healthz ERROR log with ping timeout, got:\n%s", errBuf.String())
		}
	})

	t.Run("RateLimitEmitsSingleWarnAndWSUpgradePassesThroughHijacker", func(t *testing.T) {
		st, err := store.Open(context.Background(), ":memory:")
		if err != nil {
			t.Fatalf("open store: %v", err)
		}
		defer st.Close()

		var logBuf lockedBuffer
		srv, err := New(st, Config{
			Version:           "0.1.0-test",
			AllowRegistration: true,
			JWTSecret:         testSecret,
			DisableRateLimit:  false,
			Logger:            slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelInfo})),
		})
		if err != nil {
			t.Fatalf("api.New: %v", err)
		}
		defer srv.Close()

		recReg := doJSON(t, srv, http.MethodPost, "/api/v1/auth/register", "", syncproto.AuthCredentialsRequest{
			Email: "wslog@example.com", Password: "password123", DeviceID: "dev-ws-1",
		})
		if recReg.Code != http.StatusCreated {
			t.Fatalf("register status = %d", recReg.Code)
		}
		var regResp syncproto.AuthResponse
		_ = json.Unmarshal(recReg.Body.Bytes(), &regResp)

		// Verify real WebSocket upgrade & wakeup works through the logging ResponseWriter wrapper.
		httpSrv := httptest.NewServer(srv)
		defer httpSrv.Close()

		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		wsURL := "ws" + strings.TrimPrefix(httpSrv.URL, "http") + "/api/v1/sync/ws"
		wsConn, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
			HTTPHeader: http.Header{"Authorization": []string{"Bearer " + regResp.AccessToken}},
		})
		if err != nil {
			t.Fatalf("WS dial through logging wrapper failed: %v", err)
		}
		defer wsConn.CloseNow()

		// Exhaust auth rate limiter (burst=12) using zero-Argon2id /auth/logout calls so CPU load cannot refill tokens.
		for i := 0; i < 12; i++ {
			_ = doJSON(t, srv, http.MethodPost, "/api/v1/auth/logout", "", syncproto.AuthLogoutRequest{})
		}
		logBuf.Reset()
		rec429 := doJSON(t, srv, http.MethodPost, "/api/v1/auth/logout", "", syncproto.AuthLogoutRequest{})
		assertAPIErrorStatus(t, rec429, http.StatusTooManyRequests, syncproto.CodeRateLimited)
		if got := strings.Count(logBuf.String(), "level=WARN"); got != 1 {
			t.Fatalf("expected exactly 1 WARN log for a single 429 response, got %d:\n%s", got, logBuf.String())
		}
		if strings.Contains(logBuf.String(), regResp.AccessToken) {
			t.Fatalf("logs leaked access token:\n%s", logBuf.String())
		}
	})
}
