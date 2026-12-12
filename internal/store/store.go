package store

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/abcdlsj/vane/internal/model"
	_ "modernc.org/sqlite"
)

// Store wraps an embedded pure-Go SQLite database for config revisions,
// structured operational events, and UI preferences.
type Store struct {
	db *sql.DB
}

func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("mkdir db dir: %w", err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`PRAGMA journal_mode=WAL; PRAGMA synchronous=NORMAL;`); err != nil {
		_ = db.Close()
		return nil, err
	}
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

func (s *Store) migrate() error {
	const ddl = `
CREATE TABLE IF NOT EXISTS revisions (
	revision   INTEGER PRIMARY KEY AUTOINCREMENT,
	timestamp  INTEGER NOT NULL,
	scene_id   TEXT    NOT NULL,
	comment    TEXT    NOT NULL,
	strategy   TEXT    NOT NULL,
	active     INTEGER NOT NULL DEFAULT 0,
	yaml_body  TEXT    NOT NULL,
	diff_text  TEXT    NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS events (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	timestamp  INTEGER NOT NULL,
	level      TEXT    NOT NULL,
	kind       TEXT    NOT NULL,
	message    TEXT    NOT NULL,
	meta       TEXT    NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS prefs (
	key        TEXT PRIMARY KEY,
	val        TEXT NOT NULL
);
`
	_, err := s.db.Exec(ddl)
	return err
}

func (s *Store) SaveRevision(sceneID, comment, strategy, yamlBody, diffText string) (int, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.Exec(`UPDATE revisions SET active = 0 WHERE active = 1`); err != nil {
		return 0, err
	}
	res, err := tx.Exec(
		`INSERT INTO revisions (timestamp, scene_id, comment, strategy, active, yaml_body, diff_text) VALUES (?, ?, ?, ?, 1, ?, ?)`,
		time.Now().Unix(), sceneID, comment, strategy, yamlBody, diffText,
	)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return int(id), nil
}

func (s *Store) SetActiveRevision(rev int) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.Exec(`UPDATE revisions SET active = 0`); err != nil {
		return err
	}
	res, err := tx.Exec(`UPDATE revisions SET active = 1 WHERE revision = ?`, rev)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("revision %d not found", rev)
	}
	return tx.Commit()
}

func (s *Store) GetRevision(rev int) (model.RevisionRecord, error) {
	var r model.RevisionRecord
	var ts int64
	var active int
	err := s.db.QueryRow(
		`SELECT revision, timestamp, scene_id, comment, strategy, active, yaml_body, diff_text FROM revisions WHERE revision = ?`,
		rev,
	).Scan(&r.Revision, &ts, &r.SceneID, &r.Comment, &r.Strategy, &active, &r.YAML, &r.Diff)
	if err != nil {
		return r, err
	}
	r.Timestamp = time.Unix(ts, 0)
	r.Active = active == 1
	return r, nil
}

func (s *Store) ListRevisions(limit int) ([]model.RevisionRecord, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := s.db.Query(
		`SELECT revision, timestamp, scene_id, comment, strategy, active, diff_text FROM revisions ORDER BY revision DESC LIMIT ?`,
		limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.RevisionRecord
	for rows.Next() {
		var r model.RevisionRecord
		var ts int64
		var active int
		if err := rows.Scan(&r.Revision, &ts, &r.SceneID, &r.Comment, &r.Strategy, &active, &r.Diff); err != nil {
			return nil, err
		}
		r.Timestamp = time.Unix(ts, 0)
		r.Active = active == 1
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) CurrentRevisionNumber() int {
	var rev int
	_ = s.db.QueryRow(`SELECT revision FROM revisions WHERE active = 1 ORDER BY revision DESC LIMIT 1`).Scan(&rev)
	return rev
}

func (s *Store) AddEvent(level, kind, message, meta string) error {
	_, err := s.db.Exec(
		`INSERT INTO events (timestamp, level, kind, message, meta) VALUES (?, ?, ?, ?, ?)`,
		time.Now().Unix(), level, kind, message, meta,
	)
	return err
}

func (s *Store) ListEvents(limit int, kind string) ([]model.EventRecord, error) {
	if limit <= 0 {
		limit = 50
	}
	var (
		rows *sql.Rows
		err  error
	)
	if kind != "" {
		rows, err = s.db.Query(
			`SELECT id, timestamp, level, kind, message, meta FROM events WHERE kind = ? ORDER BY id DESC LIMIT ?`,
			kind, limit,
		)
	} else {
		rows, err = s.db.Query(
			`SELECT id, timestamp, level, kind, message, meta FROM events ORDER BY id DESC LIMIT ?`,
			limit,
		)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.EventRecord
	for rows.Next() {
		var e model.EventRecord
		var ts int64
		if err := rows.Scan(&e.ID, &ts, &e.Level, &e.Kind, &e.Message, &e.Meta); err != nil {
			return nil, err
		}
		e.Timestamp = time.Unix(ts, 0)
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *Store) GetPreferences() model.UIPreferences {
	prefs := model.UIPreferences{
		Theme:    "system",
		Font:     "geist",
		Language: "en",
		MenuBar:  "icon",
	}
	rows, err := s.db.Query(`SELECT key, val FROM prefs`)
	if err != nil {
		return prefs
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if rows.Scan(&k, &v) == nil {
			switch k {
			case "theme":
				prefs.Theme = v
			case "font":
				prefs.Font = v
			case "language":
				prefs.Language = v
			case "menu_bar":
				prefs.MenuBar = v
			}
		}
	}
	return prefs
}

func (s *Store) SavePreferences(p model.UIPreferences) error {
	pairs := map[string]string{
		"theme":    p.Theme,
		"font":     p.Font,
		"language": p.Language,
		"menu_bar": p.MenuBar,
	}
	for k, v := range pairs {
		if v == "" {
			continue
		}
		if _, err := s.db.Exec(`INSERT INTO prefs(key, val) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET val=excluded.val`, k, v); err != nil {
			return err
		}
	}
	return nil
}
