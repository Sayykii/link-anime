package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"link-anime/internal/auth"
	"link-anime/internal/config"
	"link-anime/internal/database"
	"link-anime/internal/linker"
	"link-anime/internal/models"
	"link-anime/internal/recovery"
	"link-anime/internal/rss"
)

type recoveryAPI struct {
	*Server
	router  http.Handler
	session string
}

func recoveryServer(t *testing.T) *recoveryAPI {
	t.Helper()
	dir := t.TempDir()
	cfg := &config.Config{DataDir: dir, DownloadDir: t.TempDir(), MediaDir: t.TempDir(), MoviesDir: t.TempDir(), QbitCategory: "anime"}
	m := recovery.New(filepath.Join(dir, "backups"), "test-version")
	if err := database.InitWithBackup(dir, m.BeforeMigration); err != nil {
		t.Fatal(err)
	}
	if err := m.Init(); err != nil {
		t.Fatal(err)
	}
	s := &Server{Config: cfg, Recovery: m}
	s.Poller = rss.NewPoller(nil, s.Qbit.Load, 0)
	token, err := auth.CreateSession()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		auth.DestroySession(token)
		s.recoveryChecks.Wait()
		m.Close()
		database.Close()
	})
	return &recoveryAPI{s, NewRouter(s, nil), token}
}

func (s *recoveryAPI) request(t *testing.T, method, path string, body any, code int, out any) *httptest.ResponseRecorder {
	t.Helper()
	data, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	if raw, ok := body.([]byte); ok {
		data = raw
	}
	req := httptest.NewRequest(method, "/api"+path, bytes.NewReader(data))
	req.Header.Set("Content-Type", "application/json")
	if bytes.HasPrefix(data, []byte("PK")) {
		req.Header.Set("Content-Type", "application/zip")
	}
	if s.session != "" {
		req.AddCookie(&http.Cookie{Name: "link-anime-session", Value: s.session})
	}
	resp := httptest.NewRecorder()
	s.router.ServeHTTP(resp, req)
	if resp.Code != code {
		t.Fatalf("%s %s got %d: %.200s", method, path, resp.Code, resp.Body.String())
	}
	if out != nil {
		if err := json.Unmarshal(resp.Body.Bytes(), out); err != nil {
			t.Fatal(err)
		}
	}
	return resp
}

func TestRecoveryEndpoints(t *testing.T) {
	s := recoveryServer(t)
	var gets atomic.Int32
	shoko := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Error("restore caused a Shoko write", r.URL)
		}
		gets.Add(1)
		fmt.Fprint(w, `{"Total":0,"List":[]}`)
	}))
	defer shoko.Close()
	s.Config.ShokoURL = shoko.URL
	s.Config.ShokoAPIKey = "test"
	s.ReinitClients()
	unauth := *s
	unauth.session = ""
	unauth.request(t, "GET", "/recovery", nil, 401, nil)
	if err := database.SetSetting("api_key", "test-only"); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", "/api/recovery", nil)
	req.Header.Set("X-API-Key", "test-only")
	w := httptest.NewRecorder()
	s.router.ServeHTTP(w, req)
	if w.Code != 403 {
		t.Fatalf("expected browser session requirement, got %d", w.Code)
	}
	var info recovery.Overview
	s.request(t, "GET", "/recovery", nil, 200, &info)
	if info.Policy.Next == nil || info.Policy.At != "03:00" || len(info.Backups) != 0 {
		t.Fatal(info)
	}
	s.request(t, "PUT", "/recovery/schedule", recovery.Policy{Mode: "weekly"}, 400, nil)
	info.Policy.Mode = "custom"
	info.Policy.Days = []int{2, 4}
	s.request(t, "PUT", "/recovery/schedule", info.Policy, 200, nil)
	var b recovery.Backup
	s.request(t, "POST", "/recovery/backup", nil, 200, &b)
	base := "/recovery/" + b.ID
	s.request(t, "POST", "/recovery/verify", nil, 200, nil)
	s.request(t, "POST", base+"/verify", nil, 200, nil)
	archive := s.request(t, "GET", base+"/download", nil, 200, nil)
	if archive.Header().Get("Content-Type") != "application/zip" || !strings.Contains(archive.Header().Get("Cache-Control"), "no-store") {
		t.Fatal(archive.Header())
	}
	conf := s.request(t, "GET", "/recovery/export", nil, 200, nil)
	if bytes.Contains(conf.Body.Bytes(), []byte("test-only")) {
		t.Fatal("API key in export")
	}
	var p recovery.Preview
	s.request(t, "POST", "/recovery/preview", archive.Body.Bytes(), 200, &p)
	s.request(t, "POST", "/recovery/cancel", confirmation{Token: p.Token}, 200, nil)
	s.request(t, "POST", "/recovery/restore", confirmation{Token: p.Token, Confirm: true}, 409, nil)
	s.request(t, "POST", "/recovery/preview", conf.Body.Bytes(), 200, &p)
	var ev recovery.Event
	s.request(t, "POST", "/recovery/restore", confirmation{Token: p.Token}, 400, nil)
	s.request(t, "POST", "/recovery/restore", confirmation{Token: p.Token, Confirm: true}, 200, &ev)
	s.recoveryChecks.Wait()
	if !rss.Paused() || gets.Load() == 0 || ev.SafetyID == "" || ev.Kind != "configuration" {
		t.Fatal("invalid recovery", ev)
	}
	s.request(t, "POST", "/rss/poll", nil, 409, nil)
	s.request(t, "POST", "/recovery/check", nil, 200, nil)
	s.recoveryChecks.Wait()
	s.request(t, "POST", base+"/preview", nil, 200, &p)
	s.request(t, "POST", "/recovery/restore", confirmation{Token: p.Token, Confirm: true}, 200, nil)
	s.recoveryChecks.Wait()
	s.request(t, "GET", "/recovery", nil, 200, &info)
	if len(info.Events) != 2 || info.Events[0].Status != "complete" || len(info.Backups) != 3 || info.Policy.Mode != "custom" || !info.Paused {
		t.Fatal(info)
	}
	s.request(t, "POST", "/recovery/resume", confirmation{Confirm: true}, 200, nil)
	if rss.Paused() {
		t.Fatal("RSS still paused")
	}
	s.request(t, "DELETE", base, nil, 200, nil)
	s.request(t, "GET", base+"/download", nil, 404, nil)
}

func TestMissedScheduleFailureNotifiesOnceThenRetries(t *testing.T) {
	s := recoveryServer(t)
	var calls atomic.Int32
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(204)
	}))
	defer receiver.Close()
	s.Notifier.Store(newNotifier(receiver.URL))
	// Simulate a missed daily run with an unavailable mount.
	if err := database.SetSetting("recovery_schedule", `{"mode":"daily","at":"03:00","days":[],"daily":7,"weekly":4,"safety":12,"next":"2020-04-04T03:00:00Z"}`); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.Recovery.Dir, []byte("blocked"), 0600); err != nil {
		t.Fatal(err)
	}
	s.scheduledBackup()
	s.scheduledBackup()
	info, err := s.Recovery.Overview()
	if err != nil || info.Problem == "" || info.Policy.Next == nil || time.Until(*info.Policy.Next) < 55*time.Minute || calls.Load() != 1 {
		t.Fatal(info, calls.Load(), err)
	}
	alerts, err := database.Events(0, true, "recovery", 5)
	if err != nil || len(alerts) != 1 || alerts[0].Target != "/backups" {
		t.Fatal(alerts, err)
	}
	if err := os.Remove(s.Recovery.Dir); err != nil {
		t.Fatal(err)
	}
	s.Recovery = recovery.New(s.Recovery.Dir, "test-version")
	if err := s.Recovery.Init(); err != nil {
		t.Fatal(err)
	}
	s.scheduledBackup()
	s.scheduledBackup()
	info, err = s.Recovery.Overview()
	if err != nil || len(info.Backups) != 1 || info.Backups[0].Kind != "scheduled" || info.Problem != "" || calls.Load() != 1 {
		t.Fatal(info, err)
	}
	alerts, err = database.Events(0, true, "recovery", 5)
	if err != nil || len(alerts) != 0 {
		t.Fatal("failure alert not resolved", alerts, err)
	}
}

func TestConcurrentRestoreConsumesPreviewOnce(t *testing.T) {
	s := recoveryServer(t)
	var b recovery.Backup
	s.request(t, "POST", "/recovery/backup", nil, 200, &b)
	var p recovery.Preview
	s.request(t, "POST", "/recovery/"+b.ID+"/preview", nil, 200, &p)
	body, err := json.Marshal(confirmation{Token: p.Token, Confirm: true})
	if err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	results := make(chan int, 2)
	for range 2 {
		go func() {
			r := httptest.NewRequest("POST", "/api/recovery/restore", bytes.NewReader(body))
			r.AddCookie(&http.Cookie{Name: "link-anime-session", Value: s.session})
			w := httptest.NewRecorder()
			<-start
			s.router.ServeHTTP(w, r)
			results <- w.Code
		}()
	}
	close(start)
	codes := map[int]int{}
	for range 2 {
		codes[<-results]++
	}
	s.recoveryChecks.Wait()
	info, err := s.Recovery.Overview()
	if err != nil || codes[200] != 1 || codes[409] != 1 || !info.Paused || len(info.Events) != 1 || len(info.Backups) != 2 || info.Backups[0].Kind != "rollback" {
		t.Fatal("duplicate restore or missing rollback copy", codes, info, err)
	}
}

func TestSafetyBackupsFailClosed(t *testing.T) {
	s := recoveryServer(t)
	var calls atomic.Int32
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(204)
	}))
	defer receiver.Close()
	s.Notifier.Store(newNotifier(receiver.URL))
	var batch batchRequest
	for _, file := range []string{"01.mkv", "02.mkv"} {
		if err := os.WriteFile(filepath.Join(s.Config.DownloadDir, file), []byte(file), 0600); err != nil {
			t.Fatal(err)
		}
		batch.Items = append(batch.Items, models.LinkRequest{Source: file, Type: "series", Season: 1, Name: "Rain"})
	}
	var preview, done models.LinkBatch
	s.request(t, "POST", "/link/batch/preview", batch, 200, &preview)
	batch.Revision = preview.Revision
	actual := s.Recovery.Dir
	s.Recovery.Dir = filepath.Join(s.Config.DownloadDir, "01.mkv")
	s.request(t, "POST", "/link/batch", batch, 500, nil)
	if calls.Load() != 1 {
		t.Fatal("missing failure notification")
	}
	for _, r := range preview.Results {
		if _, err := os.Stat(r.Details[0].Destination); !os.IsNotExist(err) {
			t.Fatal("created a link")
		}
	}
	s.Recovery.Dir = actual
	s.request(t, "POST", "/link/batch", batch, 200, &done)
	o, err := s.Recovery.Overview()
	if err != nil || len(o.Backups) != 1 || o.Backups[0].Kind != "safety" || o.Backups[0].Counts.History != 0 {
		t.Fatal(o, err)
	}
	files, err := s.linkRoots().BatchFiles(done.ID)
	if err != nil || len(files) != 2 {
		t.Fatal(files, err)
	}
	s.Recovery.Dir = filepath.Join(s.Config.DownloadDir, "01.mkv")
	s.request(t, "DELETE", "/link/unlink", map[string]any{"path": filepath.Dir(files[0].FilePath)}, 507, nil)
	s.request(t, "POST", "/history/batches/"+done.ID+"/undo", map[string]any{"fileIds": []int64{files[0].ID}}, 507, nil)
	s.request(t, "POST", "/library/repairs/apply", linker.RepairRequest{FileID: files[0].ID, Revision: "test"}, 507, nil)
	_, err = database.DB.Exec("INSERT INTO rss_rules(id,name,query,show_name) VALUES(5,'Rain','Rain','Rain'); INSERT INTO rss_matches(rule_id,title,hash,status) VALUES(5,'test','only','linked')")
	if err != nil {
		t.Fatal(err)
	}
	s.request(t, "DELETE", "/rss/rules", map[string]int{"id": 5}, 507, nil)
	s.request(t, "DELETE", "/rss/matches", map[string]int{"ruleId": 5}, 507, nil)
	rules, err := rss.ListRules()
	if err != nil || len(rules) != 1 || rules[0].MatchCount != 1 {
		t.Fatal("lost RSS records", err)
	}
	for _, f := range files {
		if _, err := os.Stat(f.FilePath); err != nil {
			t.Fatal(err)
		}
	}
	// Recover to before this batch. The files are intentionally still there.
	s.Recovery.Dir = actual
	var p recovery.Preview
	s.request(t, "POST", "/recovery/"+o.Backups[0].ID+"/preview", nil, 200, &p)
	s.request(t, "POST", "/recovery/restore", confirmation{Token: p.Token, Confirm: true}, 200, nil)
	s.recoveryChecks.Wait()
	for _, f := range files {
		a, err := os.Stat(f.FilePath)
		if err != nil {
			t.Fatal(err)
		}
		b, err := os.Stat(f.SourcePath)
		if err != nil || !os.SameFile(a, b) {
			t.Fatal("hardlink changed", err)
		}
	}
	o, err = s.Recovery.Overview()
	if err != nil || len(o.Events) != 1 || o.Events[0].Status != "warning" {
		t.Fatal("expected reports for untracked links", o.Events, err)
	}
}
