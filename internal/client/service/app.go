package service

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/futuretea/tickgo/internal/client/store"
	"github.com/futuretea/tickgo/internal/syncproto"
)

// AppInfo exposes runtime and local database diagnostics to the frontend.
type AppInfo struct {
	Name          string      `json:"name"`
	Version       string      `json:"version"`
	OS            string      `json:"os"`
	Arch          string      `json:"arch"`
	GoVersion     string      `json:"goVersion"`
	DeviceID      string      `json:"deviceId"`
	DBPath        string      `json:"dbPath"`
	SchemaVersion int64       `json:"schemaVersion"`
	Stats         store.Stats `json:"stats"`
}

// AppService is bound to the MyGo WebView for runtime diagnostics, server health checks, and local backup portability.
type AppService struct {
	store         *store.Store
	version       string
	onMutate      MutationNotifier
	httpClient    *http.Client
	integrationMu sync.Mutex
}

// NewAppService creates an AppService backed by the local client store.
func NewAppService(st *store.Store, version string) *AppService {
	return &AppService{
		store:   st,
		version: version,
		httpClient: &http.Client{
			Timeout: 5 * time.Second,
		},
	}
}

// Info returns application runtime metadata and local SQLite statistics.
func (a *AppService) Info(ctx context.Context) (AppInfo, error) {
	ver, err := a.store.SchemaVersion(ctx)
	if err != nil {
		return AppInfo{}, fmt.Errorf("read schema version: %w", err)
	}
	stats, err := a.store.Stats(ctx)
	if err != nil {
		return AppInfo{}, fmt.Errorf("read local stats: %w", err)
	}
	return AppInfo{
		Name:          "TickGo",
		Version:       a.version,
		OS:            runtime.GOOS,
		Arch:          runtime.GOARCH,
		GoVersion:     runtime.Version(),
		DeviceID:      a.store.DeviceID(),
		DBPath:        a.store.Path(),
		SchemaVersion: ver,
		Stats:         stats,
	}, nil
}

// CheckServerHealth validates a self-hosted server URL and queries its GET /healthz endpoint.
func (a *AppService) CheckServerHealth(ctx context.Context, rawURL string) (syncproto.HealthResponse, error) {
	trimmed := strings.TrimSpace(rawURL)
	u, err := url.Parse(trimmed)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return syncproto.HealthResponse{}, fmt.Errorf("server URL must be a valid http(s) URL")
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/healthz"
	u.RawQuery = ""
	u.Fragment = ""

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return syncproto.HealthResponse{}, fmt.Errorf("build health request: %w", err)
	}
	resp, err := a.httpClient.Do(req)
	if err != nil {
		return syncproto.HealthResponse{}, fmt.Errorf("reach server: %w", err)
	}
	defer resp.Body.Close()

	var health syncproto.HealthResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&health); err != nil {
		return syncproto.HealthResponse{}, fmt.Errorf("decode health response (HTTP %d): %w", resp.StatusCode, err)
	}
	if resp.StatusCode != http.StatusOK {
		return health, fmt.Errorf("server unhealthy (HTTP %d: %s)", resp.StatusCode, health.Status)
	}
	return health, nil
}

// ExportData returns a portable, credential-free JSON backup of the local workspace.
func (a *AppService) ExportData(ctx context.Context) (store.ExportResult, error) {
	return a.store.ExportSnapshot(ctx, a.version)
}

// ImportData validates and merges a portable JSON backup into the local workspace,
// notifying UI windows and cloud sync whenever at least one record changes.
func (a *AppService) ImportData(ctx context.Context, rawJSON string, mode store.ImportConflictMode) (store.ImportResult, error) {
	res, err := a.store.ImportSnapshot(ctx, []byte(rawJSON), mode)
	if err != nil {
		return store.ImportResult{}, err
	}
	if res.TotalImported() > 0 {
		emitDataChanged("import", a.onMutate)
	}
	return res, nil
}
