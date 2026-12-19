package recovery

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"link-anime/internal/database"
)

var ErrRollbackBackup = errors.New("could not save the rollback backup")

type Preview struct {
	Token    string    `json:"token"`
	Expires  time.Time `json:"expires"`
	Kind     string    `json:"kind"` // local, upload, configuration
	Source   Manifest  `json:"source"`
	Current  Counts    `json:"current"`
	Settings Settings  `json:"settings"`
}

type prepared struct {
	Preview
	localID  string
	snapshot string
	config   *Configuration
	revision revision
	timer    *time.Timer
}

// total_changes covers the application's single writer. data_version
// also notices changes committed through a different SQLite connection.
type revision struct {
	local, external int64
}

func currentRevision(db querier) (revision, error) {
	var r revision
	err := db.QueryRow("SELECT total_changes(), data_version FROM pragma_data_version").Scan(&r.local, &r.external)
	return r, err
}

// Staged data is private to the server. Another preview supersedes the
// previous one. Tokens expire, are never placed in URLs and work once.
func (m *Manager) discard() {
	if m.pending == nil {
		return
	}
	if m.pending.timer != nil {
		m.pending.timer.Stop()
	}
	if m.pending.snapshot != "" {
		os.Remove(m.pending.snapshot)
	}
	m.pending = nil
}

func (m *Manager) Cancel(token string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.pending != nil && m.pending.Token == token {
		m.discard()
	}
}

func (m *Manager) Close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.discard()
}

func decoded(f *os.File, expected string) (Backup, string, error) {
	tmp, err := os.CreateTemp("", "link-anime-restore-*.db")
	if err != nil {
		return Backup{}, "", err
	}
	name := tmp.Name()
	b, err := readArchive(f, tmp)
	closeErr := tmp.Close()
	if err == nil {
		err = closeErr
	}
	if err == nil && expected != "" && b.ID != expected {
		err = errors.New("backup identity changed")
	}
	if err == nil && (b.Schema < 0 || b.Schema > database.SchemaVersion) {
		err = fmt.Errorf("schema %d needs a different version of link-anime", b.Schema)
	}
	if err != nil {
		os.Remove(name)
		return Backup{}, "", err
	}
	return b, name, nil
}

func validateBackup(name string, b Manifest) (Settings, error) {
	var s Settings
	src, err := openSnapshot(name)
	if err != nil {
		return s, err
	}
	defer src.Close()
	actual, err := inspect(src, b.Schema)
	if err != nil {
		return s, err
	}
	if actual != b.Counts {
		return s, errors.New("record counts do not match the manifest")
	}
	if _, err = copyLayout(src, b.Schema); err != nil {
		return s, err
	}
	for key, val := range s.fields() {
		if err := src.QueryRow("SELECT value FROM settings WHERE key=?", key).Scan(val); err != nil && err != sql.ErrNoRows {
			return s, err
		}
	}
	return s, nil
}

func (m *Manager) Verify(id string) error { return m.VerifyWithProgress(id, nil) }
func (m *Manager) VerifyWithProgress(id string, publish Progress) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if id == "" {
		publish.report("Checking tables and schema", 0, 2)
		_, err := inspectWithProgress(database.DB, database.SchemaVersion, publish)
		if err == nil {
			publish.report("Integrity check passed", 2, 2)
		}
		return err
	}
	publish.report("Reading backup archive", 0, 3)
	f, err := m.open(id)
	if err != nil {
		return err
	}
	defer f.Close()
	publish.report("Verifying archive checksum", 1, 3)
	b, name, err := decoded(f, id)
	if err != nil {
		return err
	}
	defer os.Remove(name)
	publish.report("Checking backup database", 2, 3)
	_, err = validateBackup(name, b.Manifest)
	if err == nil {
		publish.report("Backup verified", 3, 3)
	}
	return err
}

func (m *Manager) PreviewLocal(id string) (Preview, error) {
	f, err := m.open(id)
	if err != nil {
		return Preview{}, err
	}
	defer f.Close()
	return m.prepare(&prepared{localID: id, Preview: Preview{Kind: "local"}}, f)
}

func (m *Manager) PreviewUpload(r io.Reader, configuration bool) (Preview, error) {
	if configuration {
		data, err := io.ReadAll(io.LimitReader(r, MaxConfig+1))
		if err != nil {
			return Preview{}, err
		}
		c, err := parseConfig(data)
		if err != nil {
			return Preview{}, err
		}
		return m.prepare(&prepared{config: c, Preview: Preview{Kind: "configuration", Source: Manifest{
			Created: c.Created, Version: c.Version, Format: c.Format, Counts: c.counts(),
		}, Settings: c.Settings}}, nil)
	}
	file, err := os.CreateTemp("", "link-anime-upload-*.zip")
	if err != nil {
		return Preview{}, err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	size, err := io.Copy(file, io.LimitReader(r, MaxArchive+1))
	if err != nil || size > MaxArchive {
		return Preview{}, errors.New("incomplete or oversized archive")
	}
	return m.prepare(&prepared{Preview: Preview{Kind: "upload"}}, file)
}

func (m *Manager) prepare(p *prepared, file *os.File) (Preview, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if p.config == nil {
		b, name, err := decoded(file, p.localID)
		if err != nil {
			return Preview{}, err
		}
		defer func() {
			if m.pending != p {
				os.Remove(name)
			}
		}()
		p.snapshot = name
		p.Source = b.Manifest
		p.Settings, err = validateBackup(name, b.Manifest)
		if err != nil {
			return Preview{}, err
		}
	}
	var err error
	if p.revision, err = currentRevision(database.DB); err != nil {
		return Preview{}, err
	}
	counts, err := statistics(database.DB, database.SchemaVersion)
	if err != nil {
		return Preview{}, err
	}
	p.Current = counts
	p.Token = uuid.NewString()
	p.Expires = m.now().UTC().Add(10 * time.Minute)
	m.discard()
	m.pending = p
	p.timer = time.AfterFunc(10*time.Minute, func() { m.Cancel(p.Token) })
	return p.Preview, nil
}

func (m *Manager) checkPrepared(p *prepared) error {
	revision, err := currentRevision(database.DB)
	if err != nil {
		return err
	}
	if revision != p.revision {
		return errors.New("the running database changed, preview again")
	}
	if p.config != nil {
		return nil
	}
	if p.localID != "" {
		f, err := m.open(p.localID)
		if err != nil {
			return err
		}
		b, err := readArchive(f, io.Discard)
		f.Close()
		if err != nil || b.Manifest != p.Source {
			return errors.New("backup changed, preview again")
		}
	}
	file, err := os.Open(p.snapshot)
	if err != nil {
		return err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err = io.Copy(hash, file); err != nil || hex.EncodeToString(hash.Sum(nil)) != p.Source.Hash {
		return errors.New("staged database changed, preview again")
	}
	return nil
}

// Apply runs under the server's exclusive maintenance lock. All writes,
// including the RSS pause and recovery log, commit as a single transaction.
// The source archive and rollback copy are independent of this transaction.
func (m *Manager) Apply(token string) (Event, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var ev Event
	p := m.pending
	if p == nil || token == "" || p.Token != token {
		return ev, errors.New("preview this backup again before confirming")
	}
	defer m.discard()
	if !m.now().Before(p.Expires) {
		return ev, errors.New("preview expired, review again")
	}
	if err := m.checkPrepared(p); err != nil {
		return ev, err
	}
	reason := "Before database restore"
	if p.config != nil {
		reason = "Before configuration import"
	}
	safety, err := m.snapshot("rollback", reason, m.Version, database.SchemaVersion, nil)
	if err != nil {
		return ev, fmt.Errorf("%w: %w", ErrRollbackBackup, err)
	}
	ev = Event{
		Created: m.now().UTC().Format(time.RFC3339Nano), Kind: p.Kind, Source: p.Source.ID,
		SafetyID: safety.ID, Status: "checking", Detail: "Checking library links and Shoko matches",
	}
	var src *sql.DB
	var layout []tableCopy
	if p.config == nil {
		src, err = openSnapshot(p.snapshot)
		if err != nil {
			return ev, err
		}
		defer src.Close()
		if layout, err = copyLayout(src, p.Source.Schema); err != nil {
			return ev, err
		}
	}
	tx, err := database.DB.Begin()
	if err != nil {
		return ev, err
	}
	defer tx.Rollback()
	// Recheck after the potentially long snapshot, inside the transaction
	// that will replace rows. A concurrent external edit must survive.
	rev, err := currentRevision(tx)
	if err != nil {
		return ev, err
	}
	if rev != p.revision {
		return ev, errors.New("the running database changed, preview again")
	}
	if p.config != nil {
		err = p.config.merge(tx)
	} else {
		err = replaceRows(tx, src, layout, p.Kind == "upload", p.Source.Schema)
	}
	if err != nil {
		return ev, fmt.Errorf("database unchanged, restore failed: %w", err)
	}
	if _, err = tx.Exec("INSERT OR REPLACE INTO settings(key,value) VALUES ('recovery_hold','1')"); err != nil {
		return ev, err
	}
	res, err := tx.Exec("INSERT INTO recovery_events(created,kind,source,safety_id,status,detail) VALUES(?,?,?,?,?,?)",
		ev.Created, ev.Kind, ev.Source, ev.SafetyID, ev.Status, ev.Detail)
	if err != nil {
		return ev, err
	}
	if ev.ID, err = res.LastInsertId(); err != nil {
		return ev, err
	}
	if err = integrity(tx); err != nil {
		return ev, err
	}
	return ev, tx.Commit()
}

// Derive identifiers only from the installed app schema. Version zero
// predates schema numbering and may lack tables or newer optional columns.
type tableCopy struct {
	table, fields, selects string
	count                  int
}

func copyLayout(src *sql.DB, schema int) ([]tableCopy, error) {
	var layout []tableCopy
	for _, table := range tables {
		from, err := src.Query("SELECT name FROM pragma_table_info(?)", table)
		if err != nil {
			return nil, err
		}
		exists := map[string]bool{}
		for from.Next() {
			var name string
			if err = from.Scan(&name); err != nil {
				from.Close()
				return nil, err
			}
			exists[name] = true
		}
		from.Close()
		if err = from.Err(); err != nil {
			return nil, err
		}
		if schema == 0 && len(exists) == 0 {
			continue
		}
		rows, err := database.DB.Query(`SELECT name,type,pk OR ("notnull" AND dflt_value IS NULL) FROM pragma_table_info(?) ORDER BY cid`, table)
		if err != nil {
			return nil, err
		}
		var fields, reads []string
		for rows.Next() {
			var name, kind string
			var required bool
			if err = rows.Scan(&name, &kind, &required); err != nil {
				rows.Close()
				return nil, err
			}
			if !exists[name] {
				if schema == 0 && !required {
					continue
				}
				rows.Close()
				return nil, fmt.Errorf("incompatible columns in %s", table)
			}
			field := `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
			fields = append(fields, field)
			if kind == "DATETIME" {
				field = "CAST(" + field + " AS TEXT)"
			}
			reads = append(reads, field)
		}
		rows.Close()
		if err = rows.Err(); err != nil {
			return nil, err
		}
		if len(fields) == 0 || len(fields) != len(exists) {
			return nil, fmt.Errorf("unsupported %s layout", table)
		}
		layout = append(layout, tableCopy{table, strings.Join(fields, ","), strings.Join(reads, ","), len(fields)})
	}
	return layout, nil
}

func replaceRows(tx *sql.Tx, src *sql.DB, layout []tableCopy, uploaded bool, schema int) error {
	// Keep local auth and the schedule across rollbacks. Never let an upload
	// retarget the running server's integration credentials or webhooks.
	keep := "key IN ('password_hash','api_key','recovery_version','recovery_schedule','recovery_hold')"
	if uploaded {
		keep += " OR key IN ('qbit_url','qbit_user','qbit_pass','shoko_url','shoko_apikey','notify_url')"
	}
	filter := " WHERE NOT (" + keep + ")"
	for i := len(tables) - 1; i >= 0; i-- {
		query := "DELETE FROM " + tables[i]
		if tables[i] == "settings" {
			query += filter
		}
		if _, err := tx.Exec(query); err != nil {
			return err
		}
	}
	for _, part := range layout {
		query := "SELECT " + part.selects + " FROM " + part.table
		if part.table == "settings" {
			query += filter
		}
		if err := copyRows(tx, src, query, part); err != nil {
			return fmt.Errorf("copy %s: %w", part.table, err)
		}
	}
	if schema == 0 {
		return database.NormalizeLegacy(tx)
	}
	return nil
}

func copyRows(tx *sql.Tx, src *sql.DB, query string, part tableCopy) error {
	rows, err := src.Query(query)
	if err != nil {
		return err
	}
	defer rows.Close()
	stmt, err := tx.Prepare("INSERT INTO " + part.table + "(" + part.fields + ") VALUES (?" + strings.Repeat(",?", part.count-1) + ")")
	if err != nil {
		return err
	}
	defer stmt.Close()
	values := make([]any, part.count)
	args := make([]any, part.count)
	for i := range args {
		args[i] = &values[i]
	}
	for rows.Next() {
		if err := rows.Scan(args...); err != nil {
			return err
		}
		if _, err := stmt.Exec(values...); err != nil {
			return err
		}
	}
	return rows.Err()
}
