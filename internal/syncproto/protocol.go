package syncproto

import "encoding/json"

// EntityType identifies a syncable entity table in the wire protocol.
type EntityType string

const (
	// MaxEntityIDLen is the maximum byte length accepted for sync entity IDs (including composite task_tags keys).
	MaxEntityIDLen = 128
	// MaxRecordPayloadBytes is the maximum serialized JSON payload size accepted for a single synced entity.
	MaxRecordPayloadBytes = 256 * 1024
)

const (
	EntityList         EntityType = "list"
	EntityTask         EntityType = "task"
	EntitySubtask      EntityType = "subtask"
	EntityTag          EntityType = "tag"
	EntityTaskTag      EntityType = "task_tag"
	EntityFocusSession EntityType = "focus_session"
)

// ValidEntityType reports whether t is a supported syncable entity type.
func ValidEntityType(t EntityType) bool {
	switch t {
	case EntityList, EntityTask, EntitySubtask, EntityTag, EntityTaskTag, EntityFocusSession:
		return true
	default:
		return false
	}
}

// HealthResponse is returned by GET /healthz.
type HealthResponse struct {
	Status  string `json:"status"`
	DB      string `json:"db"`
	Version string `json:"version"`
	TimeMs  int64  `json:"timeMs"`
}

// ChangeRecord represents a single entity upsert or soft-delete exchanged during sync.
type ChangeRecord struct {
	EntityType      EntityType      `json:"entityType"`
	EntityID        string          `json:"entityId"`
	UpdatedAtMs     int64           `json:"updatedAtMs"`
	UpdatedByDevice string          `json:"updatedByDevice"`
	DeletedAtMs     *int64          `json:"deletedAtMs,omitempty"`
	ServerSeq       int64           `json:"serverSeq,omitempty"`
	Payload         json.RawMessage `json:"payload,omitempty"`
}

// PushRequest sends coalesced client outbox changes to the server.
type PushRequest struct {
	DeviceID string         `json:"deviceId"`
	Changes  []ChangeRecord `json:"changes"`
}

// PushResponse reports which pushed entity IDs were accepted vs rejected as stale.
type PushResponse struct {
	AcceptedIDs     []string `json:"acceptedIds"`
	RejectedStale   []string `json:"rejectedStale"`
	LatestServerSeq int64    `json:"latestServerSeq"`
}

// PullResponse returns ordered server changes strictly after the requested sequence.
type PullResponse struct {
	Changes []ChangeRecord `json:"changes"`
	NextSeq int64          `json:"nextSeq"`
	HasMore bool           `json:"hasMore"`
}

// WakeupMessage is broadcast over WebSocket to trigger an incremental pull on sibling devices.
type WakeupMessage struct {
	Type      string `json:"type"`
	ServerSeq int64  `json:"serverSeq"`
}
