package syncer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/futuretea/tickgo/internal/syncproto"
)

var (
	errAuthExpired   = errors.New("authentication expired; please sign in again")
	errSessionClosed = errors.New("session closed")
)

func (e *Engine) doAuthedJSON(ctx context.Context, method, baseURL, path string, epoch uint64, reqBody, dst any) (int, syncproto.APIError, error) {
	access, err := e.secrets.Get(secretAccessToken)
	if err != nil {
		return 0, syncproto.APIError{}, err
	}
	if access == "" {
		access, err = e.refreshTokens(ctx, baseURL, epoch, "")
		if err != nil {
			return http.StatusUnauthorized, syncproto.APIError{Code: syncproto.CodeUnauthorized}, err
		}
	}

	code, apiErr, err := e.doJSON(ctx, method, baseURL+path, access, reqBody, dst)
	if err != nil || code != http.StatusUnauthorized {
		return code, apiErr, err
	}

	// Singleflight refresh: if another goroutine already rotated tokens for this epoch, reuse immediately.
	nextAccess, err := e.refreshTokens(ctx, baseURL, epoch, access)
	if err != nil {
		return http.StatusUnauthorized, syncproto.APIError{Code: syncproto.CodeUnauthorized}, err
	}
	return e.doJSON(ctx, method, baseURL+path, nextAccess, reqBody, dst)
}

// refreshTokens serializes refresh-token rotation across SyncNow and WS reconnect so the same
// refresh token is never presented twice concurrently, and checks sessionEpoch before writing Keychain.
func (e *Engine) refreshTokens(ctx context.Context, baseURL string, epoch uint64, failedAccess string) (string, error) {
	e.refreshMu.Lock()
	defer e.refreshMu.Unlock()

	if !e.isEpochCurrent(epoch) {
		return "", errSessionClosed
	}

	// Another goroutine may have already refreshed while we waited for refreshMu.
	currentAccess, err := e.secrets.Get(secretAccessToken)
	if err != nil {
		return "", fmt.Errorf("read access token from keychain: %w", err)
	}
	if currentAccess != "" && currentAccess != failedAccess {
		return currentAccess, nil
	}

	refresh, err := e.secrets.Get(secretRefreshToken)
	if err != nil {
		return "", fmt.Errorf("read refresh token from keychain: %w", err)
	}
	if refresh == "" {
		return "", errAuthExpired
	}
	var resp syncproto.AuthResponse
	code, _, err := e.doJSON(ctx, http.MethodPost, baseURL+"/api/v1/auth/refresh", "", syncproto.AuthRefreshRequest{
		RefreshToken: refresh,
		DeviceID:     e.store.DeviceID(),
	}, &resp)
	if err != nil {
		return "", err
	}
	if code == http.StatusUnauthorized {
		return "", errAuthExpired
	}
	if code < 200 || code >= 300 {
		return "", fmt.Errorf("token refresh failed (HTTP %d)", code)
	}

	if err := e.persistRotatedTokens(epoch, resp.AccessToken, resp.RefreshToken); err != nil {
		return "", err
	}
	return resp.AccessToken, nil
}

func (e *Engine) persistRotatedTokens(epoch uint64, accessToken, refreshToken string) error {
	// Guard against Logout/re-login occurring while HTTP refresh was in flight.
	if !e.isEpochCurrent(epoch) {
		return errSessionClosed
	}
	// Persist refresh token BEFORE access token: the server has already rotated and revoked the
	// prior refresh token, so saving the new refresh token first ensures a partial Keychain write
	// failure self-heals on the next 401 instead of replaying a revoked token (ErrTokenReuse).
	if err := e.secrets.Set(secretRefreshToken, refreshToken); err != nil {
		return fmt.Errorf("store refresh token in keychain: %w", err)
	}
	if err := e.secrets.Set(secretAccessToken, accessToken); err != nil {
		_ = e.secrets.Delete(secretAccessToken)
		return fmt.Errorf("store access token in keychain: %w", err)
	}
	return nil
}

func (e *Engine) isEpochCurrent(epoch uint64) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return !e.stopped && e.sessionEpoch == epoch && e.state != StateLocalOnly
}

func (e *Engine) doJSON(ctx context.Context, method, fullURL, bearer string, reqBody, dst any) (int, syncproto.APIError, error) {
	var bodyReader io.Reader
	if reqBody != nil {
		b, err := json.Marshal(reqBody)
		if err != nil {
			return 0, syncproto.APIError{}, err
		}
		bodyReader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, fullURL, bodyReader)
	if err != nil {
		return 0, syncproto.APIError{}, err
	}
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}

	resp, err := e.httpClient.Do(req)
	if err != nil {
		return 0, syncproto.APIError{}, err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8*1024*1024))
	if err != nil {
		return resp.StatusCode, syncproto.APIError{}, err
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		if dst != nil && len(raw) > 0 {
			if err := json.Unmarshal(raw, dst); err != nil {
				return resp.StatusCode, syncproto.APIError{}, err
			}
		}
		return resp.StatusCode, syncproto.APIError{}, nil
	}

	var apiErr syncproto.APIError
	_ = json.Unmarshal(raw, &apiErr)
	return resp.StatusCode, apiErr, nil
}

func (e *Engine) classifyAndSetErrorIfEpoch(ctx context.Context, epoch uint64, err error) {
	if errors.Is(err, errSessionClosed) {
		return
	}
	if errors.Is(err, errAuthExpired) {
		e.setStateIfEpoch(ctx, epoch, StateAuthExpired, err.Error())
		return
	}
	var netErr net.Error
	var urlErr *url.Error
	if errors.As(err, &netErr) || errors.As(err, &urlErr) {
		e.setStateIfEpoch(ctx, epoch, StateOffline, err.Error())
		return
	}
	e.setStateIfEpoch(ctx, epoch, StateError, err.Error())
}

func normalizeServerURL(raw string) (string, error) {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	u, err := url.Parse(trimmed)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", errors.New("server URL must be a valid http:// or https:// address")
	}
	return u.String(), nil
}

func httpToWSURL(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", err
	}
	switch u.Scheme {
	case "http":
		u.Scheme = "ws"
	case "https":
		u.Scheme = "wss"
	default:
		return "", fmt.Errorf("unsupported scheme %q", u.Scheme)
	}
	return u.String(), nil
}

func isInsecureRemoteHTTP(rawURL string) bool {
	if rawURL == "" {
		return false
	}
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "http" {
		return false
	}
	host := u.Hostname()
	return host != "localhost" && host != "127.0.0.1" && host != "::1"
}

func formatAPIError(code int, apiErr syncproto.APIError) error {
	if apiErr.Message != "" {
		return fmt.Errorf("%s (HTTP %d)", apiErr.Message, code)
	}
	return fmt.Errorf("server request failed (HTTP %d)", code)
}
