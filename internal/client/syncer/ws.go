package syncer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/coder/websocket"
	"github.com/futuretea/tickgo/internal/syncproto"
)

const defaultWSProbeTimeout = 3 * time.Second

// NotifyLocalChange schedules a debounced background push when logged in.
func (e *Engine) NotifyLocalChange() {
	select {
	case e.localTriggerCh <- struct{}{}:
	default:
	}
}

func (e *Engine) triggerImmediateSync() {
	select {
	case e.syncTriggerCh <- struct{}{}:
	default:
	}
}

func (e *Engine) signalReconnect() {
	select {
	case e.reconnectTriggerCh <- struct{}{}:
	default:
	}
}

func drainTrigger(ch chan struct{}) {
	select {
	case <-ch:
	default:
	}
}

// WakeReconnect tears down any active WebSocket (e.g., on sleep resume or network return)
// and immediately wakes the reconnect loop with zero backoff.
func (e *Engine) WakeReconnect() {
	e.mu.Lock()
	if e.stopped || e.state == StateLocalOnly || e.state == StateAuthExpired {
		e.mu.Unlock()
		return
	}
	cancel := e.wsCancel
	e.wsCancel = nil
	e.wsConnected = false
	e.mu.Unlock()

	e.signalReconnect()
	if cancel != nil {
		cancel()
	}
}

// ProbeOrReconnect checks a live WebSocket via conn.Ping (e.g., on app foregrounding) without
// tearing down healthy connections, or wakes the reconnect loop immediately when disconnected.
func (e *Engine) ProbeOrReconnect() {
	e.mu.Lock()
	if e.stopped || e.state == StateLocalOnly || e.state == StateAuthExpired {
		e.mu.Unlock()
		return
	}
	connected := e.wsConnected
	e.mu.Unlock()

	if connected {
		select {
		case e.probeTriggerCh <- struct{}{}:
		default:
		}
		return
	}
	e.signalReconnect()
}

// Run drives debounced local pushes and the WebSocket wakeup connection until Close or ctx cancel.
func (e *Engine) Run(ctx context.Context) {
	loopCtx, loopCancel := context.WithCancel(ctx)
	defer loopCancel()
	go func() {
		select {
		case <-e.stopCh:
			loopCancel()
		case <-loopCtx.Done():
		}
	}()

	pushDone := make(chan struct{})
	go func() {
		defer close(pushDone)
		e.runDebouncedPushLoop(loopCtx)
	}()
	e.runWSLoop(loopCtx)
	loopCancel()
	<-pushDone
}

// Close stops background goroutines and closes any active WebSocket connection.
func (e *Engine) Close() {
	e.mu.Lock()
	cancel := e.wsCancel
	e.wsCancel = nil
	e.wsConnected = false
	if !e.stopped {
		e.stopped = true
		close(e.stopCh)
	}
	e.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (e *Engine) runDebouncedPushLoop(ctx context.Context) {
	var timer *time.Timer
	var timerC <-chan time.Time
	defer func() {
		if timer != nil {
			timer.Stop()
		}
	}()

	for {
		select {
		case <-ctx.Done():
			return
		case <-e.localTriggerCh:
			if timer == nil {
				timer = time.NewTimer(300 * time.Millisecond)
			} else {
				timer.Reset(300 * time.Millisecond)
			}
			timerC = timer.C
		case <-e.syncTriggerCh:
			if timer != nil {
				timer.Stop()
				timerC = nil
			}
			_ = e.SyncNow(ctx)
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
	wsCtx, wsCancel, gen, ok := e.registerWSContext(parentCtx, epoch)
	if !ok {
		return false, nil
	}

	conn, err := e.dialSyncWS(wsCtx, baseURL, epoch)
	if err != nil {
		e.clearWSConnection(gen)
		wsCancel()
		return false, err
	}
	if !e.markWSConnected(epoch, gen) {
		wsCancel()
		_ = conn.CloseNow()
		return false, nil
	}

	probeDone := make(chan struct{})
	go func() {
		defer close(probeDone)
		e.runWSProbeLoop(wsCtx, conn, wsCancel)
	}()
	defer func() {
		e.clearWSConnection(gen)
		wsCancel()
		_ = conn.CloseNow()
		<-probeDone
	}()

	e.triggerImmediateSync()

	for {
		_, data, err := conn.Read(wsCtx)
		if err != nil {
			return true, err
		}
		var msg syncproto.WakeupMessage
		if json.Unmarshal(data, &msg) == nil && msg.Type == "sync_needed" {
			e.triggerImmediateSync()
		}
	}
}

func (e *Engine) registerWSContext(parentCtx context.Context, epoch uint64) (context.Context, context.CancelFunc, uint64, bool) {
	wsCtx, wsCancel := context.WithCancel(parentCtx)
	// Guard against Logout/Close racing before wsCancel is registered.
	e.mu.Lock()
	if e.stopped || e.sessionEpoch != epoch || e.state == StateLocalOnly || e.state == StateAuthExpired {
		e.mu.Unlock()
		wsCancel()
		return nil, nil, 0, false
	}
	prevCancel := e.wsCancel
	e.wsGen++
	gen := e.wsGen
	e.wsCancel = wsCancel
	e.wsConnected = false
	e.mu.Unlock()
	if prevCancel != nil {
		prevCancel()
	}
	return wsCtx, wsCancel, gen, true
}

func (e *Engine) markWSConnected(epoch, gen uint64) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.stopped || e.sessionEpoch != epoch || e.wsGen != gen || e.wsCancel == nil ||
		e.state == StateLocalOnly || e.state == StateAuthExpired {
		return false
	}
	drainTrigger(e.probeTriggerCh)
	drainTrigger(e.reconnectTriggerCh)
	e.wsConnected = true
	return true
}

func (e *Engine) clearWSConnection(gen uint64) {
	e.mu.Lock()
	if e.wsGen == gen {
		e.wsCancel = nil
		e.wsConnected = false
	}
	e.mu.Unlock()
}

func (e *Engine) runWSProbeLoop(wsCtx context.Context, conn *websocket.Conn, wsCancel context.CancelFunc) {
	timeout := e.wsProbeTimeout
	if timeout <= 0 {
		timeout = defaultWSProbeTimeout
	}
	for {
		select {
		case <-wsCtx.Done():
			return
		case <-e.probeTriggerCh:
			probeCtx, probeCancel := context.WithTimeout(wsCtx, timeout)
			err := conn.Ping(probeCtx)
			probeCancel()
			if err != nil {
				if wsCtx.Err() == nil {
					e.signalReconnect()
					wsCancel()
				}
				return
			}
		}
	}
}

func (e *Engine) dialSyncWS(wsCtx context.Context, baseURL string, epoch uint64) (*websocket.Conn, error) {
	accessToken, err := e.secrets.Get(secretAccessToken)
	if err != nil {
		return nil, fmt.Errorf("read access token from keychain: %w", err)
	}
	if accessToken == "" {
		accessToken, err = e.refreshTokens(wsCtx, baseURL, epoch, "")
		if err != nil {
			return nil, err
		}
	}

	wsURL, err := httpToWSURL(baseURL + "/api/v1/sync/ws")
	if err != nil {
		return nil, err
	}

	conn, resp, err := dialWSOnce(wsCtx, wsURL, accessToken)
	if err != nil && resp != nil && resp.StatusCode == http.StatusUnauthorized {
		nextAccess, refErr := e.refreshTokens(wsCtx, baseURL, epoch, accessToken)
		if refErr != nil {
			return nil, refErr
		}
		conn, _, err = dialWSOnce(wsCtx, wsURL, nextAccess)
	}
	if err != nil {
		return nil, err
	}
	return conn, nil
}

func dialWSOnce(wsCtx context.Context, wsURL, accessToken string) (*websocket.Conn, *http.Response, error) {
	dialCtx, dialCancel := context.WithTimeout(wsCtx, 10*time.Second)
	defer dialCancel()
	return websocket.Dial(dialCtx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": []string{"Bearer " + accessToken}},
	})
}
