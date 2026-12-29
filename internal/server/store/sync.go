package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	"github.com/futuretea/tickgo/internal/domain"
	"github.com/futuretea/tickgo/internal/syncproto"
)

const (
	// MaxPushBatchSize caps the number of change records accepted in a single push request.
	MaxPushBatchSize = 500
	// MaxRecordPayloadBytes caps the JSON payload size of a single synced entity.
	MaxRecordPayloadBytes = syncproto.MaxRecordPayloadBytes
	// DefaultPullLimit is the default page size for GET /api/v1/sync/pull.
	DefaultPullLimit = 500
)

var (
	// ErrResyncRequired signals that a client's cursor fell behind the server's tombstone retention floor.
	ErrResyncRequired = errors.New("client sync cursor expired; full resync required")
	// ErrInvalidInput indicates a client-supplied sync payload failed schema or limit validation.
	ErrInvalidInput = errors.New("invalid sync input")
)

// ApplyPush merges a batch of client changes for userID using deterministic total-order LWW.
func (s *Store) ApplyPush(ctx context.Context, userID string, changes []syncproto.ChangeRecord) (syncproto.PushResponse, error) {
	if len(changes) > MaxPushBatchSize {
		return syncproto.PushResponse{}, fmt.Errorf("%w: batch exceeds maximum size %d", ErrInvalidInput, MaxPushBatchSize)
	}
	resp := syncproto.PushResponse{
		AcceptedIDs:   make([]string, 0, len(changes)),
		RejectedStale: make([]string, 0),
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return syncproto.PushResponse{}, err
	}
	defer func() { _ = tx.Rollback() }()

	if err := ensureUserExistsTx(ctx, tx, userID); err != nil {
		return syncproto.PushResponse{}, err
	}

	for _, c := range changes {
		seq, accepted, err := applyChangeRecordTx(ctx, tx, userID, c)
		if err != nil {
			return syncproto.PushResponse{}, err
		}
		if !accepted {
			resp.RejectedStale = append(resp.RejectedStale, c.EntityID)
			continue
		}
		resp.AcceptedIDs = append(resp.AcceptedIDs, c.EntityID)
		resp.LatestServerSeq = seq
	}

	if resp.LatestServerSeq == 0 {
		_ = tx.QueryRowContext(
			ctx,
			`SELECT COALESCE(MAX(server_seq), 0) FROM sync_entities WHERE user_id = ?`,
			userID,
		).Scan(&resp.LatestServerSeq)
	}

	if err := tx.Commit(); err != nil {
		return syncproto.PushResponse{}, err
	}
	return resp, nil
}

func applyChangeRecordTx(ctx context.Context, tx *sql.Tx, userID string, c syncproto.ChangeRecord) (int64, bool, error) {
	if err := validateChangeRecord(c); err != nil {
		return 0, false, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}

	var existingUpdatedMs int64
	var existingDevice string
	err := tx.QueryRowContext(
		ctx,
		`SELECT updated_at_ms, updated_by_device
		FROM sync_entities
		WHERE user_id = ? AND entity_type = ? AND entity_id = ?`,
		userID, string(c.EntityType), c.EntityID,
	).Scan(&existingUpdatedMs, &existingDevice)

	exists := true
	if errors.Is(err, sql.ErrNoRows) {
		exists = false
	} else if err != nil {
		return 0, false, err
	}

	if exists && domain.CompareVersion(c.UpdatedAtMs, c.UpdatedByDevice, existingUpdatedMs, existingDevice) <= 0 {
		return 0, false, nil
	}

	seq, err := allocateServerSeqTx(ctx, tx)
	if err != nil {
		return 0, false, err
	}

	var delArg any
	if c.DeletedAtMs != nil {
		delArg = *c.DeletedAtMs
	}
	var payloadArg any
	if len(c.Payload) > 0 {
		payloadArg = string(c.Payload)
	}

	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO sync_entities (
			user_id, entity_type, entity_id,
			updated_at_ms, updated_by_device, deleted_at_ms, server_seq, payload_json
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(user_id, entity_type, entity_id) DO UPDATE SET
			updated_at_ms = excluded.updated_at_ms,
			updated_by_device = excluded.updated_by_device,
			deleted_at_ms = excluded.deleted_at_ms,
			server_seq = excluded.server_seq,
			payload_json = excluded.payload_json`,
		userID, string(c.EntityType), c.EntityID,
		c.UpdatedAtMs, c.UpdatedByDevice, delArg, seq, payloadArg,
	); err != nil {
		return 0, false, fmt.Errorf("upsert sync entity: %w", err)
	}
	return seq, true, nil
}

func allocateServerSeqTx(ctx context.Context, tx *sql.Tx) (int64, error) {
	seqRes, err := tx.ExecContext(ctx, `INSERT INTO seq_alloc DEFAULT VALUES`)
	if err != nil {
		return 0, fmt.Errorf("allocate server_seq: %w", err)
	}
	seq, err := seqRes.LastInsertId()
	if err != nil {
		return 0, err
	}
	// Keep seq_alloc bounded to 1 row; SQLite AUTOINCREMENT persists monotonicity in sqlite_sequence.
	if _, err := tx.ExecContext(ctx, `DELETE FROM seq_alloc WHERE seq < ?`, seq); err != nil {
		return 0, fmt.Errorf("prune seq_alloc: %w", err)
	}
	return seq, nil
}

// PullChanges returns ordered latest entity states for userID strictly after afterSeq.
// When fullSnapshot is true, pagination through sequences below min_available_seq is permitted so
// initial sync and full resyncs can complete across multiple pages; on the final page, NextSeq is
// clamped to at least min_available_seq to prevent subsequent incremental pulls from looping.
func (s *Store) PullChanges(ctx context.Context, userID string, afterSeq int64, limit int, fullSnapshot bool) (syncproto.PullResponse, error) {
	if limit <= 0 || limit > DefaultPullLimit {
		limit = DefaultPullLimit
	}
	if afterSeq < 0 {
		afterSeq = 0
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return syncproto.PullResponse{}, err
	}
	defer func() { _ = tx.Rollback() }()

	if err := ensureUserExistsTx(ctx, tx, userID); err != nil {
		return syncproto.PullResponse{}, err
	}

	minSeq, err := minAvailableSeqTx(ctx, tx)
	if err != nil {
		return syncproto.PullResponse{}, err
	}
	if !fullSnapshot && afterSeq > 0 && afterSeq < minSeq {
		return syncproto.PullResponse{}, ErrResyncRequired
	}

	rows, err := tx.QueryContext(
		ctx,
		`SELECT entity_type, entity_id, updated_at_ms, updated_by_device, deleted_at_ms, server_seq, payload_json
		FROM sync_entities
		WHERE user_id = ? AND server_seq > ?
		ORDER BY server_seq ASC
		LIMIT ?`,
		userID, afterSeq, limit+1,
	)
	if err != nil {
		return syncproto.PullResponse{}, fmt.Errorf("pull changes: %w", err)
	}
	defer rows.Close()

	changes := make([]syncproto.ChangeRecord, 0, min(limit, 64))
	for rows.Next() {
		rec, err := scanChangeRecord(rows)
		if err != nil {
			return syncproto.PullResponse{}, err
		}
		changes = append(changes, rec)
	}
	if err := rows.Err(); err != nil {
		return syncproto.PullResponse{}, err
	}

	return buildPullResponse(changes, afterSeq, minSeq, limit), nil
}

func scanChangeRecord(rows *sql.Rows) (syncproto.ChangeRecord, error) {
	var (
		et      string
		rec     syncproto.ChangeRecord
		del     sql.NullInt64
		payload sql.NullString
	)
	if err := rows.Scan(&et, &rec.EntityID, &rec.UpdatedAtMs, &rec.UpdatedByDevice, &del, &rec.ServerSeq, &payload); err != nil {
		return syncproto.ChangeRecord{}, err
	}
	rec.EntityType = syncproto.EntityType(et)
	if del.Valid {
		v := del.Int64
		rec.DeletedAtMs = &v
	}
	if payload.Valid && payload.String != "" {
		rec.Payload = json.RawMessage(payload.String)
	}
	return rec, nil
}

func buildPullResponse(changes []syncproto.ChangeRecord, afterSeq, minSeq int64, limit int) syncproto.PullResponse {
	hasMore := false
	if len(changes) > limit {
		hasMore = true
		changes = changes[:limit]
	}
	nextSeq := afterSeq
	if len(changes) > 0 {
		nextSeq = changes[len(changes)-1].ServerSeq
	}
	if !hasMore && nextSeq < minSeq {
		nextSeq = minSeq
	}
	return syncproto.PullResponse{
		Changes: changes,
		NextSeq: nextSeq,
		HasMore: hasMore,
	}
}

// SetMinAvailableSeq updates the tombstone retention cursor floor (used by GC and tests).
func (s *Store) SetMinAvailableSeq(ctx context.Context, seq int64) error {
	_, err := s.db.ExecContext(
		ctx,
		`INSERT INTO server_meta (key, value) VALUES ('min_available_seq', ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		strconv.FormatInt(seq, 10),
	)
	return err
}

func ensureUserExistsTx(ctx context.Context, tx *sql.Tx, userID string) error {
	var exists int
	err := tx.QueryRowContext(ctx, `SELECT 1 FROM users WHERE id = ?`, userID).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

func minAvailableSeqTx(ctx context.Context, tx *sql.Tx) (int64, error) {
	var raw string
	err := tx.QueryRowContext(ctx, `SELECT value FROM server_meta WHERE key = 'min_available_seq'`).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return strconv.ParseInt(raw, 10, 64)
}

func validateChangeRecord(c syncproto.ChangeRecord) error {
	if !syncproto.ValidEntityType(c.EntityType) {
		return fmt.Errorf("unsupported entity type %q", c.EntityType)
	}
	if c.EntityID == "" || len(c.EntityID) > syncproto.MaxEntityIDLen {
		return fmt.Errorf("entityId must be 1..%d characters", syncproto.MaxEntityIDLen)
	}
	if c.UpdatedAtMs <= 0 {
		return errors.New("updatedAtMs must be positive")
	}
	if c.UpdatedByDevice == "" || len(c.UpdatedByDevice) > 128 {
		return errors.New("updatedByDevice must be 1..128 characters")
	}
	if len(c.Payload) > MaxRecordPayloadBytes {
		return fmt.Errorf("payload exceeds maximum %d bytes", MaxRecordPayloadBytes)
	}
	if len(c.Payload) > 0 && !json.Valid(c.Payload) {
		return errors.New("payload must be valid JSON")
	}
	return nil
}
