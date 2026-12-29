package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/futuretea/tickgo/internal/domain"
)

var (
	// ErrUserExists indicates an account with the normalized email already exists.
	ErrUserExists = errors.New("user already exists")
	// ErrNotFound indicates a requested record does not exist.
	ErrNotFound = errors.New("record not found")
	// ErrInvalidSession indicates an expired, missing, or revoked refresh session.
	ErrInvalidSession = errors.New("invalid or expired session")
	// ErrTokenReuse indicates a previously rotated refresh token was replayed.
	ErrTokenReuse = errors.New("refresh token reuse detected")
)

// User represents a persisted account on the sync server.
type User struct {
	ID           string
	Email        string
	PasswordHash string
	CreatedAtMs  int64
}

// UserSummary describes an account alongside operational session and sync counts.
type UserSummary struct {
	ID                 string
	Email              string
	CreatedAtMs        int64
	ActiveSessionCount int64
	EntityCount        int64
}

// Session represents a device refresh-token session row.
type Session struct {
	ID               string
	UserID           string
	DeviceID         string
	FamilyID         string
	RefreshTokenHash string
	ExpiresAtMs      int64
	RevokedAtMs      *int64
	CreatedAtMs      int64
}

// EnsureJWTSecret returns a persistent 32-byte signing key stored in server_meta,
// generating one cryptographically on first boot when no env secret is supplied.
func (s *Store) EnsureJWTSecret(ctx context.Context) ([]byte, error) {
	var rawHex string
	err := s.db.QueryRowContext(ctx, "SELECT value FROM server_meta WHERE key = 'jwt_secret'").Scan(&rawHex)
	if err == nil {
		b, decErr := hex.DecodeString(rawHex)
		if decErr == nil && len(b) >= 32 {
			return b, nil
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("read jwt_secret: %w", err)
	}

	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return nil, fmt.Errorf("generate jwt secret: %w", err)
	}
	encoded := hex.EncodeToString(secret)
	if _, err := s.db.ExecContext(
		ctx,
		`INSERT INTO server_meta (key, value) VALUES ('jwt_secret', ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		encoded,
	); err != nil {
		return nil, fmt.Errorf("persist jwt_secret: %w", err)
	}
	return secret, nil
}

// CreateUser registers a new account with a normalized email and Argon2id password hash.
func (s *Store) CreateUser(ctx context.Context, email, passwordHash string) (User, error) {
	now := time.Now().UnixMilli()
	u := User{
		ID:           domain.NewIDAt(time.UnixMilli(now)),
		Email:        email,
		PasswordHash: passwordHash,
		CreatedAtMs:  now,
	}
	_, err := s.db.ExecContext(
		ctx,
		`INSERT INTO users (id, email, password_hash, created_at_ms) VALUES (?, ?, ?, ?)`,
		u.ID, u.Email, u.PasswordHash, u.CreatedAtMs,
	)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return User{}, ErrUserExists
		}
		return User{}, fmt.Errorf("insert user: %w", err)
	}
	return u, nil
}

// GetUserByEmail fetches a user account by normalized email.
func (s *Store) GetUserByEmail(ctx context.Context, email string) (User, error) {
	var u User
	err := s.db.QueryRowContext(
		ctx,
		`SELECT id, email, password_hash, created_at_ms FROM users WHERE email = ?`,
		email,
	).Scan(&u.ID, &u.Email, &u.PasswordHash, &u.CreatedAtMs)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	return u, err
}

// GetUserByID fetches a user account by ID.
func (s *Store) GetUserByID(ctx context.Context, id string) (User, error) {
	var u User
	err := s.db.QueryRowContext(
		ctx,
		`SELECT id, email, password_hash, created_at_ms FROM users WHERE id = ?`,
		id,
	).Scan(&u.ID, &u.Email, &u.PasswordHash, &u.CreatedAtMs)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	return u, err
}

// ListUsers returns all accounts ordered by creation time with active session and live entity counts.
func (s *Store) ListUsers(ctx context.Context) ([]UserSummary, error) {
	nowMs := time.Now().UnixMilli()
	rows, err := s.db.QueryContext(
		ctx,
		`SELECT
			u.id,
			u.email,
			u.created_at_ms,
			(SELECT COUNT(*) FROM sessions s WHERE s.user_id = u.id AND s.revoked_at_ms IS NULL AND s.expires_at_ms > ?) AS active_sessions,
			(SELECT COUNT(*) FROM sync_entities e WHERE e.user_id = u.id AND e.deleted_at_ms IS NULL) AS entity_count
		FROM users u
		ORDER BY u.created_at_ms ASC, u.email ASC`,
		nowMs,
	)
	if err != nil {
		return nil, fmt.Errorf("list users: %w", err)
	}
	defer rows.Close()

	var out []UserSummary
	for rows.Next() {
		var item UserSummary
		if err := rows.Scan(&item.ID, &item.Email, &item.CreatedAtMs, &item.ActiveSessionCount, &item.EntityCount); err != nil {
			return nil, fmt.Errorf("scan user summary: %w", err)
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate user summaries: %w", err)
	}
	return out, nil
}

// ResetUserPassword atomically updates an account's password hash and revokes all of its active sessions.
func (s *Store) ResetUserPassword(ctx context.Context, email, newPasswordHash string) (User, int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return User{}, 0, err
	}
	defer func() { _ = tx.Rollback() }()

	var u User
	err = tx.QueryRowContext(
		ctx,
		`SELECT id, email, password_hash, created_at_ms FROM users WHERE email = ?`,
		email,
	).Scan(&u.ID, &u.Email, &u.PasswordHash, &u.CreatedAtMs)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, 0, ErrNotFound
	}
	if err != nil {
		return User{}, 0, fmt.Errorf("lookup user for password reset: %w", err)
	}

	if _, err := tx.ExecContext(ctx, `UPDATE users SET password_hash = ? WHERE id = ?`, newPasswordHash, u.ID); err != nil {
		return User{}, 0, fmt.Errorf("update user password: %w", err)
	}
	nowMs := time.Now().UnixMilli()
	res, err := tx.ExecContext(
		ctx,
		`UPDATE sessions SET revoked_at_ms = ? WHERE user_id = ? AND revoked_at_ms IS NULL`,
		nowMs, u.ID,
	)
	if err != nil {
		return User{}, 0, fmt.Errorf("revoke user sessions: %w", err)
	}
	revoked, _ := res.RowsAffected()

	if err := tx.Commit(); err != nil {
		return User{}, 0, fmt.Errorf("commit password reset: %w", err)
	}
	u.PasswordHash = newPasswordHash
	return u, revoked, nil
}

// DeleteUser removes a user account and cascades all of its sessions, sync entities, and change log rows.
func (s *Store) DeleteUser(ctx context.Context, email string) (User, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return User{}, err
	}
	defer func() { _ = tx.Rollback() }()

	var u User
	err = tx.QueryRowContext(
		ctx,
		`SELECT id, email, password_hash, created_at_ms FROM users WHERE email = ?`,
		email,
	).Scan(&u.ID, &u.Email, &u.PasswordHash, &u.CreatedAtMs)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, fmt.Errorf("lookup user for delete: %w", err)
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, u.ID); err != nil {
		return User{}, fmt.Errorf("delete user: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return User{}, fmt.Errorf("commit user delete: %w", err)
	}
	return u, nil
}

// CreateSession stores a newly issued hashed refresh token inside a fresh session family.
func (s *Store) CreateSession(ctx context.Context, userID, deviceID, refreshHash string, expiresAtMs int64) (Session, error) {
	now := time.Now().UnixMilli()
	sess := Session{
		ID:               domain.NewIDAt(time.UnixMilli(now)),
		UserID:           userID,
		DeviceID:         deviceID,
		FamilyID:         domain.NewIDAt(time.UnixMilli(now)),
		RefreshTokenHash: refreshHash,
		ExpiresAtMs:      expiresAtMs,
		CreatedAtMs:      now,
	}
	if _, err := s.db.ExecContext(
		ctx,
		`INSERT INTO sessions (id, user_id, device_id, family_id, refresh_token_hash, expires_at_ms, revoked_at_ms, created_at_ms)
		VALUES (?, ?, ?, ?, ?, ?, NULL, ?)`,
		sess.ID, sess.UserID, sess.DeviceID, sess.FamilyID, sess.RefreshTokenHash, sess.ExpiresAtMs, sess.CreatedAtMs,
	); err != nil {
		return Session{}, fmt.Errorf("create session: %w", err)
	}
	return sess, nil
}

// RotateSession validates oldHash, revokes it, and inserts newHash atomically.
// Presenting an already-revoked token revokes the entire session family and returns ErrTokenReuse.
func (s *Store) RotateSession(ctx context.Context, oldHash, newHash, deviceID string, nowMs, newExpiresAtMs int64) (Session, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Session{}, err
	}
	defer func() { _ = tx.Rollback() }()

	existing, revoked, err := lookupSessionByHashTx(ctx, tx, oldHash)
	if err != nil {
		return Session{}, err
	}
	if revoked {
		// Replay of a rotated refresh token: revoke the entire family immediately.
		if err := revokeSessionFamilyTx(ctx, tx, existing, nowMs); err != nil {
			return Session{}, err
		}
		if err := tx.Commit(); err != nil {
			return Session{}, err
		}
		return existing, ErrTokenReuse
	}
	if existing.ExpiresAtMs <= nowMs {
		if _, err := tx.ExecContext(ctx, `UPDATE sessions SET revoked_at_ms = ? WHERE id = ?`, nowMs, existing.ID); err != nil {
			return Session{}, err
		}
		if err := tx.Commit(); err != nil {
			return Session{}, err
		}
		return Session{}, ErrInvalidSession
	}
	if deviceID == "" || existing.DeviceID == "" || deviceID != existing.DeviceID {
		return Session{}, ErrInvalidSession
	}

	next, err := replaceSessionTx(ctx, tx, existing, newHash, nowMs, newExpiresAtMs)
	if err != nil {
		return Session{}, err
	}
	if err := tx.Commit(); err != nil {
		return Session{}, err
	}
	return next, nil
}

func lookupSessionByHashTx(ctx context.Context, tx *sql.Tx, hash string) (Session, bool, error) {
	var existing Session
	var revoked sql.NullInt64
	err := tx.QueryRowContext(
		ctx,
		`SELECT id, user_id, device_id, family_id, refresh_token_hash, expires_at_ms, revoked_at_ms, created_at_ms
		FROM sessions WHERE refresh_token_hash = ?`,
		hash,
	).Scan(
		&existing.ID, &existing.UserID, &existing.DeviceID, &existing.FamilyID,
		&existing.RefreshTokenHash, &existing.ExpiresAtMs, &revoked, &existing.CreatedAtMs,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Session{}, false, ErrInvalidSession
	}
	if err != nil {
		return Session{}, false, err
	}
	return existing, revoked.Valid, nil
}

func revokeSessionFamilyTx(ctx context.Context, tx *sql.Tx, existing Session, nowMs int64) error {
	if existing.FamilyID != "" {
		_, err := tx.ExecContext(ctx, `UPDATE sessions SET revoked_at_ms = ? WHERE family_id = ? AND revoked_at_ms IS NULL`, nowMs, existing.FamilyID)
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE sessions SET revoked_at_ms = ? WHERE user_id = ? AND device_id = ? AND revoked_at_ms IS NULL`, nowMs, existing.UserID, existing.DeviceID)
	return err
}

func replaceSessionTx(ctx context.Context, tx *sql.Tx, existing Session, newHash string, nowMs, newExpiresAtMs int64) (Session, error) {
	if _, err := tx.ExecContext(ctx, `UPDATE sessions SET revoked_at_ms = ? WHERE id = ?`, nowMs, existing.ID); err != nil {
		return Session{}, err
	}
	family := existing.FamilyID
	if family == "" {
		family = domain.NewIDAt(time.UnixMilli(nowMs))
	}
	next := Session{
		ID:               domain.NewIDAt(time.UnixMilli(nowMs)),
		UserID:           existing.UserID,
		DeviceID:         existing.DeviceID,
		FamilyID:         family,
		RefreshTokenHash: newHash,
		ExpiresAtMs:      newExpiresAtMs,
		CreatedAtMs:      nowMs,
	}
	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO sessions (id, user_id, device_id, family_id, refresh_token_hash, expires_at_ms, revoked_at_ms, created_at_ms)
		VALUES (?, ?, ?, ?, ?, ?, NULL, ?)`,
		next.ID, next.UserID, next.DeviceID, next.FamilyID, next.RefreshTokenHash, next.ExpiresAtMs, next.CreatedAtMs,
	); err != nil {
		return Session{}, err
	}
	return next, nil
}

// RevokeSessionByHash revokes the session family matching the presented refresh token hash
// and returns the associated (userID, deviceID) so live sockets can be evicted.
func (s *Store) RevokeSessionByHash(ctx context.Context, refreshHash string) (userID, deviceID string, err error) {
	now := time.Now().UnixMilli()
	var familyID string
	err = s.db.QueryRowContext(
		ctx,
		`SELECT user_id, device_id, family_id FROM sessions WHERE refresh_token_hash = ?`,
		refreshHash,
	).Scan(&userID, &deviceID, &familyID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", nil
	}
	if err != nil {
		return "", "", err
	}
	if familyID != "" {
		_, err = s.db.ExecContext(ctx, `UPDATE sessions SET revoked_at_ms = ? WHERE family_id = ? AND revoked_at_ms IS NULL`, now, familyID)
		return userID, deviceID, err
	}
	_, err = s.db.ExecContext(ctx, `UPDATE sessions SET revoked_at_ms = ? WHERE refresh_token_hash = ? AND revoked_at_ms IS NULL`, now, refreshHash)
	return userID, deviceID, err
}
