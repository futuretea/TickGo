package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// MaxResponseBytes caps upstream LLM HTTP response bodies at 2 MiB.
const MaxResponseBytes = 2 << 20

const (
	defaultRequestTimeout    = 60 * time.Second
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

func chatCompletionsURL(base *url.URL) string {
	cloned := *base
	if !strings.HasSuffix(cloned.Path, "/chat/completions") {
		cloned.Path = strings.TrimRight(cloned.Path, "/") + "/chat/completions"
	}
	return cloned.String()
}

type chatCompletionReq struct {
	Model       string        `json:"model"`
	Messages    []chatMessage `json:"messages"`
	Temperature float64       `json:"temperature"`
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

func (e *Engine) callChatCompletions(
	ctx context.Context,
	baseURL *url.URL,
	model, apiKey, systemPrompt, userPrompt string,
) (string, error) {
	bodyBytes, err := json.Marshal(chatCompletionReq{
		Model: model,
		Messages: []chatMessage{
			{Role: "system", Content: systemPrompt},
			{Role: "user", Content: userPrompt},
		},
		Temperature: 0.2,
	})
	if err != nil {
		return "", fmt.Errorf("encode chat request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, chatCompletionsURL(baseURL), bytes.NewReader(bodyBytes))
	if err != nil {
		return "", fmt.Errorf("build chat request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}

	resp, err := e.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("reach AI endpoint: %s", sanitizeSecretText(err.Error(), apiKey))
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return "", fmt.Errorf("AI endpoint returned redirect (HTTP %d); redirects are blocked to protect credentials", resp.StatusCode)
	}

	rawResp, err := readBoundedBody(resp.Body, MaxResponseBytes)
	if err != nil {
		return "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("AI endpoint returned HTTP %d: %s", resp.StatusCode, extractUpstreamError(rawResp, apiKey))
	}
	return decodeAssistantContent(rawResp)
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

func decodeAssistantContent(raw []byte) (string, error) {
	var envelope struct {
		Choices []struct {
			Message struct {
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return "", fmt.Errorf("decode AI response envelope: %w", err)
	}
	if len(envelope.Choices) == 0 {
		return "", errors.New("AI response contained no choices")
	}
	rawContent := bytes.TrimSpace(envelope.Choices[0].Message.Content)
	if len(rawContent) == 0 || bytes.Equal(rawContent, []byte("null")) {
		return "", errors.New("AI response contained empty assistant content")
	}
	var text string
	if err := json.Unmarshal(rawContent, &text); err == nil {
		return text, nil
	}
	// Support OpenAI multi-part content arrays: [{"type":"text","text":"..."}].
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(rawContent, &parts); err == nil {
		var sb strings.Builder
		for _, p := range parts {
			sb.WriteString(p.Text)
		}
		if sb.Len() > 0 {
			return sb.String(), nil
		}
	}
	return "", errors.New("unsupported assistant content structure")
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

func truncateSnippet(s string, maxRunes int) string {
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes]) + "…"
}

// extractJSONObject strips reasoning <think> blocks and Markdown fences, then locates the
// first balanced, valid JSON object using a string/escape-aware scanner.
func extractJSONObject(raw string) (string, error) {
	cleaned := stripThinkBlocks(raw)
	cleaned = stripCodeFences(cleaned)
	for i := 0; i < len(cleaned); i++ {
		if cleaned[i] != '{' {
			continue
		}
		end, ok := findBalancedObjectEnd(cleaned, i)
		if !ok {
			continue
		}
		candidate := cleaned[i : end+1]
		if json.Valid([]byte(candidate)) {
			return candidate, nil
		}
	}
	return "", errors.New("AI response did not contain a valid JSON object")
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
