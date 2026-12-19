package database

import (
	"database/sql"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"
)

var DB *sql.DB

func Init(dataDir string) error {
	if err := os.MkdirAll(dataDir, 0755); err != nil {
		return fmt.Errorf("create data dir: %w", err)
	}

	dbPath := filepath.Join(dataDir, "link-anime.db")
	var err error
	DB, err = sql.Open("sqlite", dbPath+"?_journal_mode=WAL&_busy_timeout=5000")
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}

	DB.SetMaxOpenConns(1)
	if _, err := DB.Exec("PRAGMA foreign_keys=ON"); err != nil {
		return err
	}

	if err := migrate(); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}

	log.Printf("Database initialized at %s", dbPath)
	return nil
}

func Close() {
	if DB != nil {
		DB.Close()
	}
}

func migrate() error {
	migrations := []string{
		`CREATE TABLE IF NOT EXISTS activity (
            id INTEGER PRIMARY KEY AUTOINCREMENT, created DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
            kind TEXT NOT NULL, ref TEXT NOT NULL, title TEXT NOT NULL, detail TEXT NOT NULL,
            attention BOOLEAN NOT NULL DEFAULT 0, target TEXT NOT NULL
        )`,
		`CREATE INDEX IF NOT EXISTS activity_ref ON activity(kind,ref,id)`,
		`CREATE INDEX IF NOT EXISTS activity_attention ON activity(attention,id)`,

		`CREATE TABLE IF NOT EXISTS link_directories (
			path TEXT PRIMARY KEY,
			identity TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS release_mappings (
			title TEXT NOT NULL,
			source_season INTEGER NOT NULL,
			source_kind TEXT NOT NULL,
			season_map TEXT NOT NULL,
			media_type TEXT NOT NULL,
			name TEXT NOT NULL,
			season INTEGER NOT NULL,
			PRIMARY KEY (title, source_season, source_kind)
		)`,
		`CREATE TABLE IF NOT EXISTS quality_profiles (
			server TEXT NOT NULL, series_id INTEGER NOT NULL, profile TEXT NOT NULL,
			PRIMARY KEY(server, series_id)
		)`,
		`CREATE TABLE IF NOT EXISTS release_choices (
			server TEXT NOT NULL, series_id INTEGER NOT NULL, episode_id INTEGER NOT NULL,
			files TEXT NOT NULL, keep_id INTEGER NOT NULL,
			PRIMARY KEY(server, series_id, episode_id)
		)`,
		`CREATE TABLE IF NOT EXISTS folder_matches (
			server    TEXT NOT NULL,
			path      TEXT NOT NULL,
			series_id INTEGER NOT NULL,
			PRIMARY KEY (server, path)
		)`,
		`CREATE TABLE IF NOT EXISTS settings (
			key   TEXT PRIMARY KEY,
			value TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS history (
			id         INTEGER PRIMARY KEY AUTOINCREMENT,
			timestamp  DATETIME DEFAULT CURRENT_TIMESTAMP,
			media_type TEXT NOT NULL,
			show_name  TEXT NOT NULL,
			season     INTEGER,
			file_count INTEGER NOT NULL,
			total_size INTEGER NOT NULL DEFAULT 0,
			dest_path  TEXT NOT NULL,
			source     TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE TABLE IF NOT EXISTS linked_files (
			id          INTEGER PRIMARY KEY AUTOINCREMENT,
			history_id  INTEGER REFERENCES history(id) ON DELETE CASCADE,
			file_path   TEXT NOT NULL,
			source_path TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE TABLE IF NOT EXISTS link_repairs (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			file_id INTEGER NOT NULL REFERENCES linked_files(id) ON DELETE CASCADE,
			action TEXT NOT NULL,
			old_path TEXT NOT NULL, old_source TEXT NOT NULL, old_identity TEXT NOT NULL,
			new_path TEXT NOT NULL, new_source TEXT NOT NULL, new_identity TEXT NOT NULL,
			created DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			undone INTEGER NOT NULL DEFAULT 0
		)`,
		`CREATE INDEX IF NOT EXISTS repair_file ON link_repairs(file_id, undone, id)`,
		`CREATE TABLE IF NOT EXISTS rss_rules (
			id           INTEGER PRIMARY KEY AUTOINCREMENT,
			name         TEXT NOT NULL,
			query        TEXT NOT NULL,
			show_name    TEXT NOT NULL,
			season       INTEGER DEFAULT 1,
			media_type   TEXT DEFAULT 'series',
			min_seeders  INTEGER DEFAULT 1,
			resolution   TEXT DEFAULT '',
			enabled      BOOLEAN DEFAULT 1,
			last_check   DATETIME,
			created_at   DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS rss_matches (
			id       INTEGER PRIMARY KEY AUTOINCREMENT,
			rule_id  INTEGER REFERENCES rss_rules(id) ON DELETE CASCADE,
			title    TEXT NOT NULL,
			hash     TEXT UNIQUE NOT NULL,
			matched  DATETIME DEFAULT CURRENT_TIMESTAMP,
			status   TEXT DEFAULT 'downloaded'
		)`,
	}

	for _, m := range migrations {
		if _, err := DB.Exec(m); err != nil {
			return fmt.Errorf("migration failed: %w\nSQL: %s", err, m)
		}
	}

	// Column additions (ALTER TABLE doesn't support IF NOT EXISTS in SQLite,
	// so we ignore "duplicate column" errors)
	alterMigrations := []string{
		`ALTER TABLE rss_rules ADD COLUMN approval BOOLEAN NOT NULL DEFAULT 0`,
		`ALTER TABLE rss_matches ADD COLUMN changed INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE rss_matches ADD COLUMN info_hash TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE rss_matches ADD COLUMN download_url TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE rss_matches ADD COLUMN episode_key TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE rss_matches ADD COLUMN reason TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE history ADD COLUMN batch_id TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE linked_files ADD COLUMN identity TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE linked_files ADD COLUMN undone INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE rss_rules ADD COLUMN filter TEXT DEFAULT 'noremakes'`,
		`ALTER TABLE rss_rules ADD COLUMN category TEXT DEFAULT '1_2'`,
		`ALTER TABLE rss_rules ADD COLUMN groups TEXT DEFAULT ''`,
		`ALTER TABLE rss_rules ADD COLUMN auto_link BOOLEAN DEFAULT 1`,
		`ALTER TABLE rss_matches ADD COLUMN torrent_name TEXT DEFAULT ''`,
	}

	for _, m := range alterMigrations {
		if _, err := DB.Exec(m); err != nil && !strings.Contains(err.Error(), "duplicate column name") {
			return err
		}
	}

	// Each pre-batch operation stands alone. Its original grouping is unknowable.
	_, err := DB.Exec(`CREATE INDEX IF NOT EXISTS rss_episode ON rss_matches(episode_key,status);
        CREATE INDEX IF NOT EXISTS rss_info_hash ON rss_matches(info_hash);
        UPDATE rss_matches SET status='legacy', reason='Earlier submission without a verified torrent ID. Check Downloads before linking.'
        WHERE status IN ('downloaded','pending','failed') AND download_url='' AND info_hash='';
        UPDATE history SET batch_id='legacy-' || id WHERE batch_id='';
		CREATE INDEX IF NOT EXISTS history_batch ON history(batch_id);
		CREATE INDEX IF NOT EXISTS linked_history ON linked_files(history_id);
		CREATE INDEX IF NOT EXISTS linked_path ON linked_files(file_path);
        CREATE VIEW IF NOT EXISTS current_links AS
        SELECT f.* FROM linked_files f WHERE f.undone=0 AND NOT EXISTS
        (SELECT 1 FROM linked_files newer WHERE newer.file_path=f.file_path AND newer.id>f.id);`)
	return err
}

// GetSetting retrieves a setting by key.
func GetSetting(key string) (string, error) {
	var value string
	err := DB.QueryRow("SELECT value FROM settings WHERE key = ?", key).Scan(&value)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return value, err
}

// SetSetting upserts a setting.
func SetSetting(key, value string) error {
	_, err := DB.Exec(
		"INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value",
		key, value,
	)
	return err
}

// A zero ID leaves a folder explicitly unmatched. A nil ID restores automatic matching.
func SaveFolderMatch(server, path string, id *int) error {
	if id == nil {
		_, err := DB.Exec("DELETE FROM folder_matches WHERE server=? AND path=?", server, path)
		return err
	}
	_, err := DB.Exec("INSERT OR REPLACE INTO folder_matches(server,path,series_id) VALUES(?,?,?)", server, path, *id)
	return err
}

func FolderMatches(server string) (map[string]int, error) {
	rows, err := DB.Query("SELECT path,series_id FROM folder_matches WHERE server=?", server)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[string]int{}
	for rows.Next() {
		var path string
		var id int
		if err := rows.Scan(&path, &id); err != nil {
			return nil, err
		}
		result[path] = id
	}
	return result, rows.Err()
}
