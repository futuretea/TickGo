package syncer

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/coder/websocket"
	"github.com/futuretea/tickgo/internal/syncproto"
)

// NotifyLocalChange schedules a debounced background push when logged in.
func (e *Engine) NotifyLocalChange() {
	select {
	case e.localTriggerCh <- struct{}{}:
	default:
	}
}

// WakeReconnect notifies the background loop (e.g., on network return) to reconnect WS and sync.
func (e *Engine) WakeReconnect() {
	select {
	case e.reconnectTriggerCh <- struct{}{}:
	default:
	}
}

// Run drives debounced local pushes and the WebSocket wakeup connection until Close or ctx cancel.
func (e *Engine) Run(ctx context.Context) {
	go e.runDebouncedPushLoop(ctx)
	e.runWSLoop(ctx)
}

// Close stops background goroutines and closes any active WebSocket connection.
func (e *Engine) Close() {
	e.mu.Lock()
	if e.wsCancel != nil {
		e.wsCancel()
		e.wsCancel = nil
	}
	if !e.stopped {
		e.stopped = true
		close(e.stopCh)
	}
	e.mu.Unlock()
}

func (e *Engine) runDebouncedPushLoop(ctx context.Context) {
	var timer *time.Timer
	var timerC <-chan time.Time

	for {
		select {
		case <-ctx.Done():
			return
		case <-e.stopCh:
			return
		case <-e.localTriggerCh:
			if timer == nil {
				timer = time.NewTimer(300 * time.Millisecond)
			} else {
				timer.Reset(300 * time.Millisecond)
			}
			timerC = timer.C
		case <-timerC:
			timerC = nil
			_ = e.SyncNow(ctx)
		}
	}
}

func (e *Engine) runWSLoop(ctx context.Context) {
	backoff := time.Second
	for {
		if e.isLoopStopped(ctx) {
			return
		}
		baseURL, state, epoch, stopped := e.wsSessionSnapshot()
		if stopped || baseURL == "" || state == StateLocalOnly || state == StateAuthExpired {
			stop, woken := e.waitReconnectOrStop(ctx, 5*time.Second)
			if stop {
				return
			}
			if woken {
				backoff = time.Second
			}
			continue
		}

		connected, err := e.connectAndListenWS(ctx, baseURL, epoch)
		if connected {
			backoff = time.Second
		}
		if err == nil {
			continue
		}
		if errors.Is(err, errAuthExpired) {
			e.classifyAndSetErrorIfEpoch(ctx, epoch, err)
			continue
		}
		stop, woken := e.waitReconnectOrStop(ctx, backoff)
		if stop {
			return
		}
		if woken {
			backoff = time.Second
		} else {
			backoff = min(backoff*2, 30*time.Second)
		}
	}
}

func (e *Engine) isLoopStopped(ctx context.Context) bool {
	select {
	case <-ctx.Done():
		return true
	case <-e.stopCh:
		return true
	default:
		return false
	}
}

func (e *Engine) wsSessionSnapshot() (baseURL string, state SyncState, epoch uint64, stopped bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.serverURL, e.state, e.sessionEpoch, e.stopped
}

func (e *Engine) waitReconnectOrStop(ctx context.Context, wait time.Duration) (stop, woken bool) {
	select {
	case <-ctx.Done():
		return true, false
	case <-e.stopCh:
		return true, false
	case <-e.reconnectTriggerCh:
		return false, true
	case <-time.After(wait):
		return false, false
	}
}

func (e *Engine) connectAndListenWS(parentCtx context.Context, baseURL string, epoch uint64) (bool, error) {
	wsCtx, wsCancel, ok := e.registerWSContext(parentCtx, epoch)
	if !ok {
		return false, nil
	}
	defer wsCancel()

	conn, err := e.dialSyncWS(wsCtx, baseURL, epoch)
	if err != nil {
		return false, err
	}
	defer func() { _ = conn.CloseNow() }()

	_ = e.SyncNow(wsCtx)

	for {
		_, data, err := conn.Read(wsCtx)
		if err != nil {
			return true, err
		}
		var msg syncproto.WakeupMessage
		if json.Unmarshal(data, &msg) == nil && msg.Type == "sync_needed" {
			_ = e.SyncNow(wsCtx)
		}
	}
}

func (e *Engine) registerWSContext(parentCtx context.Context, epoch uint64) (context.Context, context.CancelFunc, bool) {
	wsCtx, wsCancel := context.WithCancel(parentCtx)
	// Guard against Logout/Close racing before wsCancel is registered.
	e.mu.Lock()
	if e.stopped || e.sessionEpoch != epoch || e.state == StateLocalOnly || e.state == StateAuthExpired {
		e.mu.Unlock()
		wsCancel()
		return nil, nil, false
	}
	if e.wsCancel != nil {
		e.wsCancel()
	}
	e.wsCancel = wsCancel
	e.mu.Unlock()
	return wsCtx, wsCancel, true
}

func (e *Engine) dialSyncWS(wsCtx context.Context, baseURL string, epoch uint64) (*websocket.Conn, error) {
	accessToken, err := e.secrets.Get(secretAccessToken)
	if err != nil || accessToken == "" {
		accessToken, err = e.refreshTokens(wsCtx, baseURL, epoch, "")
		if err != nil {
			return nil, err
		}
	}

	wsURL, err := httpToWSURL(baseURL + "/api/v1/sync/ws")
	if err != nil {
		return nil, err
	}

	dialCtx, dialCancel := context.WithTimeout(wsCtx, 10*time.Second)
	conn, resp, err := websocket.Dial(dialCtx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": []string{"Bearer " + accessToken}},
	})
	dialCancel()
	if err != nil {
		if resp != nil && resp.StatusCode == http.StatusUnauthorized {
			if _, refErr := e.refreshTokens(wsCtx, baseURL, epoch, accessToken); refErr != nil {
				return nil, refErr
			}
		}
		return nil, err
	}
	return conn, nil
}
