package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
)

const (
	aiConfigMetaKey = "ai_config_json"
	secretKeyPrefix = "ai_api_key:"
)

// ProviderPreset identifies a built-in OpenAI-compatible provider preset.
type ProviderPreset string

const (
	PresetOllama     ProviderPreset = "ollama"
	PresetDeepSeek   ProviderPreset = "deepseek"
	PresetOpenAI     ProviderPreset = "openai"
	PresetAnthropic  ProviderPreset = "anthropic"
	PresetGoogle     ProviderPreset = "google"
	PresetOpenRouter ProviderPreset = "openrouter"
	PresetCustom     ProviderPreset = "custom"
)

// Valid reports whether p is a supported provider preset.
func (p ProviderPreset) Valid() bool {
	switch p {
	case PresetOllama, PresetDeepSeek, PresetOpenAI, PresetAnthropic, PresetGoogle, PresetOpenRouter, PresetCustom:
		return true
	default:
		return false
	}
}

// SecretStore abstracts OS credential storage (duck-typed with secrets.KeychainSecrets).
type SecretStore interface {
	Get(key string) (string, error)
	Set(key, value string) error
	Delete(key string) error
}

// ConfigView is the non-secret AI configuration safe to return to the frontend WebView.
type ConfigView struct {
	Enabled         bool           `json:"enabled"`
	Preset          ProviderPreset `json:"preset"`
	BaseURL         string         `json:"baseUrl"`
	Model           string         `json:"model"`
	HasApiKey       bool           `json:"hasApiKey"`
	KeychainWarning string         `json:"keychainWarning,omitempty"`
}

// SaveConfigInput carries user-edited AI settings; APIKey is stored only in SecretStore.
type SaveConfigInput struct {
	Enabled     bool           `json:"enabled"`
	Preset      ProviderPreset `json:"preset"`
	BaseURL     string         `json:"baseUrl"`
	Model       string         `json:"model"`
	APIKey      string         `json:"apiKey,omitempty"`
	ClearAPIKey bool           `json:"clearApiKey,omitempty"`
}

// ConnectionTestInput tests either saved settings or an unsaved draft without leaking keys across origins.
type ConnectionTestInput struct {
	Preset  ProviderPreset `json:"preset"`
	BaseURL string         `json:"baseUrl"`
	Model   string         `json:"model"`
	APIKey  string         `json:"apiKey,omitempty"`
}

// ConnectionTestResult summarizes an endpoint health/completion check.
type ConnectionTestResult struct {
	OK        bool   `json:"ok"`
	Model     string `json:"model"`
	LatencyMs int64  `json:"latencyMs"`
	Message   string `json:"message"`
}

// ListModelsInput queries available models from a saved or draft endpoint without leaking keys across origins.
type ListModelsInput struct {
	Preset  ProviderPreset `json:"preset"`
	BaseURL string         `json:"baseUrl"`
	APIKey  string         `json:"apiKey,omitempty"`
}

// ModelInfo describes a single dynamically discovered model from a provider's models endpoint.
type ModelInfo struct {
	ID      string `json:"id"`
	Name    string `json:"name,omitempty"`
	OwnedBy string `json:"ownedBy,omitempty"`
}

// StreamEvent carries incremental streaming progress, reasoning deltas, or preview text to the frontend.
type StreamEvent struct {
	Kind  string `json:"kind"`
	Delta string `json:"delta,omitempty"`
	Chars int    `json:"chars,omitempty"`
}

// StreamSink receives incremental streaming events during AI proposal or review generation.
type StreamSink func(StreamEvent)

type storedConfig struct {
	Enabled    bool                      `json:"enabled"`
	Preset     ProviderPreset            `json:"preset"`
	BaseURL    string                    `json:"baseUrl"`
	Model      string                    `json:"model"`
	KeyOrigins map[ProviderPreset]string `json:"keyOrigins,omitempty"`
}

func defaultStoredConfig() storedConfig {
	return storedConfig{
		Enabled:    false,
		Preset:     PresetOllama,
		BaseURL:    "http://127.0.0.1:11434/v1",
		Model:      "qwen3:8b",
		KeyOrigins: map[ProviderPreset]string{},
	}
}

func presetSecretKey(p ProviderPreset) string {
	return secretKeyPrefix + string(p)
}

// ValidateBaseURL verifies raw is an http(s) URL without embedded credentials, query, or fragment.
// Returns the normalized URL and canonical lower-case origin ("scheme://host[:port]").
func ValidateBaseURL(raw string) (*url.URL, string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, "", fmt.Errorf("%w: baseUrl cannot be empty", ErrInvalidAIInput)
	}
	if strings.ContainsAny(trimmed, " \t\r\n") {
		return nil, "", fmt.Errorf("%w: baseUrl cannot contain whitespace", ErrInvalidAIInput)
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return nil, "", fmt.Errorf("%w: invalid baseUrl: %v", ErrInvalidAIInput, err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil, "", fmt.Errorf("%w: baseUrl scheme must be http or https", ErrInvalidAIInput)
	}
	if u.Host == "" || u.Hostname() == "" {
		return nil, "", fmt.Errorf("%w: baseUrl must include a host", ErrInvalidAIInput)
	}
	if u.User != nil {
		return nil, "", fmt.Errorf("%w: baseUrl must not include embedded credentials", ErrInvalidAIInput)
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return nil, "", fmt.Errorf("%w: baseUrl must not include query parameters or fragments", ErrInvalidAIInput)
	}
	u.Scheme = scheme
	u.Host = strings.ToLower(u.Host)
	u.Path = strings.TrimRight(u.Path, "/")
	origin := scheme + "://" + u.Host
	return u, origin, nil
}

// GetConfig returns the current non-secret AI config view, degrading gracefully on Keychain read errors.
func (e *Engine) GetConfig(ctx context.Context) (ConfigView, error) {
	e.cfgMu.Lock()
	defer e.cfgMu.Unlock()
	cfg, err := e.loadStoredConfig(ctx)
	if err != nil {
		return ConfigView{}, err
	}
	return e.buildConfigView(cfg), nil
}

// SaveConfig serializes Keychain-first credential writes and non-secret sync_meta updates.
func (e *Engine) SaveConfig(ctx context.Context, in SaveConfigInput) (ConfigView, error) {
	if !in.Preset.Valid() {
		return ConfigView{}, fmt.Errorf("%w: invalid provider preset %q", ErrInvalidAIInput, in.Preset)
	}
	normURL, origin, err := ValidateBaseURL(in.BaseURL)
	if err != nil {
		return ConfigView{}, err
	}
	model := strings.TrimSpace(in.Model)
	if model == "" {
		return ConfigView{}, fmt.Errorf("%w: model name cannot be empty", ErrInvalidAIInput)
	}

	e.cfgMu.Lock()
	defer e.cfgMu.Unlock()

	current, err := e.loadStoredConfig(ctx)
	if err != nil {
		return ConfigView{}, err
	}
	prevOrigin := current.KeyOrigins[in.Preset]
	wroteKeyForNewOrigin := !in.ClearAPIKey && strings.TrimSpace(in.APIKey) != "" && prevOrigin != origin
	nextOrigins := cloneOrigins(current.KeyOrigins)
	if err := e.syncSecretForSave(in, origin, nextOrigins); err != nil {
		return ConfigView{}, err
	}

	next := storedConfig{
		Enabled:    in.Enabled,
		Preset:     in.Preset,
		BaseURL:    normURL.String(),
		Model:      model,
		KeyOrigins: nextOrigins,
	}
	raw, err := json.Marshal(next)
	if err != nil {
		return ConfigView{}, fmt.Errorf("encode ai config: %w", err)
	}
	if err := e.store.SetMeta(ctx, aiConfigMetaKey, string(raw)); err != nil {
		// Best-effort compensate so a newly written key for origin O2 is never left bound to stale origin O1.
		if wroteKeyForNewOrigin && e.secrets != nil {
			_ = e.secrets.Delete(presetSecretKey(in.Preset))
		}
		return ConfigView{}, fmt.Errorf("persist ai config: %w", err)
	}
	return e.buildConfigView(next), nil
}

func (e *Engine) syncSecretForSave(in SaveConfigInput, origin string, origins map[ProviderPreset]string) error {
	keyName := presetSecretKey(in.Preset)
	trimmedKey := strings.TrimSpace(in.APIKey)

	switch {
	case in.ClearAPIKey:
		if e.secrets != nil {
			if err := e.secrets.Delete(keyName); err != nil {
				return fmt.Errorf("clear API key from keychain: %w", err)
			}
		}
		delete(origins, in.Preset)
		return nil
	case trimmedKey != "":
		if e.secrets == nil {
			return errors.New("keychain storage is unavailable")
		}
		if err := e.secrets.Set(keyName, trimmedKey); err != nil {
			return fmt.Errorf("save API key to keychain: %w", err)
		}
		origins[in.Preset] = origin
		return nil
	default:
		// If origin changed for this preset without supplying a new key, detach & delete stale key to prevent cross-origin leak.
		if prevOrigin, ok := origins[in.Preset]; ok && prevOrigin != origin {
			if e.secrets != nil {
				if err := e.secrets.Delete(keyName); err != nil {
					return fmt.Errorf("clear stale API key on origin change: %w", err)
				}
			}
			delete(origins, in.Preset)
		}
		return nil
	}
}

func (e *Engine) loadStoredConfig(ctx context.Context) (storedConfig, error) {
	raw, err := e.store.GetMeta(ctx, aiConfigMetaKey)
	if err != nil {
		return storedConfig{}, fmt.Errorf("read ai config: %w", err)
	}
	if strings.TrimSpace(raw) == "" {
		return defaultStoredConfig(), nil
	}
	var cfg storedConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return defaultStoredConfig(), nil
	}
	if !cfg.Preset.Valid() {
		cfg.Preset = PresetOllama
	}
	if cfg.KeyOrigins == nil {
		cfg.KeyOrigins = map[ProviderPreset]string{}
	}
	return cfg, nil
}

func (e *Engine) buildConfigView(cfg storedConfig) ConfigView {
	view := ConfigView{
		Enabled: cfg.Enabled,
		Preset:  cfg.Preset,
		BaseURL: cfg.BaseURL,
		Model:   cfg.Model,
	}
	if e.secrets == nil {
		return view
	}
	_, origin, err := ValidateBaseURL(cfg.BaseURL)
	if err != nil || cfg.KeyOrigins[cfg.Preset] == "" || cfg.KeyOrigins[cfg.Preset] != origin {
		return view
	}
	val, secErr := e.secrets.Get(presetSecretKey(cfg.Preset))
	if secErr != nil {
		if errors.Is(secErr, errors.ErrUnsupported) {
			view.KeychainWarning = "系统钥匙串在当前环境不可用，云端 API Key 无法读取，仍可使用免密钥的本地 Ollama。"
		} else {
			view.KeychainWarning = "读取系统钥匙串失败，请检查系统凭据访问权限。"
		}
		return view
	}
	view.HasApiKey = strings.TrimSpace(val) != ""
	return view
}

func (e *Engine) resolveAPIKeyForOrigin(cfg storedConfig, targetPreset ProviderPreset, targetOrigin, explicitKey string) (string, error) {
	if trimmed := strings.TrimSpace(explicitKey); trimmed != "" {
		return trimmed, nil
	}
	if e.secrets == nil {
		return "", nil
	}
	// Never inherit keys across presets or origins.
	if targetPreset != cfg.Preset {
		return "", nil
	}
	if cfg.KeyOrigins[targetPreset] == "" || cfg.KeyOrigins[targetPreset] != targetOrigin {
		return "", nil
	}
	val, err := e.secrets.Get(presetSecretKey(targetPreset))
	if err != nil {
		if errors.Is(err, errors.ErrUnsupported) {
			return "", nil
		}
		return "", fmt.Errorf("read API key from keychain: %w", err)
	}
	return strings.TrimSpace(val), nil
}

func cloneOrigins(src map[ProviderPreset]string) map[ProviderPreset]string {
	out := make(map[ProviderPreset]string, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out
}
