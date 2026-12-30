package api

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/futuretea/tickgo/internal/server/auth"
	"github.com/futuretea/tickgo/internal/server/store"
	"github.com/futuretea/tickgo/internal/syncproto"
)

func doJSONWithRemote(t *testing.T, h http.Handler, method, path, remoteAddr, bearer string, headers map[string]string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode body: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	if remoteAddr != "" {
		req.RemoteAddr = remoteAddr
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func assertRateLimited(t *testing.T, rec *httptest.ResponseRecorder, wantRetryAfter string) {
	t.Helper()
	assertAPIErrorStatus(t, rec, http.StatusTooManyRequests, syncproto.CodeRateLimited)
	if got := rec.Header().Get("Retry-After"); got != wantRetryAfter {
		t.Fatalf("Retry-After header = %q, want %q (body=%s)", got, wantRetryAfter, rec.Body.String())
	}
}

func TestPasswordConcurrencyLimitAndSlotRelease(t *testing.T) {
	st, err := store.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	srv, err := New(st, Config{
		Version:                "0.1.0-test",
		AllowRegistration:      true,
		JWTSecret:              testSecret,
		DisableRateLimit:       true,
		MaxPasswordConcurrency: 1,
	})
	if err != nil {
		t.Fatalf("api.New: %v", err)
	}
	defer srv.Close()

	recReg := doJSON(t, srv, http.MethodPost, "/api/v1/auth/register", "", syncproto.AuthCredentialsRequest{
		Email: "alice@example.com", Password: "password123", DeviceID: "dev-1",
	})
	if recReg.Code != http.StatusCreated {
		t.Fatalf("seed register status = %d", recReg.Code)
	}

	entered := make(chan struct{}, 2)
	release := make(chan struct{})
	var blockOnce sync.Once
	srv.verifyPasswordFn = func(password, encoded string) bool {
		blockOnce.Do(func() {
			entered <- struct{}{}
			<-release
		})
		return auth.VerifyPassword(password, encoded)
	}

	firstDone := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		firstDone <- doJSON(t, srv, http.MethodPost, "/api/v1/auth/login", "", syncproto.AuthCredentialsRequest{
			Email: "alice@example.com", Password: "password123", DeviceID: "dev-1",
		})
	}()

	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for first login to enter KDF slot")
	}

	// Concurrent login for existing user, unknown user (dummyArgonHash), and register must all fail fast with 429 + Retry-After: 1.
	recConcurrentKnown := doJSON(t, srv, http.MethodPost, "/api/v1/auth/login", "", syncproto.AuthCredentialsRequest{
		Email: "alice@example.com", Password: "password123", DeviceID: "dev-2",
	})
	assertRateLimited(t, recConcurrentKnown, "1")

	recConcurrentUnknown := doJSON(t, srv, http.MethodPost, "/api/v1/auth/login", "", syncproto.AuthCredentialsRequest{
		Email: "nobody@example.com", Password: "password123", DeviceID: "dev-3",
	})
	assertRateLimited(t, recConcurrentUnknown, "1")

	recConcurrentReg := doJSON(t, srv, http.MethodPost, "/api/v1/auth/register", "", syncproto.AuthCredentialsRequest{
		Email: "bob@example.com", Password: "password123", DeviceID: "dev-4",
	})
	assertRateLimited(t, recConcurrentReg, "1")

	close(release)
	recFirst := <-firstDone
	if recFirst.Code != http.StatusOK {
		t.Fatalf("first login status = %d, want 200", recFirst.Code)
	}

	// After slot release, normal login succeeds again.
	recAfter := doJSON(t, srv, http.MethodPost, "/api/v1/auth/login", "", syncproto.AuthCredentialsRequest{
		Email: "alice@example.com", Password: "password123", DeviceID: "dev-5",
	})
	if recAfter.Code != http.StatusOK {
		t.Fatalf("login after slot release status = %d, want 200", recAfter.Code)
	}

	// Panic during password verification must still release the KDF slot via defer.
	srv.verifyPasswordFn = func(string, string) bool { panic("simulated kdf panic") }
	func() {
		defer func() { _ = recover() }()
		_ = doJSON(t, srv, http.MethodPost, "/api/v1/auth/login", "", syncproto.AuthCredentialsRequest{
			Email: "alice@example.com", Password: "password123", DeviceID: "dev-6",
		})
	}()
	srv.verifyPasswordFn = auth.VerifyPassword
	recPostPanic := doJSON(t, srv, http.MethodPost, "/api/v1/auth/login", "", syncproto.AuthCredentialsRequest{
		Email: "alice@example.com", Password: "password123", DeviceID: "dev-7",
	})
	if recPostPanic.Code != http.StatusOK {
		t.Fatalf("login after KDF panic recovery status = %d, want 200 (slot leaked?)", recPostPanic.Code)
	}
}

func TestPerEmailLoginRateLimitAcrossDistributedIPsAndAntiEnumeration(t *testing.T) {
	st, err := store.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	srv, err := New(st, Config{
		Version:           "0.1.0-test",
		AllowRegistration: true,
		JWTSecret:         testSecret,
		DisableRateLimit:  false,
	})
	if err != nil {
		t.Fatalf("api.New: %v", err)
	}
	defer srv.Close()
	// Speed up KDF and freeze rate-limiter clock for deterministic burst testing under CI -race load.
	frozenNow := func() time.Time { return time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC) }
	srv.loginEmailLimiter = auth.NewRateLimiter(10, 6, frozenNow)
	srv.hashPasswordFn = func(pw string) (string, error) { return "fast:" + pw, nil }
	srv.verifyPasswordFn = func(pw, encoded string) bool { return encoded == "fast:"+pw }

	recReg := doJSONWithRemote(t, srv, http.MethodPost, "/api/v1/auth/register", "198.51.100.1:1000", "", nil, syncproto.AuthCredentialsRequest{
		Email: "victim@example.com", Password: "password123", DeviceID: "dev-1",
	})
	if recReg.Code != http.StatusCreated {
		t.Fatalf("register status = %d", recReg.Code)
	}

	// Exhaust per-email burst (6) from 6 distinct IPs using mixed-case email variants.
	for i := 0; i < 6; i++ {
		email := "victim@example.com"
		if i%2 == 1 {
			email = "  Victim@Example.COM "
		}
		rec := doJSONWithRemote(t, srv, http.MethodPost, "/api/v1/auth/login", fmt.Sprintf("203.0.113.%d:1234", i+1), "", nil, syncproto.AuthCredentialsRequest{
			Email: email, Password: "wrong-password", DeviceID: "dev-1",
		})
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d status = %d, want 401", i+1, rec.Code)
		}
	}
	recLimitedKnown := doJSONWithRemote(t, srv, http.MethodPost, "/api/v1/auth/login", "203.0.113.99:1234", "", nil, syncproto.AuthCredentialsRequest{
		Email: "VICTIM@example.com", Password: "password123", DeviceID: "dev-1",
	})
	assertRateLimited(t, recLimitedKnown, "5")

	// Non-existent account experiences the EXACT same per-email burst limit (no email existence oracle).
	for i := 0; i < 6; i++ {
		rec := doJSONWithRemote(t, srv, http.MethodPost, "/api/v1/auth/login", fmt.Sprintf("198.51.100.%d:1234", i+10), "", nil, syncproto.AuthCredentialsRequest{
			Email: "ghost@example.com", Password: "wrong-password", DeviceID: "dev-1",
		})
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("ghost attempt %d status = %d, want 401", i+1, rec.Code)
		}
	}
	recLimitedGhost := doJSONWithRemote(t, srv, http.MethodPost, "/api/v1/auth/login", "198.51.100.99:1234", "", nil, syncproto.AuthCredentialsRequest{
		Email: "Ghost@Example.com", Password: "wrong-password", DeviceID: "dev-1",
	})
	assertRateLimited(t, recLimitedGhost, "5")
}

func TestSlowRequestDeadlineKeepAliveReuseAndWSLongevity(t *testing.T) {
	st, err := store.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	srv, err := New(st, Config{
		Version:           "0.1.0-test",
		AllowRegistration: true,
		JWTSecret:         testSecret,
		DisableRateLimit:  true,
		AuthTimeout:       150 * time.Millisecond,
		SyncTimeout:       200 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("api.New: %v", err)
	}
	defer srv.Close()

	httpSrv := httptest.NewServer(srv)
	defer httpSrv.Close()

	// 1. Slow POST body stalls beyond AuthTimeout (150ms) and is terminated promptly.
	addr := strings.TrimPrefix(httpSrv.URL, "http://")
	rawConn, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err != nil {
		t.Fatalf("dial tcp: %v", err)
	}
	defer rawConn.Close()
	_ = rawConn.SetDeadline(time.Now().Add(3 * time.Second))

	slowReq := "POST /api/v1/auth/login HTTP/1.1\r\nHost: localhost\r\nContent-Type: application/json\r\nContent-Length: 100\r\n\r\n{\"ema"
	start := time.Now()
	if _, err := io.WriteString(rawConn, slowReq); err != nil {
		t.Fatalf("write slow request: %v", err)
	}
	respBuf := make([]byte, 512)
	n, readErr := rawConn.Read(respBuf)
	elapsed := time.Since(start)
	if elapsed > 2*time.Second {
		t.Fatalf("slow POST took %v, expected termination around 150ms", elapsed)
	}
	if readErr == nil && !strings.Contains(string(respBuf[:n]), "400") && !strings.Contains(string(respBuf[:n]), "408") {
		t.Fatalf("unexpected slow POST response: %q", string(respBuf[:n]))
	}

	// 2. Keep-Alive connection reuse after idling past previous request's AuthTimeout (150ms).
	kaConn, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err != nil {
		t.Fatalf("dial keep-alive tcp: %v", err)
	}
	defer kaConn.Close()
	_ = kaConn.SetDeadline(time.Now().Add(3 * time.Second))
	br := bufio.NewReader(kaConn)

	for attempt := 1; attempt <= 2; attempt++ {
		if _, err := io.WriteString(kaConn, "GET /healthz HTTP/1.1\r\nHost: localhost\r\nConnection: keep-alive\r\n\r\n"); err != nil {
			t.Fatalf("keep-alive request %d write: %v", attempt, err)
		}
		resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodGet})
		if err != nil {
			t.Fatalf("keep-alive request %d read: %v", attempt, err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("keep-alive request %d status = %d, want 200", attempt, resp.StatusCode)
		}
		if attempt == 1 {
			time.Sleep(220 * time.Millisecond)
		}
	}

	// 3. Upgraded WebSocket connection survives well beyond AuthTimeout (150ms) and receives wakeup frames.
	recReg := doJSON(t, srv, http.MethodPost, "/api/v1/auth/register", "", syncproto.AuthCredentialsRequest{
		Email: "ws-live@example.com", Password: "password123", DeviceID: "dev-ws",
	})
	if recReg.Code != http.StatusCreated {
		t.Fatalf("register status = %d", recReg.Code)
	}
	var regResp syncproto.AuthResponse
	_ = json.Unmarshal(recReg.Body.Bytes(), &regResp)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	wsURL := "ws" + strings.TrimPrefix(httpSrv.URL, "http") + "/api/v1/sync/ws"
	wsConn, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": []string{"Bearer " + regResp.AccessToken}},
	})
	if err != nil {
		t.Fatalf("ws dial failed: %v", err)
	}
	defer wsConn.CloseNow()

	time.Sleep(320 * time.Millisecond)
	recPush := doJSON(t, srv, http.MethodPost, "/api/v1/sync/push", regResp.AccessToken, syncproto.PushRequest{
		DeviceID: "dev-other",
		Changes: []syncproto.ChangeRecord{{
			EntityType:      syncproto.EntityTask,
			EntityID:        "task-ws-longevity",
			UpdatedAtMs:     1000,
			UpdatedByDevice: "dev-other",
			Payload:         json.RawMessage(`{"id":"task-ws-longevity","title":"Alive"}`),
		}},
	})
	if recPush.Code != http.StatusOK {
		t.Fatalf("push failed: %d", recPush.Code)
	}
	// Trigger wakeup explicitly via another device token so excludeDeviceID does not filter dev-ws.
	recLoginOther := doJSON(t, srv, http.MethodPost, "/api/v1/auth/login", "", syncproto.AuthCredentialsRequest{
		Email: "ws-live@example.com", Password: "password123", DeviceID: "dev-other",
	})
	var otherResp syncproto.AuthResponse
	_ = json.Unmarshal(recLoginOther.Body.Bytes(), &otherResp)
	recPush2 := doJSON(t, srv, http.MethodPost, "/api/v1/sync/push", otherResp.AccessToken, syncproto.PushRequest{
		DeviceID: "dev-other",
		Changes: []syncproto.ChangeRecord{{
			EntityType:      syncproto.EntityTask,
			EntityID:        "task-ws-longevity-2",
			UpdatedAtMs:     2000,
			UpdatedByDevice: "dev-other",
			Payload:         json.RawMessage(`{"id":"task-ws-longevity-2","title":"Still Alive"}`),
		}},
	})
	if recPush2.Code != http.StatusOK {
		t.Fatalf("second push failed: %d", recPush2.Code)
	}
	_, msgBytes, err := wsConn.Read(ctx)
	if err != nil {
		t.Fatalf("expected WS connection to stay alive beyond AuthTimeout and receive wakeup: %v", err)
	}
	var wake syncproto.WakeupMessage
	if err := json.Unmarshal(msgBytes, &wake); err != nil || wake.Type != "sync_needed" {
		t.Fatalf("unexpected wakeup payload: %s", string(msgBytes))
	}
}

func TestWSConnectionCapsAndFailedUpgradeReleasesSlot(t *testing.T) {
	st, err := store.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	srv, err := New(st, Config{
		Version:           "0.1.0-test",
		AllowRegistration: true,
		JWTSecret:         testSecret,
		DisableRateLimit:  true,
		MaxWSPerUser:      2,
		MaxWSTotal:        3,
	})
	if err != nil {
		t.Fatalf("api.New: %v", err)
	}
	defer srv.Close()
	srv.hashPasswordFn = func(pw string) (string, error) { return "fast:" + pw, nil }
	srv.verifyPasswordFn = func(pw, encoded string) bool { return encoded == "fast:"+pw }

	registerUser := func(email string) syncproto.AuthResponse {
		rec := doJSON(t, srv, http.MethodPost, "/api/v1/auth/register", "", syncproto.AuthCredentialsRequest{
			Email: email, Password: "password123", DeviceID: "dev-1",
		})
		if rec.Code != http.StatusCreated {
			t.Fatalf("register %s failed: %d", email, rec.Code)
		}
		var resp syncproto.AuthResponse
		_ = json.Unmarshal(rec.Body.Bytes(), &resp)
		return resp
	}

	userA := registerUser("a@example.com")
	userB := registerUser("b@example.com")
	userC := registerUser("c@example.com")

	httpSrv := httptest.NewServer(srv)
	defer httpSrv.Close()
	wsURL := "ws" + strings.TrimPrefix(httpSrv.URL, "http") + "/api/v1/sync/ws"

	// Non-WS HTTP request hitting /api/v1/sync/ws fails websocket.Accept and must release its Hub slot.
	for i := 0; i < 4; i++ {
		req, _ := http.NewRequest(http.MethodGet, httpSrv.URL+"/api/v1/sync/ws", nil)
		req.Header.Set("Authorization", "Bearer "+userA.AccessToken)
		resp, err := httpSrv.Client().Do(req)
		if err != nil {
			t.Fatalf("non-ws request %d failed: %v", i, err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode == http.StatusTooManyRequests {
			t.Fatalf("failed non-WS upgrade attempt %d leaked a Hub slot and triggered 429", i)
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	dial := func(token string) (*websocket.Conn, *http.Response, error) {
		return websocket.Dial(ctx, wsURL, &websocket.DialOptions{
			HTTPHeader: http.Header{"Authorization": []string{"Bearer " + token}},
		})
	}

	connA1, _, err := dial(userA.AccessToken)
	if err != nil {
		t.Fatalf("userA conn 1 failed: %v", err)
	}
	defer connA1.CloseNow()

	connA2, _, err := dial(userA.AccessToken)
	if err != nil {
		t.Fatalf("userA conn 2 failed: %v", err)
	}
	defer connA2.CloseNow()

	// User A 3rd connection rejected with 429 BEFORE upgrade; existing A1/A2 remain alive.
	if c, resp, err := dial(userA.AccessToken); err == nil {
		_ = c.CloseNow()
		t.Fatal("expected userA 3rd WS connection to be rejected")
	} else if resp == nil || resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("userA 3rd WS status = %v (err=%v), want 429", resp, err)
	}

	// User B takes the 3rd global slot.
	connB1, _, err := dial(userB.AccessToken)
	if err != nil {
		t.Fatalf("userB conn 1 failed: %v", err)
	}
	defer connB1.CloseNow()

	// User C exceeds global cap (3) -> 429.
	if c, resp, err := dial(userC.AccessToken); err == nil {
		_ = c.CloseNow()
		t.Fatal("expected userC WS connection to fail at global cap")
	} else if resp == nil || resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("userC WS status = %v (err=%v), want 429", resp, err)
	}

	// Existing connections are NOT evicted: verify Ping/Pong succeeds on connA1 (CloseRead pumps control frames).
	pingCtx := connA1.CloseRead(ctx)
	if err := connA1.Ping(pingCtx); err != nil {
		t.Fatalf("expected existing connA1 to stay alive after cap rejection: %v", err)
	}

	// Close connB1 and wait briefly for server read goroutine to unregister, then userC can connect.
	_ = connB1.Close(websocket.StatusNormalClosure, "bye")
	var connC1 *websocket.Conn
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		c, _, err := dial(userC.AccessToken)
		if err == nil {
			connC1 = c
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if connC1 == nil {
		t.Fatal("expected userC to connect after connB1 closed and released global slot")
	}
	defer connC1.CloseNow()

	// Concurrent dial burst for userA against remaining slots must never exceed MaxWSPerUser.
	_ = connA1.Close(websocket.StatusNormalClosure, "bye")
	_ = connA2.Close(websocket.StatusNormalClosure, "bye")
	_ = connC1.Close(websocket.StatusNormalClosure, "bye")
	drainDeadline := time.Now().Add(2 * time.Second)
	for srv.hub.ActiveCount() > 0 && time.Now().Before(drainDeadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := srv.hub.ActiveCount(); got != 0 {
		t.Fatalf("expected all closed WS connections to unregister before concurrent burst, still active=%d", got)
	}

	var (
		wg        sync.WaitGroup
		succeeded atomic.Int32
		rate429   atomic.Int32
		connsMu   sync.Mutex
		opened    []*websocket.Conn
		startCh   = make(chan struct{})
	)
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-startCh
			c, resp, err := dial(userA.AccessToken)
			if err == nil {
				succeeded.Add(1)
				connsMu.Lock()
				opened = append(opened, c)
				connsMu.Unlock()
				return
			}
			if resp != nil && resp.StatusCode == http.StatusTooManyRequests {
				rate429.Add(1)
			}
		}()
	}
	close(startCh)
	wg.Wait()
	for _, c := range opened {
		_ = c.CloseNow()
	}
	if got := int(succeeded.Load()); got != 2 {
		t.Fatalf("concurrent WS dials for userA accepted %d, want exact MaxWSPerUser=2 (429=%d)", got, rate429.Load())
	}
	if got := int(rate429.Load()); got != 4 {
		t.Fatalf("concurrent WS dials rejected with 429 = %d, want 4", got)
	}
}

func TestHealthzAndSyncRateLimitsAndSecurityHeaders(t *testing.T) {
	st, err := store.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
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
	frozenNow := func() time.Time { return time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC) }
	srv.healthLimiter = auth.NewRateLimiter(120, 60, frozenNow)
	srv.syncUserLimiter = auth.NewRateLimiter(300, 200, frozenNow)
	srv.syncIPLimiter = auth.NewRateLimiter(600, 240, frozenNow)
	srv.hashPasswordFn = func(pw string) (string, error) { return "fast:" + pw, nil }
	srv.verifyPasswordFn = func(pw, encoded string) bool { return encoded == "fast:"+pw }

	// Security headers on auth and healthz responses (S9).
	recReg := doJSONWithRemote(t, srv, http.MethodPost, "/api/v1/auth/register", "198.51.100.1:1111", "", nil, syncproto.AuthCredentialsRequest{
		Email: "syncer@example.com", Password: "password123", DeviceID: "dev-1",
	})
	if recReg.Code != http.StatusCreated {
		t.Fatalf("register status = %d", recReg.Code)
	}
	if got := recReg.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("register X-Content-Type-Options = %q, want nosniff", got)
	}
	if got := recReg.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("register Cache-Control = %q, want no-store", got)
	}
	var regResp syncproto.AuthResponse
	_ = json.Unmarshal(recReg.Body.Bytes(), &regResp)

	// Verify Cache-Control: no-store across login/refresh/logout and X-Content-Type-Options: nosniff on sync pull.
	recLogin := doJSONWithRemote(t, srv, http.MethodPost, "/api/v1/auth/login", "198.51.100.2:1111", "", nil, syncproto.AuthCredentialsRequest{
		Email: "syncer@example.com", Password: "password123", DeviceID: "dev-2",
	})
	if recLogin.Code != http.StatusOK || recLogin.Header().Get("Cache-Control") != "no-store" || recLogin.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("login headers/status mismatch: status=%d cc=%q nosniff=%q", recLogin.Code, recLogin.Header().Get("Cache-Control"), recLogin.Header().Get("X-Content-Type-Options"))
	}
	var loginResp syncproto.AuthResponse
	_ = json.Unmarshal(recLogin.Body.Bytes(), &loginResp)
	recRef := doJSONWithRemote(t, srv, http.MethodPost, "/api/v1/auth/refresh", "198.51.100.3:1111", "", nil, syncproto.AuthRefreshRequest{
		RefreshToken: loginResp.RefreshToken, DeviceID: "dev-2",
	})
	if recRef.Code != http.StatusOK || recRef.Header().Get("Cache-Control") != "no-store" || recRef.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("refresh headers/status mismatch: status=%d cc=%q nosniff=%q", recRef.Code, recRef.Header().Get("Cache-Control"), recRef.Header().Get("X-Content-Type-Options"))
	}
	var refResp syncproto.AuthResponse
	_ = json.Unmarshal(recRef.Body.Bytes(), &refResp)
	recLogout := doJSONWithRemote(t, srv, http.MethodPost, "/api/v1/auth/logout", "198.51.100.4:1111", "", nil, syncproto.AuthLogoutRequest{
		RefreshToken: refResp.RefreshToken,
	})
	if recLogout.Code != http.StatusNoContent || recLogout.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("logout headers/status mismatch: status=%d cc=%q", recLogout.Code, recLogout.Header().Get("Cache-Control"))
	}

	// /healthz burst=60 allows 60 rapid probes (comfortably > 40 install-server.sh startup probes), 61st returns 429 and emits WARN.
	logBuf.Reset()
	for i := 0; i < 60; i++ {
		rec := doJSONWithRemote(t, srv, http.MethodGet, "/healthz", "198.51.100.5:1111", "", nil, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("healthz probe %d status = %d, want 200", i+1, rec.Code)
		}
		if i == 0 && rec.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("healthz X-Content-Type-Options = %q, want nosniff", rec.Header().Get("X-Content-Type-Options"))
		}
	}
	if logBuf.String() != "" {
		t.Fatalf("expected healthy /healthz probes to stay silent at INFO, got:\n%s", logBuf.String())
	}
	recHealth429 := doJSONWithRemote(t, srv, http.MethodGet, "/healthz", "198.51.100.5:1111", "", nil, nil)
	assertRateLimited(t, recHealth429, "5")
	if !strings.Contains(logBuf.String(), "level=WARN") {
		t.Fatalf("expected /healthz 429 to emit WARN log, got:\n%s", logBuf.String())
	}

	// Authenticated sync pull allows full 200-page burst (aligning client maxPullPages=200), 201st hits syncUserLimiter 429.
	for i := 0; i < 200; i++ {
		rec := doJSONWithRemote(t, srv, http.MethodGet, "/api/v1/sync/pull?after_seq=0", "198.51.100.6:1111", regResp.AccessToken, nil, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("sync pull %d status = %d, want 200", i+1, rec.Code)
		}
	}
	recSyncUser429 := doJSONWithRemote(t, srv, http.MethodGet, "/api/v1/sync/pull?after_seq=0", "198.51.100.7:1111", regResp.AccessToken, nil, nil)
	assertRateLimited(t, recSyncUser429, "5")

	// Unauthenticated flood on /api/v1/sync/pull hits syncIPLimiter after burst=240.
	for i := 0; i < 240; i++ {
		rec := doJSONWithRemote(t, srv, http.MethodGet, "/api/v1/sync/pull?after_seq=0", "198.51.100.8:1111", "invalid-token", nil, nil)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("unauth sync pull %d status = %d, want 401", i+1, rec.Code)
		}
	}
	recSyncIP429 := doJSONWithRemote(t, srv, http.MethodGet, "/api/v1/sync/pull?after_seq=0", "198.51.100.8:1111", "invalid-token", nil, nil)
	assertRateLimited(t, recSyncIP429, "5")
}

func TestTrustProxySpoofCannotBypassRateLimit(t *testing.T) {
	st, err := store.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	srv, err := New(st, Config{
		Version:          "0.1.0-test",
		TrustProxy:       true,
		JWTSecret:        testSecret,
		DisableRateLimit: false,
	})
	if err != nil {
		t.Fatalf("api.New: %v", err)
	}
	defer srv.Close()
	frozenNow := func() time.Time { return time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC) }
	srv.authIPLimiter = auth.NewRateLimiter(20, 12, frozenNow)

	// Direct public IP sending fresh spoofed X-Forwarded-For every request must still hit authIPLimiter burst=12!
	for i := 0; i < 12; i++ {
		rec := doJSONWithRemote(t, srv, http.MethodPost, "/api/v1/auth/logout", "198.51.100.77:54321", "", map[string]string{
			"X-Forwarded-For": fmt.Sprintf("203.0.113.%d", i+1),
		}, syncproto.AuthLogoutRequest{})
		if rec.Code != http.StatusNoContent {
			t.Fatalf("logout %d status = %d, want 204", i+1, rec.Code)
		}
	}
	recBlocked := doJSONWithRemote(t, srv, http.MethodPost, "/api/v1/auth/logout", "198.51.100.77:54321", "", map[string]string{
		"X-Forwarded-For": "203.0.113.200",
	}, syncproto.AuthLogoutRequest{})
	assertRateLimited(t, recBlocked, "5")

	// Contrast: trusted Docker private peer with distinct client XFFs gets distinct buckets.
	for i := 0; i < 15; i++ {
		rec := doJSONWithRemote(t, srv, http.MethodPost, "/api/v1/auth/logout", "[::ffff:172.18.0.2]:54321", "", map[string]string{
			"X-Forwarded-For": fmt.Sprintf("203.0.113.%d", i+1),
		}, syncproto.AuthLogoutRequest{})
		if rec.Code != http.StatusNoContent {
			t.Fatalf("trusted proxy distinct client %d status = %d, want 204", i+1, rec.Code)
		}
	}

	// api.New rejects invalid TrustedProxies fail-fast even when TrustProxy=false.
	if _, err := New(st, Config{
		JWTSecret:      testSecret,
		TrustProxy:     false,
		TrustedProxies: []string{"10.0.0.1/99"},
	}); err == nil {
		t.Fatal("expected api.New to fail fast on invalid TrustedProxies CIDR")
	}
}

func TestHardeningPreservesAuthSemanticsAndLogRedaction(t *testing.T) {
	st, err := store.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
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

	const secretPassword = "very-secret-password-888"
	recReg := doJSONWithRemote(t, srv, http.MethodPost, "/api/v1/auth/register", "198.51.100.30:1111", "", nil, syncproto.AuthCredentialsRequest{
		Email: "hardening@example.com", Password: secretPassword, DeviceID: "dev-1",
	})
	if recReg.Code != http.StatusCreated {
		t.Fatalf("register status = %d", recReg.Code)
	}
	var authResp syncproto.AuthResponse
	_ = json.Unmarshal(recReg.Body.Bytes(), &authResp)

	// Transient DB error on login with all limiters enabled still returns 500 INTERNAL (not 401/429) and redacts password.
	errSrv, err := New(faultyAuthStore{
		Store:       st,
		getEmailErr: errors.New("database is locked"),
	}, Config{
		Version:          "0.1.0-test",
		JWTSecret:        testSecret,
		DisableRateLimit: false,
		Logger:           slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelInfo})),
	})
	if err != nil {
		t.Fatalf("api.New errSrv: %v", err)
	}
	defer errSrv.Close()

	recDBErr := doJSONWithRemote(t, errSrv, http.MethodPost, "/api/v1/auth/login?token=secret-q", "198.51.100.31:1111", "", nil, syncproto.AuthCredentialsRequest{
		Email: "hardening@example.com", Password: secretPassword, DeviceID: "dev-1",
	})
	assertAPIErrorStatus(t, recDBErr, http.StatusInternalServerError, "INTERNAL")

	// Deleted user still returns 401 UNAUTHORIZED across sync endpoints with rate limiters enabled.
	if _, err := st.DeleteUser(context.Background(), "hardening@example.com"); err != nil {
		t.Fatalf("DeleteUser: %v", err)
	}
	recDelPull := doJSONWithRemote(t, srv, http.MethodGet, "/api/v1/sync/pull?after_seq=0", "198.51.100.32:1111", authResp.AccessToken, nil, nil)
	assertAPIErrorStatus(t, recDelPull, http.StatusUnauthorized, syncproto.CodeUnauthorized)

	logs := logBuf.String()
	for _, forbidden := range []string{secretPassword, authResp.AccessToken, authResp.RefreshToken, "secret-q"} {
		if strings.Contains(logs, forbidden) {
			t.Fatalf("logs leaked sensitive value %q:\n%s", forbidden, logs)
		}
	}
}
