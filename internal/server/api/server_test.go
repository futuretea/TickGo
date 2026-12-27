package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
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
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", nil)
	req.RemoteAddr = "127.0.0.1:45678"
	req.Header.Set("X-Forwarded-For", "10.0.0.1, 203.0.113.9")

	if got := clientIP(req, true); got != "203.0.113.9" {
		t.Fatalf("clientIP(trustProxy=true) = %q, want rightmost 203.0.113.9", got)
	}
	if got := clientIP(req, false); got != "127.0.0.1" {
		t.Fatalf("clientIP(trustProxy=false) = %q, want 127.0.0.1", got)
	}

	// Multi-header X-Forwarded-For (e.g., HAProxy option forwardfor) must pick the last header line.
	multiReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", nil)
	multiReq.RemoteAddr = "127.0.0.1:45678"
	multiReq.Header.Add("X-Forwarded-For", "10.0.0.1")
	multiReq.Header.Add("X-Forwarded-For", "198.51.100.42")
	if got := clientIP(multiReq, true); got != "198.51.100.42" {
		t.Fatalf("clientIP(multi-header XFF) = %q, want 198.51.100.42", got)
	}
}
