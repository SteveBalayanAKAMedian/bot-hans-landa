package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	_ "modernc.org/sqlite"
)

const schema = `
CREATE TABLE IF NOT EXISTS members (
    user_id        INTEGER PRIMARY KEY,
    username       TEXT,
    first_name     TEXT,
    last_seen_unix INTEGER NOT NULL,
    last_seen_kind TEXT    NOT NULL,
    in_chat        INTEGER NOT NULL DEFAULT 1,
    joined_unix    INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_members_last_seen ON members(last_seen_unix);

CREATE TABLE IF NOT EXISTS spared (
    user_id           INTEGER PRIMARY KEY,
    spared_at_unix    INTEGER NOT NULL,
    spared_by_user_id INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS meta (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);
`

type Store struct {
	db *sql.DB
}

func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", path+"?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	// SQLite handles one writer at a time; single open connection avoids "database is locked".
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("apply schema: %w", err)
	}
	return &Store{db: db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

type Member struct {
	UserID       int64
	Username     string
	FirstName    string
	LastSeenUnix int64
	LastSeenKind string
}

// Touch upserts a member row and refreshes last_seen.
func (s *Store) Touch(ctx context.Context, m Member, kind string, at time.Time) error {
	_, err := s.db.ExecContext(ctx, `
        INSERT INTO members (user_id, username, first_name, last_seen_unix, last_seen_kind, in_chat, joined_unix)
        VALUES (?, ?, ?, ?, ?, 1, ?)
        ON CONFLICT(user_id) DO UPDATE SET
            username       = excluded.username,
            first_name     = excluded.first_name,
            last_seen_unix = excluded.last_seen_unix,
            last_seen_kind = excluded.last_seen_kind,
            in_chat        = 1
    `, m.UserID, m.Username, m.FirstName, at.Unix(), kind, at.Unix())
	return err
}

// Seed inserts a member only if not already present. Used when we first observe a user via a chat_member join event.
func (s *Store) Seed(ctx context.Context, m Member, at time.Time) error {
	_, err := s.db.ExecContext(ctx, `
        INSERT INTO members (user_id, username, first_name, last_seen_unix, last_seen_kind, in_chat, joined_unix)
        VALUES (?, ?, ?, ?, 'join', 1, ?)
        ON CONFLICT(user_id) DO UPDATE SET in_chat = 1
    `, m.UserID, m.Username, m.FirstName, at.Unix(), at.Unix())
	return err
}

func (s *Store) MarkLeft(ctx context.Context, userID int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE members SET in_chat = 0 WHERE user_id = ?`, userID)
	return err
}

func (s *Store) Candidates(ctx context.Context, before time.Time, excludeUserIDs []int64) ([]Member, error) {
	rows, err := s.db.QueryContext(ctx, `
        SELECT m.user_id, COALESCE(m.username, ''), COALESCE(m.first_name, ''), m.last_seen_unix, m.last_seen_kind
        FROM members m
        LEFT JOIN spared s ON s.user_id = m.user_id
        WHERE m.in_chat = 1
          AND s.user_id IS NULL
          AND m.last_seen_unix < ?
        ORDER BY m.last_seen_unix ASC
    `, before.Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	exclude := make(map[int64]struct{}, len(excludeUserIDs))
	for _, id := range excludeUserIDs {
		exclude[id] = struct{}{}
	}

	var out []Member
	for rows.Next() {
		var m Member
		if err := rows.Scan(&m.UserID, &m.Username, &m.FirstName, &m.LastSeenUnix, &m.LastSeenKind); err != nil {
			return nil, err
		}
		if _, skip := exclude[m.UserID]; skip {
			continue
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) Spare(ctx context.Context, userID, byUserID int64, at time.Time) error {
	_, err := s.db.ExecContext(ctx, `
        INSERT INTO spared (user_id, spared_at_unix, spared_by_user_id) VALUES (?, ?, ?)
        ON CONFLICT(user_id) DO NOTHING
    `, userID, at.Unix(), byUserID)
	return err
}

func (s *Store) Unspare(ctx context.Context, userID int64) (bool, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM spared WHERE user_id = ?`, userID)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func (s *Store) Spared(ctx context.Context) ([]Member, error) {
	rows, err := s.db.QueryContext(ctx, `
        SELECT s.user_id, COALESCE(m.username, ''), COALESCE(m.first_name, '')
        FROM spared s
        LEFT JOIN members m ON m.user_id = s.user_id
        ORDER BY s.spared_at_unix DESC
    `)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Member
	for rows.Next() {
		var m Member
		if err := rows.Scan(&m.UserID, &m.Username, &m.FirstName); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// FindByUsername resolves @handle → user_id from members we've observed. Returns ErrNotFound if unknown.
func (s *Store) FindByUsername(ctx context.Context, username string) (int64, error) {
	var id int64
	err := s.db.QueryRowContext(ctx, `SELECT user_id FROM members WHERE username = ? COLLATE NOCASE`, username).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	return id, err
}

var ErrNotFound = errors.New("not found")

type Stats struct {
	Tracked    int
	InChat     int
	Spared     int
	Candidates int
}

func (s *Store) Stats(ctx context.Context, before time.Time, excludeIDs []int64) (Stats, error) {
	var st Stats
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM members`).Scan(&st.Tracked); err != nil {
		return st, err
	}
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM members WHERE in_chat = 1`).Scan(&st.InChat); err != nil {
		return st, err
	}
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM spared`).Scan(&st.Spared); err != nil {
		return st, err
	}
	cands, err := s.Candidates(ctx, before, excludeIDs)
	if err != nil {
		return st, err
	}
	st.Candidates = len(cands)
	return st, nil
}

func (s *Store) SetMeta(ctx context.Context, key, value string) error {
	_, err := s.db.ExecContext(ctx, `
        INSERT INTO meta (key, value) VALUES (?, ?)
        ON CONFLICT(key) DO UPDATE SET value = excluded.value
    `, key, value)
	return err
}

func (s *Store) GetMeta(ctx context.Context, key string) (string, error) {
	var v string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}
