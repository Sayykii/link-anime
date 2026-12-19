package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"link-anime/internal/database"
	"link-anime/internal/models"
	"link-anime/internal/recovery"
	"link-anime/internal/rss"
	"link-anime/internal/tasks"
)

func waitTask(t *testing.T, s *Server, id string) tasks.Task {
	t.Helper()
	until := time.Now().Add(4 * time.Second)
	for time.Now().Before(until) {
		for _, task := range s.Tasks.List() {
			if task.ID == id && task.Finished != nil {
				return task
			}
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("task %s still pending: %+v", id, s.Tasks.List())
	return tasks.Task{}
}

func TestTasksManageChecksWithoutInvalidatingPreview(t *testing.T) {
	s := recoveryServer(t)
	stop := s.StartOperations()
	defer stop()
	submit := func(kind, target string) tasks.Task {
		t.Helper()
		var job tasks.Task
		s.request(t, "POST", "/tasks", tasks.Request{Kind: kind, Target: target}, 202, &job)
		task := waitTask(t, s.Server, job.ID)
		if task.Status != tasks.Completed || task.Started == nil || task.Cancellable {
			t.Fatalf("incomplete %+v", task)
		}
		return task
	}
	s.request(t, "POST", "/tasks", tasks.Request{Kind: "restore"}, 400, nil)
	s.request(t, "POST", "/tasks", tasks.Request{Kind: "verify", Target: "../test"}, 400, nil)
	backup := submit("backup", "")
	if backup.BackupID == "" || backup.Total != 5 || backup.Done != 5 {
		t.Fatal(backup)
	}
	var preview recovery.Preview
	s.request(t, "POST", "/recovery/"+backup.BackupID+"/preview", nil, 200, &preview)
	submit("verify", backup.BackupID)
	submit("integrity", "")
	submit("rescan", "")
	var list []tasks.Task
	s.request(t, "GET", "/tasks", nil, 200, &list)
	if len(list) < 4 {
		t.Fatal(list)
	}
	s.request(t, "POST", "/recovery/restore", confirmation{Token: preview.Token, Confirm: true}, 200, nil)
	s.recoveryChecks.Wait()
	if !rss.Paused() {
		t.Fatal("restore did not pause automation")
	}
}

func TestBackgroundTaskControlAvailableDuringMaintenance(t *testing.T) {
	s := recoveryServer(t)
	started := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/api/v3/Series" {
			t.Errorf("unexpected request %s", r.URL)
		}
		close(started)
		<-r.Context().Done()
	}))
	defer upstream.Close()
	s.Shoko.Store(newShokoClient(upstream.URL, "test"))
	stop := s.StartOperations()
	defer stop()
	var job tasks.Task
	s.request(t, "POST", "/tasks", tasks.Request{Kind: "sync"}, 202, &job)
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("did not start sync")
	}
	if !s.Maintenance.TryLock() {
		t.Fatal("remote reads held the database maintenance lock")
	}
	s.Maintenance.Unlock()
	var list []tasks.Task
	s.request(t, "GET", "/tasks", nil, 200, &list)
	s.request(t, "POST", "/tasks/"+job.ID+"/cancel", nil, 202, nil)
	if v := waitTask(t, s.Server, job.ID); v.Status != "cancelled" || !v.Retryable {
		t.Fatal(v)
	}
	s.Maintenance.Lock()
	defer s.Maintenance.Unlock()
	s.request(t, "GET", "/tasks", nil, 200, nil)
}

func TestHealthReportsOnlyOperationalData(t *testing.T) {
	s := recoveryServer(t)
	const canary = "PRIVATE-VALUE-DO-NOT-INCLUDE"
	var failed atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if failed.Load() {
			http.Error(w, canary, 500)
			return
		}
		switch r.URL.Path {
		case "/api/v2/auth/login":
			w.WriteHeader(204)
		case "/api/v2/torrents/info":
			if r.URL.Query().Get("limit") != "1" {
				t.Error("unbounded health request")
			}
			fmt.Fprintf(w, `[{"name":"%s"}]`, canary)
		case "/api/v3/Series":
			if r.Header.Get("apikey") != canary || r.URL.Query().Get("pageSize") != "1" {
				t.Error("expected authenticated single-page read")
			}
			fmt.Fprintf(w, `{"Total":1,"List":[{"Name":"%s"}]}`, canary)
		default:
			t.Error(r.URL)
		}
	}))
	defer srv.Close()
	s.Config.QbitPass = canary
	s.Config.QbitUser = canary
	s.Config.Version = canary
	s.Config.ShokoURL = srv.URL
	s.Config.QbitURL = srv.URL
	s.Config.ShokoAPIKey = canary
	s.Config.NotifyURL = srv.URL + "/" + canary
	s.ReinitClients()
	if err := rss.CreateRule(&models.RSSRule{Name: canary, Query: canary, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := database.DB.Exec("UPDATE rss_rules SET last_check=CURRENT_TIMESTAMP"); err != nil {
		t.Fatal(err)
	}
	if err := database.SetSetting("recovery_hold", "1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Recovery.Create("manual", canary); err != nil {
		t.Fatal(err)
	}
	var status feedReport
	s.request(t, "GET", "/rss/status", nil, 200, &status)
	if !status.Paused || status.Enabled != 1 || status.Status != "paused" {
		t.Fatal(status)
	}
	check := func(expected string) {
		t.Helper()
		var v healthReport
		resp := s.request(t, "GET", "/system/diagnostics", nil, 200, &v)
		for _, secret := range []string{canary, srv.URL, s.Config.DataDir, s.Config.MediaDir, s.Recovery.Dir, "127.0.0.1"} {
			if strings.Contains(resp.Body.String(), secret) {
				t.Error("private data in diagnostics")
			}
		}
		if !strings.HasPrefix(resp.Header().Get("Content-Disposition"), "attachment") || resp.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatal(resp.Header())
		}
		if v.Shoko.Status != expected || v.Qbit.Status != expected || v.Database.Bytes == 0 || v.Database.Status != "ok" || v.Backups.Latest == nil || v.Backups.Status != "ok" || v.RSS.Status != "paused" || len(v.Storage) != 5 || v.Storage[0].Free == 0 {
			t.Fatal(v)
		}
	}
	check("ok")
	failed.Store(true)
	check("unavailable")
	s.Config.MediaDir = filepath.Join(t.TempDir(), "not-mounted")
	if _, err := os.Stat(s.Config.MediaDir); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	var unavailable healthReport
	s.request(t, "GET", "/system/health", nil, 200, &unavailable)
	if unavailable.Storage[0].Status != "unavailable" {
		t.Fatal(unavailable)
	}
}

func TestMaintenanceEndpointsRequireBrowserSession(t *testing.T) {
	s := recoveryServer(t)
	if err := database.SetSetting("api_key", "test-only"); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/tasks", "/system/health", "/system/diagnostics"} {
		req := httptest.NewRequest("GET", "/api"+path, nil)
		req.Header.Set("X-API-Key", "test-only")
		w := httptest.NewRecorder()
		s.router.ServeHTTP(w, req)
		if w.Code != 403 {
			t.Error(path, w.Code)
		}
	}
}
