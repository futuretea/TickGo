package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
)

const maxDiscoveredModels = 200

// ListModels fetches available model IDs from the configured or draft provider endpoint
// without leaking saved Keychain credentials across presets or origins.
func (e *Engine) ListModels(ctx context.Context, in ListModelsInput) ([]ModelInfo, error) {
	if !in.Preset.Valid() {
		return nil, fmt.Errorf("%w: invalid provider preset %q", ErrInvalidAIInput, in.Preset)
	}
	normURL, origin, err := ValidateBaseURL(in.BaseURL)
	if err != nil {
		return nil, err
	}

	e.cfgMu.Lock()
	saved, loadErr := e.loadStoredConfig(ctx)
	e.cfgMu.Unlock()
	if loadErr != nil {
		return nil, loadErr
	}
	apiKey, err := e.resolveAPIKeyForOrigin(saved, in.Preset, origin, in.APIKey)
	if err != nil {
		return nil, err
	}

	reqCtx, cancel := context.WithTimeout(ctx, connectionTestTimeout)
	defer cancel()
	client := newPinnedHTTPClient(e.httpClient, in.Preset, origin, apiKey, MaxResponseBytes, connectionTestTimeout)

	switch in.Preset {
	case PresetAnthropic:
		return fetchAnthropicModels(reqCtx, client, normURL, apiKey)
	case PresetGoogle:
		return fetchGoogleModels(reqCtx, client, normURL, apiKey)
	case PresetOllama:
		models, mErr := fetchOpenAIModels(reqCtx, client, normURL, apiKey)
		if mErr == nil && len(models) > 0 {
			return models, nil
		}
		return fetchOllamaTagModels(reqCtx, client, origin, apiKey)
	default:
		return fetchOpenAIModels(reqCtx, client, normURL, apiKey)
	}
}

func fetchOpenAIModels(ctx context.Context, client *http.Client, base *url.URL, apiKey string) ([]ModelInfo, error) {
	u := *base
	if !strings.HasSuffix(u.Path, "/models") {
		u.Path = strings.TrimRight(u.Path, "/") + "/models"
	}
	headers := map[string]string{}
	if apiKey != "" {
		headers["Authorization"] = "Bearer " + apiKey
	}
	body, err := doModelsGET(ctx, client, u.String(), headers, apiKey)
	if err != nil {
		return nil, err
	}
	var payload struct {
		Data []struct {
			ID      string `json:"id"`
			Name    string `json:"name"`
			OwnedBy string `json:"owned_by"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("parse models response: %w", err)
	}
	out := make([]ModelInfo, 0, len(payload.Data))
	for _, m := range payload.Data {
		id := strings.TrimSpace(m.ID)
		if id == "" {
			continue
		}
		out = append(out, ModelInfo{ID: id, Name: strings.TrimSpace(m.Name), OwnedBy: strings.TrimSpace(m.OwnedBy)})
	}
	return normalizeModelList(out), nil
}

func fetchOllamaTagModels(ctx context.Context, client *http.Client, origin, apiKey string) ([]ModelInfo, error) {
	headers := map[string]string{}
	if apiKey != "" {
		headers["Authorization"] = "Bearer " + apiKey
	}
	body, err := doModelsGET(ctx, client, origin+"/api/tags", headers, apiKey)
	if err != nil {
		return nil, err
	}
	var payload struct {
		Models []struct {
			Name  string `json:"name"`
			Model string `json:"model"`
		} `json:"models"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("parse ollama tags response: %w", err)
	}
	out := make([]ModelInfo, 0, len(payload.Models))
	for _, m := range payload.Models {
		id := strings.TrimSpace(m.Name)
		if id == "" {
			id = strings.TrimSpace(m.Model)
		}
		if id != "" {
			out = append(out, ModelInfo{ID: id, OwnedBy: "ollama"})
		}
	}
	return normalizeModelList(out), nil
}

func fetchAnthropicModels(ctx context.Context, client *http.Client, base *url.URL, apiKey string) ([]ModelInfo, error) {
	u := *base
	p := strings.TrimRight(u.Path, "/")
	switch {
	case strings.HasSuffix(p, "/models"):
		u.Path = p
	case strings.HasSuffix(p, "/v1"):
		u.Path = p + "/models"
	default:
		u.Path = p + "/v1/models"
	}
	headers := map[string]string{"anthropic-version": "2023-06-01"}
	if apiKey != "" {
		headers["x-api-key"] = apiKey
	}
	body, err := doModelsGET(ctx, client, u.String(), headers, apiKey)
	if err != nil {
		return nil, err
	}
	var payload struct {
		Data []struct {
			ID          string `json:"id"`
			DisplayName string `json:"display_name"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("parse anthropic models response: %w", err)
	}
	out := make([]ModelInfo, 0, len(payload.Data))
	for _, m := range payload.Data {
		id := strings.TrimSpace(m.ID)
		if id != "" {
			out = append(out, ModelInfo{ID: id, Name: strings.TrimSpace(m.DisplayName), OwnedBy: "anthropic"})
		}
	}
	return normalizeModelList(out), nil
}

func fetchGoogleModels(ctx context.Context, client *http.Client, base *url.URL, apiKey string) ([]ModelInfo, error) {
	u := *base
	p := strings.TrimRight(u.Path, "/")
	switch {
	case strings.HasSuffix(p, "/models"):
		u.Path = p
	case strings.HasSuffix(p, "/v1beta") || strings.HasSuffix(p, "/v1"):
		u.Path = p + "/models"
	default:
		u.Path = p + "/v1beta/models"
	}
	headers := map[string]string{}
	if apiKey != "" {
		headers["x-goog-api-key"] = apiKey
	}
	body, err := doModelsGET(ctx, client, u.String(), headers, apiKey)
	if err != nil {
		return nil, err
	}
	var payload struct {
		Models []struct {
			Name                       string   `json:"name"`
			DisplayName                string   `json:"displayName"`
			SupportedGenerationMethods []string `json:"supportedGenerationMethods"`
		} `json:"models"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("parse google models response: %w", err)
	}
	out := make([]ModelInfo, 0, len(payload.Models))
	for _, m := range payload.Models {
		if len(m.SupportedGenerationMethods) > 0 && !containsString(m.SupportedGenerationMethods, "generateContent") {
			continue
		}
		id := strings.TrimPrefix(strings.TrimSpace(m.Name), "models/")
		if id != "" {
			out = append(out, ModelInfo{ID: id, Name: strings.TrimSpace(m.DisplayName), OwnedBy: "google"})
		}
	}
	return normalizeModelList(out), nil
}

func doModelsGET(ctx context.Context, client *http.Client, rawURL string, headers map[string]string, apiKey string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, fmt.Errorf("build models request: %w", err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch models: %s", sanitizeErrorMessage(err, apiKey))
	}
	defer resp.Body.Close()

	body, err := readBoundedBody(resp.Body, MaxResponseBytes)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("models endpoint returned HTTP %d: %s", resp.StatusCode, extractUpstreamError(body, apiKey))
	}
	return body, nil
}

func normalizeModelList(in []ModelInfo) []ModelInfo {
	seen := make(map[string]struct{}, len(in))
	out := make([]ModelInfo, 0, len(in))
	for _, m := range in {
		if _, dup := seen[m.ID]; dup {
			continue
		}
		seen[m.ID] = struct{}{}
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	if len(out) > maxDiscoveredModels {
		out = out[:maxDiscoveredModels]
	}
	return out
}

func containsString(list []string, target string) bool {
	for _, item := range list {
		if item == target {
			return true
		}
	}
	return false
}
