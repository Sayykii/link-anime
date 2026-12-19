package recovery

import (
	"archive/zip"
	"bytes"
	"database/sql"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"link-anime/internal/database"
	"link-anime/internal/rss"
)

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func setup(t *testing.T) *Manager {
	t.Helper()
	dir := t.TempDir()
	m := New(filepath.Join(dir, "backups"), "abc123")
	check(t, database.InitWithBackup(dir, m.BeforeMigration))
	t.Cleanup(func() { m.Close(); database.Close() })
	check(t, m.Init())
	return m
}

func seed(t *testing.T) {
	t.Helper()
	_, err := database.DB.Exec(`
 INSERT INTO settings(key,value) VALUES ('password_hash','login-private'),('api_key','access-private'),('qbit_pass','client-private'),('qbit_url','http://client.local'),('qbit_user','username-private'),('shoko_url','http://shoko.local'),('shoko_apikey','shoko-private'),('notify_url','https://notify.invalid/private'),('media_dir','/media');
 INSERT INTO history(id,media_type,show_name,file_count,dest_path,batch_id) VALUES(1,'series','Rain',2,'/media/Rain','one');
 INSERT INTO linked_files(id,history_id,file_path,source_path,identity) VALUES(3,1,'/media/Rain/1.mkv','/download/1.mkv','f');
 INSERT INTO link_repairs(file_id,action,old_path,old_source,old_identity,new_path,new_source,new_identity) VALUES(3,'move','a','b','c','d','e','f');
 INSERT INTO link_directories(path,identity) VALUES('/media/Rain','x');
 INSERT INTO rss_rules(id,name,query,show_name,approval,auto_link) VALUES(7,'Rain','Rain 01','Rain',1,1);
 INSERT INTO rss_matches(rule_id,title,hash,download_url,status) VALUES(7,'Rain 01','example','magnet:private','pending');
 INSERT INTO release_mappings VALUES('rain',1,'series','{}','series','Rain',1);
 INSERT INTO folder_matches VALUES('http://shoko.local','/media/Rain',2);
 INSERT INTO quality_profiles VALUES('',0,'{"minimum":1080}'),('http://shoko.local',2,'{"minimum":720}');
 INSERT INTO release_choices VALUES('http://shoko.local',2,45,'[21,22]',0);
 INSERT INTO activity(kind,ref,title,detail,target) VALUES('link','1','test','hello','/history');`)
	check(t, err)
}

func count(t *testing.T, query string) int {
	t.Helper()
	var n int
	check(t, database.DB.QueryRow(query).Scan(&n))
	return n
}

func setting(t *testing.T, key string) string {
	t.Helper()
	s, err := database.GetSetting(key)
	check(t, err)
	return s
}

func TestFullBackupRestoreAndRollback(t *testing.T) {
	m := setup(t)
	_, err := database.DB.Exec("PRAGMA journal_mode=WAL")
	check(t, err)
	seed(t)
	b, err := m.Create("manual", "Manual backup")
	check(t, err)
	if b.Version != "abc123" || b.Kind != "manual" || b.Hash == "" || b.Bytes == 0 || b.Counts != (Counts{1, 1, 1, 1, 1, 1, 2, 1}) {
		t.Fatal(b)
	}
	file, err := m.Download(b.ID)
	check(t, err)
	st, err := file.Stat()
	check(t, err)
	if st.Mode().Perm()&0077 != 0 {
		t.Fatal("readable by other users", st.Mode())
	}
	data, err := io.ReadAll(file)
	check(t, err)
	file.Close()
	check(t, m.Verify(b.ID))
	check(t, m.Verify(""))
	_, err = database.DB.Exec("DELETE FROM history; DELETE FROM rss_rules; UPDATE settings SET value='current' WHERE key IN ('password_hash','qbit_pass','api_key'); DELETE FROM quality_profiles")
	check(t, err)
	preview, err := m.PreviewLocal(b.ID)
	check(t, err)
	if preview.Current.Links != 0 || preview.Source.Counts != b.Counts || preview.Settings.Shows != "/media" {
		t.Fatal(preview)
	}
	ev, err := m.Apply(preview.Token)
	check(t, err)
	if ev.ID == 0 || ev.SafetyID == "" || ev.SafetyID == b.ID || ev.Source != b.ID {
		t.Fatal(ev)
	}
	if _, err := m.Apply(preview.Token); err == nil {
		t.Fatal("reused token")
	}
	for _, key := range []string{"password_hash", "api_key"} {
		if setting(t, key) != "current" {
			t.Fatal("reverted local auth", key)
		}
	}
	if setting(t, "qbit_pass") != "client-private" || setting(t, "recovery_hold") != "1" {
		t.Fatal("missing integration settings or active automation")
	}
	for _, table := range tables {
		if count(t, "SELECT count(*) FROM "+table) == 0 {
			t.Fatal("lost table", table)
		}
	}
	rules, err := rss.ListRules()
	check(t, err)
	if len(rules) != 1 || !rules[0].Approval || rules[0].MatchCount != 1 || rules[0].CreatedAt.IsZero() {
		t.Fatal(rules)
	}
	check(t, m.Verify(""))
	undo, err := m.PreviewLocal(ev.SafetyID)
	check(t, err)
	_, err = m.Apply(undo.Token)
	check(t, err)
	if count(t, "SELECT count(*) FROM history") != 0 || setting(t, "qbit_pass") != "current" {
		t.Fatal("rollback incomplete")
	}
	// Re-uploading an archive restores app data but retains this host's credentials.
	upload, err := m.PreviewUpload(bytes.NewReader(data), false)
	check(t, err)
	_, err = m.Apply(upload.Token)
	check(t, err)
	if count(t, "SELECT count(*) FROM history") != 1 || setting(t, "qbit_pass") != "current" {
		t.Fatal("upload did not preserve local connections")
	}
	o, err := m.Overview()
	check(t, err)
	if !o.Paused || len(o.Events) != 3 || len(o.Backups) != 4 {
		t.Fatal(o)
	}
}

func TestRejectStaleExpiredAndMissingBackups(t *testing.T) {
	m := setup(t)
	seed(t)
	b, err := m.Create("manual", "manual")
	check(t, err)
	p, err := m.PreviewLocal(b.ID)
	check(t, err)
	check(t, database.SetSetting("media_dir", "/changed"))
	if _, err = m.Apply(p.Token); err == nil {
		t.Fatal("stale confirmation accepted")
	}
	p, err = m.PreviewLocal(b.ID)
	check(t, err)
	second, err := sql.Open("sqlite", filepath.Join(filepath.Dir(m.Dir), "link-anime.db"))
	check(t, err)
	_, err = second.Exec("UPDATE settings SET value='/external' WHERE key='media_dir'")
	check(t, err)
	check(t, second.Close())
	if _, err = m.Apply(p.Token); err == nil || setting(t, "media_dir") != "/external" {
		t.Fatal("external edit overwritten during confirmation")
	}
	p, err = m.PreviewLocal(b.ID)
	check(t, err)
	m.now = func() time.Time { return p.Expires }
	if _, err = m.Apply(p.Token); err == nil {
		t.Fatal("expired confirmation accepted")
	}
	p, err = m.PreviewLocal(b.ID)
	check(t, err)
	m.Cancel(p.Token)
	if _, err = m.Apply(p.Token); err == nil {
		t.Fatal("canceled confirmation accepted")
	}
	p, err = m.PreviewLocal(b.ID)
	check(t, err)
	check(t, os.WriteFile(m.filename(b.ID), []byte("corrupt"), 0600))
	if _, err = m.Apply(p.Token); err == nil {
		t.Fatal("changed backup accepted")
	}
	if _, err = m.PreviewLocal(b.ID); err == nil || m.Verify(b.ID) == nil {
		t.Fatal("corrupt archive accepted")
	}
	if _, err = m.PreviewLocal("../../link-anime.db"); err == nil {
		t.Fatal("arbitrary path accepted")
	}
	if m.Delete("../link-anime.db") == nil {
		t.Fatal("allowed arbitrary removal")
	}
	o, err := m.Overview()
	check(t, err)
	if len(o.Backups) != 1 || o.Backups[0].Problem == "" || len(o.Events) > 0 || setting(t, "media_dir") != "/external" {
		t.Fatal(o)
	}
}

func TestConfigurationKeepsDuplicateRulesAndLocalMatches(t *testing.T) {
	m := setup(t)
	seed(t)
	_, err := database.DB.Exec(`UPDATE rss_rules SET groups='Blue' WHERE id=7;
		INSERT INTO rss_rules(id,name,query,show_name,groups) VALUES (9,'Rain','Rain 01','Rain','Red')`)
	check(t, err)
	s := Settings{Downloads: "/downloads", Shows: "/media", Movies: "/movies"}
	data, err := m.Export(s)
	check(t, err)
	if bytes.Contains(data, []byte(`"matchCount"`)) || bytes.Contains(data, []byte(`"lastCheck"`)) {
		t.Fatal("unexpected local rule data in export")
	}
	_, err = database.DB.Exec("DELETE FROM rss_rules WHERE id=9; UPDATE rss_rules SET groups='' WHERE id=7")
	check(t, err)
	for range 2 {
		p, err := m.PreviewUpload(bytes.NewReader(data), true)
		check(t, err)
		_, err = m.Apply(p.Token)
		check(t, err)
	}
	if count(t, "SELECT COUNT(*) FROM rss_rules") != 2 || count(t, "SELECT COUNT(*) FROM rss_rules JOIN rss_matches ON rss_rules.id=rule_id WHERE groups='Blue' AND rule_id=7") != 1 || count(t, "SELECT COUNT(*) FROM rss_rules WHERE groups='Red'") != 1 {
		t.Fatal("duplicate rules or original matches lost after merge")
	}
	for _, address := range []string{"https://user:pass@shoko.local", "https://shoko.local/web?apiKey=hidden", "https://shoko.local/web#secret"} {
		s.WebUI = address
		if _, err := m.Export(s); err == nil {
			t.Fatal("private web address should not be exported")
		}
	}
}

func TestConfigurationPortability(t *testing.T) {
	m := setup(t)
	seed(t)
	settings := Settings{Downloads: "/downloads", Shows: "/media", Movies: "/movies", Category: "anime", WebUI: "http://shoko.local/webui"}
	data, err := m.Export(settings)
	check(t, err)
	if bytes.Contains(data, []byte("private")) || bytes.Contains(data, []byte("password_hash")) || bytes.Contains(data, []byte("shoko_apikey")) {
		t.Fatal("credential exported")
	}
	c, err := parseConfig(data)
	check(t, err)
	if c.counts() != (Counts{Rules: 1, Mappings: 1, Folders: 1, Profiles: 2, Choices: 1}) {
		t.Fatal("missing exported records")
	}
	_, err = database.DB.Exec("DELETE FROM quality_profiles;DELETE FROM folder_matches;DELETE FROM release_choices;DELETE FROM release_mappings;UPDATE rss_rules SET approval=0;UPDATE settings SET value='keep' WHERE key='shoko_apikey'")
	check(t, err)
	for i := 0; i < 2; i++ {
		p, err := m.PreviewUpload(bytes.NewReader(data), true)
		check(t, err)
		if p.Kind != "configuration" || p.Source.Counts != c.counts() {
			t.Fatal(p)
		}
		_, err = m.Apply(p.Token)
		check(t, err)
	}
	if setting(t, "shoko_apikey") != "keep" || setting(t, "movies_dir") != "/movies" {
		t.Fatal("settings not preserved")
	}
	if count(t, "SELECT count(*) FROM rss_rules") != 1 || count(t, "SELECT count(*) FROM rss_matches WHERE rule_id=7") != 1 || count(t, "SELECT approval FROM rss_rules WHERE id=7") != 1 {
		t.Fatal("RSS identity lost")
	}
	for _, table := range []string{"release_mappings", "folder_matches", "quality_profiles", "release_choices", "history"} {
		if count(t, "SELECT count(*) FROM "+table) == 0 {
			t.Fatal("lost", table)
		}
	}
	for _, bad := range []string{string(data) + "{}", strings.Replace(string(data), `"settings": {`, `"settings":{"password":"x",`, 1), strings.Replace(string(data), "http://shoko.local", "https://user:pass@example.com", 1), strings.Replace(string(data), "/downloads", "../bad", 1)} {
		if _, err := m.PreviewUpload(strings.NewReader(bad), true); err == nil {
			t.Fatal("accepted invalid import")
		}
	}
}

func TestArchiveValidationAndAtomicFailure(t *testing.T) {
	m := setup(t)
	seed(t)
	b, err := m.Create("manual", "manual")
	check(t, err)
	archive, err := zip.OpenReader(m.filename(b.ID))
	check(t, err)
	defer archive.Close()
	for _, change := range []string{"version", "checksum", "extra", "count"} {
		mfest := b.Manifest
		switch change {
		case "version":
			mfest.Schema++
		case "checksum":
			mfest.Hash = strings.Repeat("0", 64)
		case "count":
			mfest.Counts.History++
		}
		var buf bytes.Buffer
		z := zip.NewWriter(&buf)
		for _, f := range archive.File {
			if f.Name == "link-anime.db" {
				check(t, z.Copy(f))
			}
		}
		meta, err := z.Create("manifest.json")
		check(t, err)
		check(t, json.NewEncoder(meta).Encode(mfest))
		if change == "extra" {
			_, err = z.Create("../extra")
			check(t, err)
		}
		check(t, z.Close())
		if _, err := m.PreviewUpload(&buf, false); err == nil {
			t.Fatalf("accepted %s", change)
		}
	}
	_, err = database.DB.Exec("DELETE FROM history; UPDATE settings SET value='/changed' WHERE key='media_dir'")
	check(t, err)
	// A failed destination write must roll back earlier replacements too.
	_, err = database.DB.Exec("DELETE FROM quality_profiles WHERE series_id>0; CREATE UNIQUE INDEX fail_copy ON quality_profiles ((1))")
	check(t, err)
	p, err := m.PreviewLocal(b.ID)
	check(t, err)
	if _, err = m.Apply(p.Token); err == nil || !strings.Contains(err.Error(), "copy quality_profiles") {
		t.Fatal("expected a mid-restore failure", err)
	}
	if count(t, "SELECT count(*) FROM recovery_events") != 0 || count(t, "SELECT count(*) FROM history") != 0 || setting(t, "media_dir") != "/changed" {
		t.Fatal("partial transaction after rejected restore")
	}
	_, err = database.DB.Exec("DROP INDEX fail_copy")
	check(t, err)
	// Simulate the archive directory being unavailable during confirmation.
	file, err := os.Open(m.filename(b.ID))
	check(t, err)
	defer file.Close()
	p, err = m.PreviewUpload(file, false)
	check(t, err)
	old := m.Dir
	m.Dir = filepath.Join(old, "blocked")
	check(t, os.WriteFile(m.Dir, []byte("x"), 0600))
	if _, err = m.Apply(p.Token); err == nil || !strings.Contains(err.Error(), "rollback backup") {
		t.Fatal("restored without a safety copy")
	}
	m.Dir = old
	if setting(t, "media_dir") != "/changed" || count(t, "SELECT count(*) FROM history") != 0 {
		t.Fatal("unexpected mutation")
	}
}

func TestBeforeMigrationAndFutureVersion(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "link-anime.db")
	old, err := sql.Open("sqlite", path)
	check(t, err)
	_, err = old.Exec(`CREATE TABLE settings(key TEXT PRIMARY KEY,value TEXT NOT NULL);
 CREATE TABLE history(id INTEGER PRIMARY KEY,media_type TEXT,show_name TEXT,file_count INTEGER,dest_path TEXT);
 CREATE TABLE linked_files(id INTEGER PRIMARY KEY,history_id INTEGER,file_path TEXT);
 INSERT INTO history VALUES(9,'series','Rain',1,'/media/Rain');
 INSERT INTO linked_files VALUES(1,9,'/media/Rain/01.mkv');`)
	check(t, err)
	check(t, old.Close())
	m := New(filepath.Join(dir, "archives"), "v2")
	defer m.Close()
	check(t, database.InitWithBackup(dir, m.BeforeMigration))
	defer database.Close()
	info, err := m.Overview()
	check(t, err)
	if len(info.Backups) != 1 || info.Backups[0].Kind != "migration" || info.Backups[0].Schema != 0 {
		t.Fatal(info)
	}
	p, err := m.PreviewLocal(info.Backups[0].ID)
	check(t, err)
	_, err = m.Apply(p.Token)
	check(t, err)
	if count(t, "SELECT count(*) FROM history WHERE batch_id='legacy-9'") != 1 {
		t.Fatal("old rows were not upgraded")
	}
	database.Close()
	check(t, database.InitWithBackup(dir, m.BeforeMigration))
	info, err = m.Overview()
	check(t, err)
	if len(info.Backups) != 2 {
		t.Fatal("unexpected migration copy on restart", info)
	}
	_, err = database.DB.Exec("PRAGMA user_version=999")
	check(t, err)
	database.Close()
	if err = database.InitWithBackup(dir, m.BeforeMigration); err == nil {
		t.Fatal("downgrade allowed")
	}
}
