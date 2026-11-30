package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"
)

// Keys of the state table. Callers use the named accessors below, never raw keys.
const (
	keyTZ               = "tz"
	keyLang             = "lang"
	keySyncToken        = "sync_token"
	keyCalendarTZ       = "calendar_tz"
	keyEveningMessageID = "evening_message_id"
	keyPausedUntil      = "paused_until"
	keyLastBuild        = "last_build"
)

// LastBuild returns the build time the bot last started with, or "" before the first start.
func (s *Store) LastBuild(ctx context.Context) (string, error) {
	return s.get(ctx, keyLastBuild)
}

func (s *Store) SetLastBuild(ctx context.Context, built string) error {
	return s.set(ctx, keyLastBuild, built)
}

// PausedUntil returns the end of the pause, or the zero time if none was set.
// A past time means the pause is over.
func (s *Store) PausedUntil(ctx context.Context) (time.Time, error) {
	value, err := s.get(ctx, keyPausedUntil)
	if err != nil || value == "" {
		return time.Time{}, err
	}
	unix, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return time.Time{}, fmt.Errorf("state %s: %w", keyPausedUntil, err)
	}
	return time.Unix(unix, 0).UTC(), nil
}

// SetPausedUntil stores the end of the pause; the zero time lifts it.
func (s *Store) SetPausedUntil(ctx context.Context, until time.Time) error {
	if until.IsZero() {
		return s.del(ctx, keyPausedUntil)
	}
	return s.set(ctx, keyPausedUntil, strconv.FormatInt(until.Unix(), 10))
}

// TZ returns the stored IANA zone name, or "" if it was never set.
func (s *Store) TZ(ctx context.Context) (string, error) {
	return s.get(ctx, keyTZ)
}

func (s *Store) SetTZ(ctx context.Context, name string) error {
	return s.set(ctx, keyTZ, name)
}

// Lang returns the stored interface language, or "" if it was never set.
func (s *Store) Lang(ctx context.Context) (string, error) {
	return s.get(ctx, keyLang)
}

func (s *Store) SetLang(ctx context.Context, lang string) error {
	return s.set(ctx, keyLang, lang)
}

// SyncToken returns the Google Calendar sync token, or "" before the first full sync.
func (s *Store) SyncToken(ctx context.Context) (string, error) {
	return s.get(ctx, keySyncToken)
}

// SetSyncToken stores the token; "" forces a full sync next time.
func (s *Store) SetSyncToken(ctx context.Context, token string) error {
	if token == "" {
		return s.del(ctx, keySyncToken)
	}
	return s.set(ctx, keySyncToken, token)
}

// CalendarTZ returns the calendar's zone as of the last sync, or "" before the first one.
// It is kept apart from TZ: comparing with it tells whether the calendar changed its zone.
func (s *Store) CalendarTZ(ctx context.Context) (string, error) {
	return s.get(ctx, keyCalendarTZ)
}

func (s *Store) SetCalendarTZ(ctx context.Context, name string) error {
	return s.set(ctx, keyCalendarTZ, name)
}

// EveningMessageID returns the first page of the last evening summary, or 0.
// Use EveningMessageIDs when cleaning up the whole summary.
func (s *Store) EveningMessageID(ctx context.Context) (int64, error) {
	ids, err := s.EveningMessageIDs(ctx)
	if err != nil || len(ids) == 0 {
		return 0, err
	}
	return ids[0], nil
}

// SetEveningMessageID stores the id; 0 clears it.
func (s *Store) SetEveningMessageID(ctx context.Context, id int64) error {
	if id == 0 {
		return s.SetEveningMessageIDs(ctx, nil)
	}
	return s.SetEveningMessageIDs(ctx, []int64{id})
}

// EveningMessageIDs returns all pages of the last evening summary. The existing
// scalar value is still accepted, so upgrades preserve pending morning cleanup.
func (s *Store) EveningMessageIDs(ctx context.Context) ([]int64, error) {
	value, err := s.get(ctx, keyEveningMessageID)
	if err != nil || value == "" {
		return nil, err
	}
	if value[0] == '[' {
		var ids []int64
		if err := json.Unmarshal([]byte(value), &ids); err != nil {
			return nil, fmt.Errorf("state %s: %w", keyEveningMessageID, err)
		}
		return ids, nil
	}
	id, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("state %s: %w", keyEveningMessageID, err)
	}
	if id == 0 {
		return nil, nil
	}
	return []int64{id}, nil
}

// SetEveningMessageIDs stores all pages; an empty slice clears them.
func (s *Store) SetEveningMessageIDs(ctx context.Context, ids []int64) error {
	if len(ids) == 0 {
		return s.del(ctx, keyEveningMessageID)
	}
	if len(ids) == 1 {
		return s.set(ctx, keyEveningMessageID, strconv.FormatInt(ids[0], 10))
	}
	value, err := json.Marshal(ids)
	if err != nil {
		return fmt.Errorf("state %s: %w", keyEveningMessageID, err)
	}
	return s.set(ctx, keyEveningMessageID, string(value))
}

func (s *Store) get(ctx context.Context, key string) (string, error) {
	var value string
	err := s.db.QueryRowContext(ctx, "SELECT value FROM state WHERE key = ?", key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("get state %s: %w", key, err)
	}
	return value, nil
}

func (s *Store) set(ctx context.Context, key, value string) error {
	_, err := s.db.ExecContext(ctx,
		"INSERT INTO state (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value",
		key, value)
	if err != nil {
		return fmt.Errorf("set state %s: %w", key, err)
	}
	return nil
}

func (s *Store) del(ctx context.Context, key string) error {
	if _, err := s.db.ExecContext(ctx, "DELETE FROM state WHERE key = ?", key); err != nil {
		return fmt.Errorf("delete state %s: %w", key, err)
	}
	return nil
}
