// Package recovery manages local SQLite snapshots and reviewed restores.
// Archives live outside the database, so rolling back cannot roll back the
// available safety copies or change which files the server manages.
package recovery

import (
	"archive/zip"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"link-anime/internal/database"
)

const (
	Format      = "link-anime-backup-v1"
	MaxDatabase = 512 << 20
	MaxArchive  = MaxDatabase + 2<<20
	maxManifest = 16 << 10
	prefix      = "link-anime-"
)

type Counts struct {
	History  int `json:"history"`
	Links    int `json:"links"`
	Rules    int `json:"rules"`
	Matches  int `json:"matches"`
	Folders  int `json:"folders"`
	Mappings int `json:"mappings"`
	Profiles int `json:"profiles"`
	Choices  int `json:"choices"`
}

type Manifest struct {
	Format  string    `json:"format"`
	ID      string    `json:"id"`
	Kind    string    `json:"kind"`
	Reason  string    `json:"reason"`
	Created time.Time `json:"created"`
	Version string    `json:"version"`
	Schema  int       `json:"schema"`
	Hash    string    `json:"sha256"`
	Counts  Counts    `json:"counts"`
}

type Backup struct {
	Manifest
	Bytes   int64  `json:"bytes"`
	Problem string `json:"problem,omitempty"`
}

func (m Manifest) valid() bool {
	return m.Format == Format && validID(m.ID) && !m.Created.IsZero() &&
		len(m.Hash) == 64 && m.Version != "" && len(m.Version) <= 96 && len(m.Reason) <= 150 &&
		slices.Contains([]string{"manual", "scheduled", "safety", "migration", "rollback"}, m.Kind)
}

func validID(s string) bool {
	id, err := uuid.Parse(s)
	return err == nil && id.String() == s
}

func (m *Manager) filename(id string) string {
	return filepath.Join(m.Dir, prefix+id+".zip")
}

func (m *Manager) open(id string) (*os.File, error) {
	if !validID(id) {
		return nil, os.ErrNotExist
	}
	path := m.filename(id)
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, os.ErrNotExist
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	actual, err := file.Stat()
	if err != nil || !os.SameFile(info, actual) {
		file.Close()
		return nil, os.ErrNotExist
	}
	return file, nil
}

// Reject unknown/duplicate members. Never use a path from the archive when
// creating a file. Limit both the supplied archive and decompressed data.
func readArchive(f *os.File, dest io.Writer) (Backup, error) {
	var b Backup
	st, err := f.Stat()
	if err != nil {
		return b, err
	}
	if st.Size() > MaxArchive {
		return b, errors.New("backup is too large")
	}
	z, err := zip.NewReader(f, st.Size())
	if err != nil || len(z.File) != 2 {
		return b, errors.New("choose an intact link-anime backup ZIP")
	}
	var db, meta *zip.File
	for _, entry := range z.File {
		if !entry.Mode().IsRegular() {
			return b, errors.New("unexpected archive entry")
		}
		switch entry.Name {
		case "manifest.json":
			meta = entry
		case "link-anime.db":
			db = entry
		}
	}
	if meta == nil || db == nil || meta.UncompressedSize64 > maxManifest || db.UncompressedSize64 > MaxDatabase || db.UncompressedSize64 == 0 {
		return b, errors.New("backup members are missing or exceed the size limit")
	}
	r, err := meta.Open()
	if err != nil {
		return b, err
	}
	data, err := io.ReadAll(io.LimitReader(r, maxManifest+1))
	r.Close()
	if err != nil || len(data) > maxManifest || json.Unmarshal(data, &b.Manifest) != nil || !b.Manifest.valid() {
		return b, errors.New("invalid or unsupported backup manifest")
	}
	b.Bytes = st.Size()
	if dest == nil {
		return b, nil
	}
	src, err := db.Open()
	if err != nil {
		return b, err
	}
	defer src.Close()
	h := sha256.New()
	size, err := io.Copy(io.MultiWriter(dest, h), io.LimitReader(src, MaxDatabase+1))
	if err != nil || size > MaxDatabase || hex.EncodeToString(h.Sum(nil)) != b.Hash {
		return b, errors.New("database checksum failed, choose another backup")
	}
	return b, nil
}

func writeArchive(file, snapshot *os.File, meta *Manifest) error {
	z := zip.NewWriter(file)
	out, err := z.Create("link-anime.db")
	if err != nil {
		return err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(out, h), io.LimitReader(snapshot, MaxDatabase+1))
	if err != nil {
		return err
	}
	if n > MaxDatabase {
		return errors.New("database exceeds the 512 MiB backup limit")
	}
	meta.Hash = hex.EncodeToString(h.Sum(nil))
	out, err = z.Create("manifest.json")
	if err != nil {
		return err
	}
	if err = json.NewEncoder(out).Encode(meta); err != nil {
		return err
	}
	if err = z.Close(); err != nil {
		return err
	}
	return file.Sync()
}

func openSnapshot(path string) (*sql.DB, error) {
	uri := url.URL{Scheme: "file", Path: path}
	db, err := sql.Open("sqlite", uri.String()+"?mode=ro&immutable=1&_pragma=trusted_schema(0)&_pragma=query_only(1)")
	if err == nil {
		db.SetMaxOpenConns(1)
	}
	return db, err
}

type querier interface {
	Query(string, ...any) (*sql.Rows, error)
	QueryRow(string, ...any) *sql.Row
}

func integrity(db querier) error {
	var result string
	if err := db.QueryRow("PRAGMA integrity_check(1)").Scan(&result); err != nil || result != "ok" {
		return errors.New("SQLite integrity check failed")
	}
	rows, err := db.Query("PRAGMA foreign_key_check")
	if err != nil {
		return errors.New("could not check database references")
	}
	defer rows.Close()
	if rows.Next() || rows.Err() != nil {
		return errors.New("database contains broken references")
	}
	return nil
}

// Insert parents first and delete in reverse order. Recovery history
// belongs to this installation and survives each restore.
var tables = []string{
	"settings", "history", "linked_files", "link_repairs", "link_directories",
	"rss_rules", "rss_matches", "release_mappings", "folder_matches",
	"quality_profiles", "release_choices", "activity",
}

func inspect(db *sql.DB, schema int) (Counts, error) {
	return inspectWithProgress(db, schema, nil)
}
func inspectWithProgress(db *sql.DB, schema int, publish Progress) (Counts, error) {
	var counts Counts
	var actual int
	if err := db.QueryRow("PRAGMA user_version").Scan(&actual); err != nil || actual != schema {
		return counts, errors.New("the database schema does not match the backup version")
	}
	var unexpected int
	if err := db.QueryRow(`SELECT count(*) FROM sqlite_schema WHERE type='trigger'
		OR (type='view' AND name<>'current_links')
		OR (type='table' AND upper(ltrim(sql)) NOT LIKE 'CREATE TABLE %')`).Scan(&unexpected); err != nil || unexpected != 0 {
		return counts, errors.New("unsupported database objects")
	}
	publish.report("Checking SQLite pages and references", 1, 2)
	if err := integrity(db); err != nil {
		return counts, err
	}
	return statistics(db, schema)
}

func statistics(db querier, schema int) (Counts, error) {
	var c Counts
	fields := map[string]*int{
		"history": &c.History, "linked_files": &c.Links, "rss_rules": &c.Rules,
		"rss_matches": &c.Matches, "folder_matches": &c.Folders, "release_mappings": &c.Mappings,
		"quality_profiles": &c.Profiles, "release_choices": &c.Choices,
	}
	for _, table := range tables {
		var exists int
		if err := db.QueryRow("SELECT count(*) FROM sqlite_schema WHERE type='table' AND name=?", table).Scan(&exists); err != nil {
			return c, err
		}
		if exists == 0 {
			if schema == 0 && table != "settings" && table != "history" && table != "linked_files" {
				continue
			}
			return c, fmt.Errorf("database is missing %s", table)
		}
		if ptr := fields[table]; ptr != nil {
			if err := db.QueryRow("SELECT count(*) FROM " + table).Scan(ptr); err != nil {
				return c, err
			}
		}
	}
	return c, nil
}

// Publish only after validating SQLite and reading the complete ZIP back.
// VACUUM INTO includes committed WAL data without copying live files.
func (m *Manager) snapshot(kind, reason, version string, schema int, publish Progress) (Backup, error) {
	publish.report("Snapshotting SQLite", 0, 5)
	var zero Backup
	if err := os.MkdirAll(m.Dir, 0700); err != nil {
		return zero, err
	}
	snap, err := os.CreateTemp(m.Dir, ".snapshot-*")
	if err != nil {
		return zero, err
	}
	defer os.Remove(snap.Name())
	defer snap.Close()
	if _, err = database.DB.Exec("VACUUM INTO ?", snap.Name()); err != nil {
		return zero, fmt.Errorf("could not snapshot SQLite: %w", err)
	}
	publish.report("Checking database integrity", 1, 5)
	src, err := openSnapshot(snap.Name())
	if err != nil {
		return zero, err
	}
	counts, err := inspect(src, schema)
	src.Close()
	if err != nil {
		return zero, err
	}
	publish.report("Writing backup archive", 2, 5)
	meta := Manifest{Format: Format, ID: uuid.NewString(), Kind: kind, Reason: reason, Created: m.now().UTC(), Version: version, Schema: schema, Counts: counts}
	tmp, err := os.CreateTemp(m.Dir, ".archive-*")
	if err != nil {
		return zero, err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	if err := writeArchive(tmp, snap, &meta); err != nil {
		return zero, err
	}
	publish.report("Verifying backup contents", 3, 5)
	b, err := readArchive(tmp, io.Discard)
	if err != nil {
		return zero, err
	}
	if err = tmp.Close(); err != nil {
		return zero, err
	}
	publish.report("Saving verified backup", 4, 5)
	if err = os.Rename(tmp.Name(), m.filename(meta.ID)); err != nil {
		return zero, err
	}
	dir, err := os.Open(m.Dir)
	if err != nil {
		return zero, err
	}
	defer dir.Close()
	if err = dir.Sync(); err != nil {
		return zero, err
	}
	publish.report("Backup verified", 5, 5)
	return b, nil
}

func (m *Manager) list() ([]Backup, error) {
	entries, err := os.ReadDir(m.Dir)
	result := []Backup{}
	if os.IsNotExist(err) {
		return result, nil
	}
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, prefix) || !strings.HasSuffix(name, ".zip") || !entry.Type().IsRegular() {
			continue
		}
		id := strings.TrimSuffix(strings.TrimPrefix(name, prefix), ".zip")
		if !validID(id) {
			continue
		}
		f, err := m.open(id)
		if err != nil {
			return nil, err
		}
		b, err := readArchive(f, nil)
		f.Close()
		if err != nil || b.ID != id {
			info, err := entry.Info()
			if err != nil {
				return nil, err
			}
			b = Backup{Manifest: Manifest{ID: id, Kind: "invalid", Created: info.ModTime().UTC()}, Bytes: info.Size(), Problem: "Unreadable backup manifest"}
		} else if b.Schema > database.SchemaVersion || b.Schema < 0 {
			b.Problem = "Requires a different app version"
		}
		result = append(result, b)
	}
	slices.SortFunc(result, func(a, b Backup) int { return b.Created.Compare(a.Created) })
	return result, nil
}
