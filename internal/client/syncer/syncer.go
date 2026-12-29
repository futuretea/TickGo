package syncer

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/futuretea/tickgo/internal/client/store"
	"github.com/futuretea/tickgo/internal/syncproto"
)

const (
	secretAccessToken  = "tickgo-access-token"
	secretRefreshToken = "tickgo-refresh-token"
	maxPushChunkBytes  = 3 * 1024 * 1024
	maxPullPages       = 200
)

// SyncState represents the high-level connectivity and sync engine state.
type SyncState string

const (
	StateLocalOnly   SyncState = "local_only"
	StateIdle        SyncState = "idle"
	StateSyncing     SyncState = "syncing"
	StateOffline     SyncState = "offline"
	StateAuthExpired SyncState = "auth_expired"
	StateError       SyncState = "error"
)

// Status describes the current account and sync status shown in the UI.
type Status struct {
	LoggedIn            bool      `json:"loggedIn"`
	ServerURL           string    `json:"serverUrl"`
	UserEmail           string    `json:"userEmail"`
	State               SyncState `json:"state"`
	PendingCount        int64     `json:"pendingCount"`
	LastSyncAtMs        int64     `json:"lastSyncAtMs"`
	LastError           string    `json:"lastError,omitempty"`
	InsecureHTTPWarning bool      `json:"insecureHttpWarning"`
}

// SecretStore abstracts OS credential storage (duck-typed with secrets.KeychainSecrets).
type SecretStore interface {
	Get(key string) (string, error)
	Set(key, value string) error
	Delete(key string) error
}

// Callbacks receive notifications when sync status changes or remote updates land locally.
type Callbacks struct {
	OnStatusChange func(Status)
	OnDataApplied  func(appliedCount int)
}

// Engine manages authentication tokens, outbox push, incremental pull, and WS wakeup reconnection.
type Engine struct {
	store      *store.Store
	secrets    SecretStore
	httpClient *http.Client
	cb         Callbacks

	syncMu    sync.Mutex // serializes SyncNow, authenticate, and Logout
	refreshMu sync.Mutex // singleflights refreshTokens across SyncNow and WS reconnect

	mu                 sync.Mutex
	sessionEpoch       uint64
	serverURL          string
	userID             string
	userEmail          string
	state              SyncState
	lastSyncAtMs       int64
	lastError          string
	wsGen              uint64
	wsConnected        bool
	wsCancel           context.CancelFunc
	localTriggerCh     chan struct{}
	syncTriggerCh      chan struct{}
	reconnectTriggerCh chan struct{}
	probeTriggerCh     chan struct{}
	wsProbeTimeout     time.Duration
	stopCh             chan struct{}
	stopped            bool
}

// New constructs a sync Engine and loads persisted non-secret account metadata from store.
func New(ctx context.Context, st *store.Store, secrets SecretStore, cb Callbacks) *Engine {
	e := &Engine{
		store:   st,
		secrets: secrets,
		httpClient: &http.Client{
			Timeout: 15 * time.Second,
		},
		cb:                 cb,
		state:              StateLocalOnly,
		localTriggerCh:     make(chan struct{}, 1),
		syncTriggerCh:      make(chan struct{}, 1),
		reconnectTriggerCh: make(chan struct{}, 1),
		probeTriggerCh:     make(chan struct{}, 1),
		wsProbeTimeout:     defaultWSProbeTimeout,
		stopCh:             make(chan struct{}),
	}
	e.loadPersistedMeta(ctx)
	return e
}

func (e *Engine) loadPersistedMeta(ctx context.Context) {
	serverURL, _ := e.store.GetMeta(ctx, "server_url")
	userID, _ := e.store.GetMeta(ctx, "user_id")
	userEmail, _ := e.store.GetMeta(ctx, "user_email")
	lastSyncStr, _ := e.store.GetMeta(ctx, "last_sync_at_ms")
	lastSync, _ := strconv.ParseInt(lastSyncStr, 10, 64)
	refresh := ""
	if serverURL != "" && userID != "" {
		refresh, _ = e.secrets.Get(secretRefreshToken)
	}

	e.mu.Lock()
	e.serverURL = serverURL
	e.userID = userID
	e.userEmail = userEmail
	e.lastSyncAtMs = lastSync
	if serverURL != "" && userID != "" && refresh != "" {
		e.state = StateIdle
	} else {
		e.state = StateLocalOnly
	}
	e.mu.Unlock()
}

// Status returns the current sync and authentication snapshot.
func (e *Engine) Status(ctx context.Context) Status {
	stats, _ := e.store.Stats(ctx)
	e.mu.Lock()
	defer e.mu.Unlock()
	loggedIn := e.serverURL != "" && e.userID != "" && e.state != StateLocalOnly
	return Status{
		LoggedIn:            loggedIn,
		ServerURL:           e.serverURL,
		UserEmail:           e.userEmail,
		State:               e.state,
		PendingCount:        stats.PendingOutbox,
		LastSyncAtMs:        e.lastSyncAtMs,
		LastError:           e.lastError,
		InsecureHTTPWarning: isInsecureRemoteHTTP(e.serverURL),
	}
}

// Register creates an account on serverURL, stores tokens in Keychain, enqueues local offline data, and syncs.
func (e *Engine) Register(ctx context.Context, rawServerURL, email, password string) (Status, error) {
	return e.authenticate(ctx, "/api/v1/auth/register", rawServerURL, email, password)
}

// Login authenticates against serverURL, stores tokens in Keychain, enqueues local offline data, and syncs.
func (e *Engine) Login(ctx context.Context, rawServerURL, email, password string) (Status, error) {
	return e.authenticate(ctx, "/api/v1/auth/login", rawServerURL, email, password)
}

func (e *Engine) authenticate(ctx context.Context, endpoint, rawServerURL, email, password string) (Status, error) {
	baseURL, err := normalizeServerURL(rawServerURL)
	if err != nil {
		return e.Status(ctx), err
	}

	e.syncMu.Lock()
	defer e.syncMu.Unlock()

	ownerID, err := e.store.GetMeta(ctx, "owner_user_id")
	if err != nil {
		return e.Status(ctx), fmt.Errorf("read local account ownership: %w", err)
	}

	reqPayload := syncproto.AuthCredentialsRequest{
		Email:    email,
		Password: password,
		DeviceID: e.store.DeviceID(),
	}
	var authResp syncproto.AuthResponse
	statusCode, apiErr, err := e.doJSON(ctx, http.MethodPost, baseURL+endpoint, "", reqPayload, &authResp)
	if err != nil {
		return e.Status(ctx), err
	}
	if statusCode < 200 || statusCode >= 300 {
		return e.Status(ctx), formatAPIError(statusCode, apiErr)
	}

	if ownerID != "" && ownerID != authResp.User.ID {
		_, _, _ = e.doJSON(ctx, http.MethodPost, baseURL+"/api/v1/auth/logout", "", syncproto.AuthLogoutRequest{
			RefreshToken: authResp.RefreshToken,
		}, nil)
		return e.Status(ctx), errors.New("this local database already belongs to a different account; use a separate data directory or reset local data before switching accounts")
	}

	if ownerID == "" {
		// Enqueue offline items BEFORE recording owner_user_id so a failure retries safely on next sign-in.
		if err := e.store.EnqueueAllForInitialSync(ctx); err != nil {
			return e.Status(ctx), fmt.Errorf("enqueue offline items: %w", err)
		}
	}

	if err := e.storeAuthTokensAndResetWS(authResp.AccessToken, authResp.RefreshToken); err != nil {
		return e.Status(ctx), err
	}
	if err := e.persistAuthMetadata(ctx, baseURL, authResp.User.ID, authResp.User.Email); err != nil {
		e.clearStoredTokens()
		return e.Status(ctx), err
	}

	_ = e.syncNowLocked(ctx)
	e.signalReconnect()
	return e.Status(ctx), nil
}

func (e *Engine) storeAuthTokensAndResetWS(accessToken, refreshToken string) error {
	e.refreshMu.Lock()
	defer e.refreshMu.Unlock()

	e.mu.Lock()
	e.sessionEpoch++
	cancel := e.wsCancel
	e.wsCancel = nil
	e.wsConnected = false
	e.mu.Unlock()
	if cancel != nil {
		cancel()
	}

	// Persist refresh token first to match refreshTokens write ordering, and roll back on
	// partial access-token failure so a failed sign-in never appears logged in on restart.
	if err := e.secrets.Set(secretRefreshToken, refreshToken); err != nil {
		return fmt.Errorf("store refresh token in keychain: %w", err)
	}
	if err := e.secrets.Set(secretAccessToken, accessToken); err != nil {
		_ = e.secrets.Delete(secretRefreshToken)
		return fmt.Errorf("store access token in keychain: %w", err)
	}
	return nil
}

func (e *Engine) clearStoredTokens() {
	e.refreshMu.Lock()
	_ = e.secrets.Delete(secretAccessToken)
	_ = e.secrets.Delete(secretRefreshToken)
	e.refreshMu.Unlock()
}

func (e *Engine) persistAuthMetadata(ctx context.Context, baseURL, userID, userEmail string) error {
	for _, kv := range [][2]string{
		{"server_url", baseURL},
		{"owner_user_id", userID},
		{"user_id", userID},
		{"user_email", userEmail},
	} {
		if err := e.store.SetMeta(ctx, kv[0], kv[1]); err != nil {
			return fmt.Errorf("persist sync metadata %s: %w", kv[0], err)
		}
	}

	e.mu.Lock()
	e.serverURL = baseURL
	e.userID = userID
	e.userEmail = userEmail
	e.state = StateIdle
	e.lastError = ""
	e.mu.Unlock()
	return nil
}

// Logout revokes the remote session best-effort, deletes Keychain tokens, and keeps local SQLite intact.
func (e *Engine) Logout(ctx context.Context) Status {
	// Bump epoch and cancel any active WS immediately so concurrent refresh/WS goroutines abort.
	e.mu.Lock()
	e.sessionEpoch++
	baseURL := e.serverURL
	cancel := e.wsCancel
	e.wsCancel = nil
	e.wsConnected = false
	e.state = StateLocalOnly
	e.userID = ""
	e.userEmail = ""
	e.lastError = ""
	e.mu.Unlock()
	if cancel != nil {
		cancel()
	}

	// Wait for any in-flight authenticate/sync or token refresh to finish before clearing credentials.
	e.syncMu.Lock()
	defer e.syncMu.Unlock()

	e.mu.Lock()
	e.sessionEpoch++
	cancel2 := e.wsCancel
	e.wsCancel = nil
	e.wsConnected = false
	e.state = StateLocalOnly
	e.userID = ""
	e.userEmail = ""
	e.lastError = ""
	e.mu.Unlock()
	if cancel2 != nil {
		cancel2()
	}

	e.refreshMu.Lock()
	refresh, _ := e.secrets.Get(secretRefreshToken)
	_ = e.secrets.Delete(secretAccessToken)
	_ = e.secrets.Delete(secretRefreshToken)
	e.refreshMu.Unlock()

	if refresh != "" && baseURL != "" {
		_, _, _ = e.doJSON(ctx, http.MethodPost, baseURL+"/api/v1/auth/logout", "", syncproto.AuthLogoutRequest{
			RefreshToken: refresh,
		}, nil)
	}

	_ = e.store.DeleteMeta(ctx, "user_id")
	_ = e.store.DeleteMeta(ctx, "user_email")

	st := e.Status(ctx)
	e.emitStatus(st)
	return st
}

// SyncNow executes one serialized push -> pull sync cycle.
func (e *Engine) SyncNow(ctx context.Context) error {
	e.syncMu.Lock()
	defer e.syncMu.Unlock()
	return e.syncNowLocked(ctx)
}

func (e *Engine) syncNowLocked(ctx context.Context) error {
	e.mu.Lock()
	baseURL := e.serverURL
	state := e.state
	epoch := e.sessionEpoch
	e.mu.Unlock()
	if baseURL == "" || state == StateLocalOnly {
		return nil
	}

	e.setStateIfEpoch(ctx, epoch, StateSyncing, "")

	if err := e.pushLoop(ctx, baseURL, epoch); err != nil {
		e.classifyAndSetErrorIfEpoch(ctx, epoch, err)
		return err
	}
	applied, err := e.pullLoop(ctx, baseURL, epoch)
	if err != nil {
		e.classifyAndSetErrorIfEpoch(ctx, epoch, err)
		return err
	}

	nowMs := time.Now().UnixMilli()
	e.mu.Lock()
	if e.sessionEpoch != epoch || e.state == StateLocalOnly {
		e.mu.Unlock()
		return nil
	}
	e.lastSyncAtMs = nowMs
	e.state = StateIdle
	e.lastError = ""
	e.mu.Unlock()

	_ = e.store.SetMeta(ctx, "last_sync_at_ms", strconv.FormatInt(nowMs, 10))
	e.emitStatus(e.Status(ctx))
	if applied > 0 && e.cb.OnDataApplied != nil {
		e.cb.OnDataApplied(applied)
	}
	return nil
}

func (e *Engine) pushLoop(ctx context.Context, baseURL string, epoch uint64) error {
	for {
		batch, err := e.store.ReadOutbox(ctx, 200)
		if err != nil {
			return err
		}
		if len(batch) == 0 {
			return nil
		}

		// Respect the 4 MiB server body cap by chunking large payloads adaptively.
		chunk := takeByteBudgetedChunk(batch, maxPushChunkBytes)

		var pushResp syncproto.PushResponse
		statusCode, apiErr, err := e.doAuthedJSON(ctx, http.MethodPost, baseURL, "/api/v1/sync/push", epoch, syncproto.PushRequest{
			DeviceID: e.store.DeviceID(),
			Changes:  chunk,
		}, &pushResp)
		if err != nil {
			return err
		}
		if statusCode < 200 || statusCode >= 300 {
			return formatAPIError(statusCode, apiErr)
		}

		acks := make([]store.OutboxAck, 0, len(chunk))
		for _, c := range chunk {
			acks = append(acks, store.OutboxAck{
				EntityType:  c.EntityType,
				EntityID:    c.EntityID,
				UpdatedAtMs: c.UpdatedAtMs,
			})
		}
		if err := e.store.AckOutbox(ctx, acks); err != nil {
			return err
		}
		if len(chunk) == len(batch) && len(batch) < 200 {
			return nil
		}
	}
}

// pullLoop fetches ALL pages of a pull cycle before applying them in a single atomic,
// dependency-ordered transaction so split-page pulls never orphan children or strip parent FKs.
func (e *Engine) pullLoop(ctx context.Context, baseURL string, epoch uint64) (int, error) {
	startSeq, err := e.store.LastServerSeq(ctx)
	if err != nil {
		return 0, err
	}

	fullSnapshot := startSeq == 0
	cursor := startSeq
	resynced := false
	allChanges := make([]syncproto.ChangeRecord, 0, 64)

	for page := 0; page < maxPullPages; page++ {
		path := fmt.Sprintf("/api/v1/sync/pull?after_seq=%d&limit=500", cursor)
		if fullSnapshot {
			path += "&full=1"
		}
		var pullResp syncproto.PullResponse
		statusCode, apiErr, err := e.doAuthedJSON(ctx, http.MethodGet, baseURL, path, epoch, nil, &pullResp)
		if err != nil {
			return 0, err
		}
		if statusCode == http.StatusConflict && apiErr.Code == syncproto.CodeResyncRequired && !resynced {
			resynced = true
			fullSnapshot = true
			cursor = 0
			allChanges = allChanges[:0]
			continue
		}
		if statusCode < 200 || statusCode >= 300 {
			return 0, formatAPIError(statusCode, apiErr)
		}

		allChanges = append(allChanges, pullResp.Changes...)
		cursor = pullResp.NextSeq
		if !pullResp.HasMore {
			return e.store.ApplyRemoteChanges(ctx, allChanges, cursor, time.Now().UnixMilli(), fullSnapshot)
		}
	}
	return 0, fmt.Errorf("sync pull exceeded maximum page limit (%d)", maxPullPages)
}

func takeByteBudgetedChunk(batch []syncproto.ChangeRecord, budget int) []syncproto.ChangeRecord {
	if len(batch) == 0 {
		return nil
	}
	total := 0
	for i, c := range batch {
		est := len(c.Payload) + 256
		if i > 0 && total+est > budget {
			return batch[:i]
		}
		total += est
	}
	return batch
}

func (e *Engine) setStateIfEpoch(ctx context.Context, epoch uint64, state SyncState, errMsg string) {
	e.mu.Lock()
	if e.sessionEpoch != epoch || e.state == StateLocalOnly {
		e.mu.Unlock()
		return
	}
	e.state = state
	e.lastError = errMsg
	e.mu.Unlock()
	e.emitStatus(e.Status(ctx))
}

func (e *Engine) emitStatus(st Status) {
	if e.cb.OnStatusChange != nil {
		e.cb.OnStatusChange(st)
	}
}
