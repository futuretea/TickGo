package ai

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"charm.land/fantasy/jsonrepair"
)

const (
	// MaxResponseBytes caps non-streaming HTTP response bodies (e.g., /models, ping) at 2 MiB.
	MaxResponseBytes = 2 << 20
	// MaxStreamBytes caps a single SSE streaming response body at 4 MiB.
	MaxStreamBytes = 4 << 20

	defaultRequestTimeout    = 90 * time.Second
	connectionTestTimeout    = 10 * time.Second
	maxSanitizedErrorSnippet = 320
)

func newSafeHTTPClient() *http.Client {
	return &http.Client{
		Timeout: defaultRequestTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// newPinnedHTTPClient builds a per-request HTTP client that enforces:
// 1. Strict origin pinning (never sends credentials to another scheme/host/port).
// 2. Positive outbound header hygiene & preset-scoped auth injection (blocks host env-var credentials and custom headers).
// 3. No 3xx redirect following (blocks credential forwarding on redirects).
// 4. Hard response body byte cap (prevents OOM from oversized or hostile streams).
func newPinnedHTTPClient(
	base *http.Client,
	preset ProviderPreset,
	expectedOrigin, expectedAPIKey string,
	maxBytes int64,
	timeout time.Duration,
) *http.Client {
	rt := http.DefaultTransport
	if base != nil && base.Transport != nil {
		rt = base.Transport
	}
	return &http.Client{
		Timeout: timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
		Transport: &safeRoundTripper{
			base:           rt,
			preset:         preset,
			expectedOrigin: expectedOrigin,
			expectedAPIKey: expectedAPIKey,
			maxBytes:       maxBytes,
		},
	}
}

type safeRoundTripper struct {
	base           http.RoundTripper
	preset         ProviderPreset
	expectedOrigin string
	expectedAPIKey string
	maxBytes       int64
}

func (s *safeRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	actualOrigin := strings.ToLower(req.URL.Scheme) + "://" + strings.ToLower(req.URL.Host)
	if s.expectedOrigin != "" && actualOrigin != s.expectedOrigin {
		return nil, fmt.Errorf("blocked AI request to unexpected origin %q (expected %q)", actualOrigin, s.expectedOrigin)
	}
	cloned := req.Clone(req.Context())
	sanitizeOutboundRequest(cloned, s.preset, s.expectedAPIKey)
	resp, err := s.base.RoundTrip(cloned)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("AI endpoint returned redirect (HTTP %d); redirects are blocked to protect credentials", resp.StatusCode)
	}
	if s.maxBytes > 0 && resp.Body != nil {
		resp.Body = &boundedReadCloser{rc: resp.Body, limit: s.maxBytes}
	}
	return resp, nil
}

// sanitizeOutboundRequest rebuilds outbound headers from an explicit non-credential protocol allowlist,
// strips query-string API keys, and attaches at most one auth header matching the selected preset.
func sanitizeOutboundRequest(req *http.Request, preset ProviderPreset, expectedAPIKey string) {
	clean := make(http.Header, len(req.Header))
	for k, vals := range req.Header {
		if isAllowedOutboundHeader(k) {
			cp := make([]string, len(vals))
			copy(cp, vals)
			clean[http.CanonicalHeaderKey(k)] = cp
		}
	}
	if expectedAPIKey != "" {
		switch preset {
		case PresetAnthropic:
			clean.Set("X-Api-Key", expectedAPIKey)
		case PresetGoogle:
			clean.Set("X-Goog-Api-Key", expectedAPIKey)
		default:
			clean.Set("Authorization", "Bearer "+expectedAPIKey)
		}
	}
	req.Header = clean
	if req.URL.RawQuery != "" {
		q := req.URL.Query()
		if q.Has("key") {
			q.Del("key")
			req.URL.RawQuery = q.Encode()
		}
	}
}

func isAllowedOutboundHeader(name string) bool {
	switch http.CanonicalHeaderKey(name) {
	case "Accept", "Accept-Encoding", "Cache-Control", "Content-Type", "Content-Encoding",
		"User-Agent", "Anthropic-Version", "Anthropic-Beta", "X-Goog-Api-Client",
		"X-Server-Timeout", "Http-Referer", "X-Title":
		return true
	default:
		return false
	}
}

type boundedReadCloser struct {
	rc    io.ReadCloser
	limit int64
	read  int64
}

func (b *boundedReadCloser) Read(p []byte) (int, error) {
	if b.read > b.limit {
		return 0, fmt.Errorf("AI response exceeded %d byte limit", b.limit)
	}
	if b.read == b.limit {
		var probe [1]byte
		n, err := b.rc.Read(probe[:])
		if n > 0 {
			b.read += int64(n)
			return 0, fmt.Errorf("AI response exceeded %d byte limit", b.limit)
		}
		if err == nil {
			return 0, nil
		}
		return 0, err
	}
	rem := b.limit - b.read
	if int64(len(p)) > rem+1 {
		p = p[:rem+1]
	}
	n, err := b.rc.Read(p)
	b.read += int64(n)
	if b.read > b.limit {
		return 0, fmt.Errorf("AI response exceeded %d byte limit", b.limit)
	}
	return n, err
}

func (b *boundedReadCloser) Close() error {
	return b.rc.Close()
}

func readBoundedBody(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, fmt.Errorf("read AI response body: %w", err)
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("AI response exceeded %d byte limit", limit)
	}
	return data, nil
}

func extractUpstreamError(raw []byte, secret string) string {
	var parsed struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &parsed); err == nil && strings.TrimSpace(parsed.Error.Message) != "" {
		return truncateSnippet(sanitizeSecretText(parsed.Error.Message, secret), maxSanitizedErrorSnippet)
	}
	var flat struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(raw, &flat); err == nil && strings.TrimSpace(flat.Error) != "" {
		return truncateSnippet(sanitizeSecretText(flat.Error, secret), maxSanitizedErrorSnippet)
	}
	return truncateSnippet(sanitizeSecretText(strings.TrimSpace(string(raw)), secret), maxSanitizedErrorSnippet)
}

func sanitizeSecretText(text, secret string) string {
	if secret == "" {
		return text
	}
	return strings.ReplaceAll(text, secret, "[REDACTED]")
}

func sanitizeErrorMessage(err error, secret string) string {
	if err == nil {
		return ""
	}
	return truncateSnippet(sanitizeSecretText(strings.TrimSpace(err.Error()), secret), maxSanitizedErrorSnippet)
}

func truncateSnippet(s string, maxRunes int) string {
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes]) + "…"
}

// extractJSONObject strips reasoning <think> blocks and Markdown fences, then locates the
// first balanced, valid JSON object (with jsonrepair fallback for minor trailing commas/syntax drift).
func extractJSONObject(raw string) (string, error) {
	cleaned := stripCodeFences(stripThinkBlocks(raw))
	if obj, ok := findFirstValidJSONObject(cleaned); ok {
		return obj, nil
	}
	repaired, err := jsonrepair.RepairJSON(cleaned)
	if err == nil {
		if obj, ok := findFirstValidJSONObject(repaired); ok {
			return obj, nil
		}
	}
	return "", errors.New("AI response did not contain a valid JSON object")
}

func repairJSONObject(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(trimmed, "{") && json.Valid([]byte(trimmed)) {
		return trimmed, nil
	}
	return extractJSONObject(raw)
}

func findFirstValidJSONObject(s string) (string, bool) {
	for i := 0; i < len(s); i++ {
		if s[i] != '{' {
			continue
		}
		end, ok := findBalancedObjectEnd(s, i)
		if !ok {
			continue
		}
		candidate := s[i : end+1]
		if json.Valid([]byte(candidate)) {
			return candidate, true
		}
	}
	return "", false
}

func stripThinkBlocks(s string) string {
	for {
		lower := asciiLower(s)
		start := strings.Index(lower, "<think>")
		if start < 0 {
			return s
		}
		endRel := strings.Index(lower[start+7:], "</think>")
		if endRel < 0 {
			return s[:start]
		}
		s = s[:start] + s[start+7+endRel+8:]
	}
}

// asciiLower lowercases only ASCII A-Z so byte offsets stay strictly 1:1 with s across all UTF-8 runes.
func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + ('a' - 'A')
		}
	}
	return string(b)
}

func stripCodeFences(s string) string {
	trimmed := strings.TrimSpace(s)
	if strings.HasPrefix(trimmed, "```") {
		if nl := strings.IndexByte(trimmed, '\n'); nl >= 0 {
			trimmed = trimmed[nl+1:]
		}
		if end := strings.LastIndex(trimmed, "```"); end >= 0 {
			trimmed = trimmed[:end]
		}
	}
	return strings.TrimSpace(trimmed)
}

func findBalancedObjectEnd(s string, start int) (int, bool) {
	depth := 0
	inString := false
	escaped := false
	for i := start; i < len(s); i++ {
		ch := s[i]
		if inString {
			if escaped {
				escaped = false
				continue
			}
			if ch == '\\' {
				escaped = true
			} else if ch == '"' {
				inString = false
			}
			continue
		}
		switch ch {
		case '"':
			inString = true
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return i, true
			}
		}
	}
	return -1, false
}
