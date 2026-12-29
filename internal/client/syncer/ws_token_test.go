package syncer

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/futuretea/tickgo/internal/client/secrets"
	"github.com/futuretea/tickgo/internal/client/store"
	"github.com/futuretea/tickgo/internal/server/api"
	serverstore "github.com/futuretea/tickgo/internal/server/store"
	"github.com/futuretea/tickgo/internal/syncproto"
)

type faultySecretStore struct {
	mu       sync.Mutex
	inner    SecretStore
	setOrder []string
	failSet  map[string]int
	getErr   map[string]error
}

func newFaultySecretStore() *faultySecretStore {
	return &faultySecretStore{
		inner:   secrets.NewMemorySecrets(),
		failSet: make(map[string]int),
		getErr:  make(map[string]error),
	}
}

func (f *faultySecretStore) Get(key string) (string, error) {
	f.mu.Lock()
	err := f.getErr[key]
	f.mu.Unlock()
	if err != nil {
		return "", err
	}
	return f.inner.Get(key)
}

func (f *faultySecretStore) Set(key, value string) error {
	f.mu.Lock()
	f.setOrder = append(f.setOrder, key)
	if n := f.failSet[key]; n > 0 {
		f.failSet[key] = n - 1
		f.mu.Unlock()
		return errors.New("simulated keychain write failure")
	}
	f.mu.Unlock()
	return f.inner.Set(key, value)
}

func (f *faultySecretStore) Delete(key string) error {
	return f.inner.Delete(key)
}

func (f *faultySecretStore) recordedSetOrder() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, len(f.setOrder))
	copy(out, f.setOrder)
	return out
}

func (f *faultySecretStore) clearSetOrder() {
	f.mu.Lock()
	f.setOrder = nil
	f.mu.Unlock()
}

func newTestSyncServer(t *testing.T) (*httptest.Server, *serverstore.Store, func()) {
	t.Helper()
	ctx := context.Background()
	srvStore, err := serverstore.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open server store: %v", err)
	}
	secret, err := srvStore.EnsureJWTSecret(ctx)
	if err != nil {
		_ = srvStore.Close()
		t.Fatalf("EnsureJWTSecret: %v", err)
	}
	handler, err := api.New(srvStore, api.Config{
		Version:           "0.1.0-test",
		AllowRegistration: true,
		JWTSecret:         secret,
		DisableRateLimit:  true,
	})
	if err != nil {
		_ = srvStore.Close()
		t.Fatalf("api.New: %v", err)
	}
	httpSrv := httptest.NewServer(handler)
	cleanup := func() {
		httpSrv.Close()
		handler.Close()
		_ = srvStore.Close()
	}
	return httpSrv, srvStore, cleanup
}

func TestWakeReconnectBreaksHalfOpenWSAndSyncs(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var dialCount atomic.Int32
	var pullCount atomic.Int32
	dialed := make(chan int32, 8)
	releaseConn1 := make(chan struct{})

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/sync/ws":
			conn, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer func() { _ = conn.CloseNow() }()
			n := dialCount.Add(1)
			dialed <- n
			if n == 1 {
				// Simulate a half-open socket: never write, never close until test exits.
				<-releaseConn1
				return
			}
			for {
				if _, _, err := conn.Read(r.Context()); err != nil {
					return
				}
			}
		case "/api/v1/sync/pull":
			pullCount.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(syncproto.PullResponse{NextSeq: 1, HasMore: false})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	defer close(releaseConn1)

	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	sec := secrets.NewMemorySecrets()
	_ = sec.Set(secretAccessToken, "valid-access")
	_ = sec.Set(secretRefreshToken, "valid-refresh")
	_ = st.SetMeta(ctx, "server_url", srv.URL)
	_ = st.SetMeta(ctx, "user_id", "u1")

	eng := New(ctx, st, sec, Callbacks{})
	runDone := make(chan struct{})
	runCtx, runCancel := context.WithCancel(ctx)
	go func() {
		defer close(runDone)
		eng.Run(runCtx)
	}()
	defer func() {
		runCancel()
		eng.Close()
		<-runDone
	}()

	select {
	case n := <-dialed:
		if n != 1 {
			t.Fatalf("first dial = %d, want 1", n)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for initial WS connection")
	}

	// Give conn.Read(wsCtx) a moment to enter blocking read, then force WakeReconnect.
	time.Sleep(50 * time.Millisecond)
	pullsBefore := pullCount.Load()
	eng.WakeReconnect()

	select {
	case n := <-dialed:
		if n != 2 {
			t.Fatalf("second dial = %d, want 2", n)
		}
	case <-time.After(1 * time.Second):
		t.Fatal("WakeReconnect did not tear down half-open WS and reconnect")
	}

	deadline := time.Now().Add(1 * time.Second)
	for pullCount.Load() <= pullsBefore && time.Now().Before(deadline) {
		time.Sleep(15 * time.Millisecond)
	}
	if pullCount.Load() <= pullsBefore {
		t.Fatalf("expected SyncNow pull after WakeReconnect reconnect, before=%d after=%d", pullsBefore, pullCount.Load())
	}
}

func TestRefreshTokensWritesRefreshBeforeAccessAndSelfHealsPartialFailure(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	httpSrv, _, cleanup := newTestSyncServer(t)
	defer cleanup()

	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	sec := newFaultySecretStore()
	eng := New(ctx, st, sec, Callbacks{})
	defer eng.Close()

	if _, err := eng.Register(ctx, httpSrv.URL, "rotate@example.com", "supersecret123"); err != nil {
		t.Fatalf("Register: %v", err)
	}

	oldAccess, _ := sec.Get(secretAccessToken)
	eng.mu.Lock()
	epoch := eng.sessionEpoch
	baseURL := eng.serverURL
	eng.mu.Unlock()

	// Inject a single failure on Set(secretAccessToken) during rotation.
	sec.clearSetOrder()
	sec.mu.Lock()
	sec.failSet[secretAccessToken] = 1
	sec.mu.Unlock()

	if tok, err := eng.refreshTokens(ctx, baseURL, epoch, oldAccess); err == nil || tok != "" {
		t.Fatalf("refreshTokens on access write failure = (%q, %v), want (\"\", error)", tok, err)
	}

	order := sec.recordedSetOrder()
	if len(order) < 2 || order[0] != secretRefreshToken || order[1] != secretAccessToken {
		t.Fatalf("refreshTokens Set order = %v, want [%s, %s]", order, secretRefreshToken, secretAccessToken)
	}
	if staleAccess, _ := sec.Get(secretAccessToken); staleAccess != "" {
		t.Fatalf("expected stale secretAccessToken cleared on partial write failure, got %q", staleAccess)
	}

	// Because the new refresh token was saved before access failed, the next SyncNow must rotate
	// cleanly forward instead of replaying the revoked token and triggering ErrTokenReuse.
	if err := eng.SyncNow(ctx); err != nil {
		t.Fatalf("SyncNow after partial refresh write failed (possible ErrTokenReuse): %v", err)
	}
	if status := eng.Status(ctx); status.State != StateIdle {
		t.Fatalf("status after self-healed sync = %+v, want StateIdle", status)
	}
}

func TestStoreAuthTokensRollsBackRefreshOnPartialAccessWriteFailure(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	httpSrv, _, cleanup := newTestSyncServer(t)
	defer cleanup()

	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	sec := newFaultySecretStore()
	sec.mu.Lock()
	sec.failSet[secretAccessToken] = 1
	sec.mu.Unlock()

	eng := New(ctx, st, sec, Callbacks{})
	defer eng.Close()

	if _, err := eng.Register(ctx, httpSrv.URL, "partial-login@example.com", "supersecret123"); err == nil {
		t.Fatal("expected Register to fail when access token Keychain write fails")
	}

	order := sec.recordedSetOrder()
	if len(order) < 2 || order[0] != secretRefreshToken || order[1] != secretAccessToken {
		t.Fatalf("storeAuthTokensAndResetWS Set order = %v, want [%s, %s]", order, secretRefreshToken, secretAccessToken)
	}
	if ref, _ := sec.Get(secretRefreshToken); ref != "" {
		t.Fatalf("expected secretRefreshToken rolled back on partial write failure, still present")
	}

	// Restarting with the same store/secrets must remain logged out.
	eng2 := New(ctx, st, sec, Callbacks{})
	defer eng2.Close()
	if status := eng2.Status(ctx); status.LoggedIn {
		t.Fatalf("expected LoggedIn=false after failed Register, got %+v", status)
	}
}

func TestKeychainIOErrorDoesNotTriggerAuthExpired(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	httpSrv, _, cleanup := newTestSyncServer(t)
	defer cleanup()

	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	sec := newFaultySecretStore()
	eng := New(ctx, st, sec, Callbacks{})
	defer eng.Close()

	if _, err := eng.Register(ctx, httpSrv.URL, "keychain-io@example.com", "supersecret123"); err != nil {
		t.Fatalf("Register: %v", err)
	}

	eng.mu.Lock()
	epoch := eng.sessionEpoch
	baseURL := eng.serverURL
	eng.mu.Unlock()

	currentAccess, _ := sec.Get(secretAccessToken)
	ioErr := errors.New("keychain temporarily locked")
	sec.mu.Lock()
	sec.getErr[secretRefreshToken] = ioErr
	sec.mu.Unlock()

	if _, err := eng.refreshTokens(ctx, baseURL, epoch, currentAccess); err == nil || errors.Is(err, errAuthExpired) {
		t.Fatalf("refreshTokens on Keychain I/O error = %v, want non-errAuthExpired error", err)
	}

	sec.mu.Lock()
	delete(sec.getErr, secretRefreshToken)
	sec.getErr[secretAccessToken] = ioErr
	sec.mu.Unlock()

	if conn, err := eng.dialSyncWS(ctx, baseURL, epoch); err == nil || errors.Is(err, errAuthExpired) {
		if conn != nil {
			_ = conn.CloseNow()
		}
		t.Fatalf("dialSyncWS on Keychain I/O error = %v, want non-errAuthExpired error", err)
	}

	if err := eng.SyncNow(ctx); err == nil {
		t.Fatal("expected SyncNow to fail when Keychain Get returns I/O error")
	}
	if status := eng.Status(ctx); status.State == StateAuthExpired {
		t.Fatalf("Keychain I/O error falsely transitioned to StateAuthExpired: %+v", status)
	}
}

func TestDialSyncWSRetriesOnceImmediatelyOn401(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	httpSrv, _, cleanup := newTestSyncServer(t)
	defer cleanup()

	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	sec := secrets.NewMemorySecrets()
	eng := New(ctx, st, sec, Callbacks{})
	defer eng.Close()

	if _, err := eng.Register(ctx, httpSrv.URL, "ws401@example.com", "supersecret123"); err != nil {
		t.Fatalf("Register: %v", err)
	}
	// Corrupt access token to force HTTP 401 on initial WS dial while refresh token remains valid.
	if err := sec.Set(secretAccessToken, "expired-jwt-token"); err != nil {
		t.Fatal(err)
	}

	eng.mu.Lock()
	epoch := eng.sessionEpoch
	baseURL := eng.serverURL
	eng.mu.Unlock()

	conn, err := eng.dialSyncWS(ctx, baseURL, epoch)
	if err != nil {
		t.Fatalf("dialSyncWS should refresh on 401 and retry immediately, got err: %v", err)
	}
	_ = conn.CloseNow()
}

func TestProbeOrReconnectPreservesHealthyWSAndHealsHalfOpenWS(t *testing.T) {
	t.Run("HealthyWSAndConcurrentSlowSync", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		var dialCount atomic.Int32
		var pullCount atomic.Int32
		dialed := make(chan int32, 4)
		pullStarted := make(chan struct{}, 4)
		pullRelease := make(chan struct{})
		wsMsgCh := make(chan syncproto.WakeupMessage, 2)

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/v1/sync/ws":
				conn, err := websocket.Accept(w, r, nil)
				if err != nil {
					return
				}
				defer func() { _ = conn.CloseNow() }()
				dialed <- dialCount.Add(1)
				go func() {
					for {
						select {
						case <-r.Context().Done():
							return
						case msg := <-wsMsgCh:
							b, _ := json.Marshal(msg)
							_ = conn.Write(r.Context(), websocket.MessageText, b)
						}
					}
				}()
				// Active server read loop automatically replies to client Ping control frames.
				for {
					if _, _, err := conn.Read(r.Context()); err != nil {
						return
					}
				}
			case "/api/v1/sync/pull":
				n := pullCount.Add(1)
				if n == 2 {
					select {
					case pullStarted <- struct{}{}:
					default:
					}
					select {
					case <-pullRelease:
					case <-r.Context().Done():
					}
				}
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(syncproto.PullResponse{NextSeq: int64(n), HasMore: false})
			default:
				http.NotFound(w, r)
			}
		}))
		defer srv.Close()

		st, err := store.Open(ctx, ":memory:")
		if err != nil {
			t.Fatalf("open store: %v", err)
		}
		defer st.Close()
		sec := secrets.NewMemorySecrets()
		_ = sec.Set(secretAccessToken, "valid-access")
		_ = sec.Set(secretRefreshToken, "valid-refresh")
		_ = st.SetMeta(ctx, "server_url", srv.URL)
		_ = st.SetMeta(ctx, "user_id", "u1")

		eng := New(ctx, st, sec, Callbacks{})
		eng.wsProbeTimeout = 60 * time.Millisecond
		runDone := make(chan struct{})
		runCtx, runCancel := context.WithCancel(ctx)
		go func() {
			defer close(runDone)
			eng.Run(runCtx)
		}()
		defer func() {
			close(pullRelease)
			runCancel()
			eng.Close()
			<-runDone
		}()

		select {
		case <-dialed:
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for healthy WS connect")
		}

		// Wait for initial pull (#1) to complete, then push sync_needed to enter blocked pull (#2).
		deadline := time.Now().Add(1 * time.Second)
		for pullCount.Load() < 1 && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
		wsMsgCh <- syncproto.WakeupMessage{Type: "sync_needed", ServerSeq: 2}
		select {
		case <-pullStarted:
		case <-time.After(1 * time.Second):
			t.Fatal("timed out waiting for slow SyncNow pull #2 to start")
		}

		// While SyncNow is blocked longer than 3x wsProbeTimeout, probing must keep the healthy WS
		// open because SyncNow is decoupled from conn.Read and does not starve opPong frames.
		for i := 0; i < 3; i++ {
			eng.ProbeOrReconnect()
			time.Sleep(70 * time.Millisecond)
		}
		if got := dialCount.Load(); got != 1 {
			t.Fatalf("healthy WS was unnecessarily torn down during ProbeOrReconnect/slow SyncNow: dialCount = %d, want 1", got)
		}
	})

	t.Run("HalfOpenWSTornDownAndReconnected", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		var dialCount atomic.Int32
		dialed := make(chan int32, 4)
		releaseConn1 := make(chan struct{})

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/v1/sync/ws":
				conn, err := websocket.Accept(w, r, nil)
				if err != nil {
					return
				}
				defer func() { _ = conn.CloseNow() }()
				n := dialCount.Add(1)
				dialed <- n
				if n == 1 {
					// Accept Ping into kernel buffer without reading -> no Pong (half-open TCP).
					<-releaseConn1
					return
				}
				for {
					if _, _, err := conn.Read(r.Context()); err != nil {
						return
					}
				}
			case "/api/v1/sync/pull":
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(syncproto.PullResponse{NextSeq: 1, HasMore: false})
			default:
				http.NotFound(w, r)
			}
		}))
		defer srv.Close()
		defer close(releaseConn1)

		st, err := store.Open(ctx, ":memory:")
		if err != nil {
			t.Fatalf("open store: %v", err)
		}
		defer st.Close()
		sec := secrets.NewMemorySecrets()
		_ = sec.Set(secretAccessToken, "valid-access")
		_ = sec.Set(secretRefreshToken, "valid-refresh")
		_ = st.SetMeta(ctx, "server_url", srv.URL)
		_ = st.SetMeta(ctx, "user_id", "u1")

		eng := New(ctx, st, sec, Callbacks{})
		eng.wsProbeTimeout = 60 * time.Millisecond
		runDone := make(chan struct{})
		runCtx, runCancel := context.WithCancel(ctx)
		go func() {
			defer close(runDone)
			eng.Run(runCtx)
		}()
		defer func() {
			runCancel()
			eng.Close()
			<-runDone
		}()

		select {
		case <-dialed:
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for initial half-open WS connect")
		}
		time.Sleep(30 * time.Millisecond)

		eng.ProbeOrReconnect()
		select {
		case n := <-dialed:
			if n != 2 {
				t.Fatalf("reconnected dial = %d, want 2", n)
			}
		case <-time.After(1 * time.Second):
			t.Fatal("ProbeOrReconnect did not detect half-open WS timeout and reconnect")
		}
	})

	t.Run("DisconnectedBackoffWakesImmediately", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		var allowWS atomic.Bool
		failedFirst := make(chan struct{}, 2)
		dialed := make(chan struct{}, 2)

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/v1/sync/ws":
				if !allowWS.Load() {
					select {
					case failedFirst <- struct{}{}:
					default:
					}
					http.Error(w, "temporary unavailable", http.StatusServiceUnavailable)
					return
				}
				conn, err := websocket.Accept(w, r, nil)
				if err != nil {
					return
				}
				defer func() { _ = conn.CloseNow() }()
				select {
				case dialed <- struct{}{}:
				default:
				}
				for {
					if _, _, err := conn.Read(r.Context()); err != nil {
						return
					}
				}
			case "/api/v1/sync/pull":
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(syncproto.PullResponse{NextSeq: 1, HasMore: false})
			default:
				http.NotFound(w, r)
			}
		}))
		defer srv.Close()

		st, err := store.Open(ctx, ":memory:")
		if err != nil {
			t.Fatalf("open store: %v", err)
		}
		defer st.Close()
		sec := secrets.NewMemorySecrets()
		_ = sec.Set(secretAccessToken, "valid-access")
		_ = sec.Set(secretRefreshToken, "valid-refresh")
		_ = st.SetMeta(ctx, "server_url", srv.URL)
		_ = st.SetMeta(ctx, "user_id", "u1")

		eng := New(ctx, st, sec, Callbacks{})
		runDone := make(chan struct{})
		runCtx, runCancel := context.WithCancel(ctx)
		go func() {
			defer close(runDone)
			eng.Run(runCtx)
		}()
		defer func() {
			runCancel()
			eng.Close()
			<-runDone
		}()

		select {
		case <-failedFirst:
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for initial failed WS attempt")
		}
		// Allow server and wake immediately from 1s backoff.
		time.Sleep(40 * time.Millisecond)
		allowWS.Store(true)
		start := time.Now()
		eng.ProbeOrReconnect()

		select {
		case <-dialed:
			if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
				t.Fatalf("ProbeOrReconnect took %v to wake backoff, want < 500ms", elapsed)
			}
		case <-time.After(800 * time.Millisecond):
			t.Fatal("ProbeOrReconnect did not wake disconnected backoff promptly")
		}
	})

	t.Run("NoOpWhenLocalOnlyOrClosed", func(t *testing.T) {
		ctx := context.Background()
		st, err := store.Open(ctx, ":memory:")
		if err != nil {
			t.Fatalf("open store: %v", err)
		}
		defer st.Close()
		eng := New(ctx, st, secrets.NewMemorySecrets(), Callbacks{})
		// Must not block or panic in StateLocalOnly or after Close.
		eng.WakeReconnect()
		eng.ProbeOrReconnect()
		eng.Close()
		eng.WakeReconnect()
		eng.ProbeOrReconnect()
	})
}
