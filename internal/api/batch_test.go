package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"link-anime/internal/auth"
	"link-anime/internal/config"
	"link-anime/internal/database"
	"link-anime/internal/linker"
	"link-anime/internal/models"
)

func TestBatchReviewAndSelectiveUndo(t *testing.T) {
	dir := t.TempDir()
	if err := database.Init(dir); err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	cfg := &config.Config{
		DownloadDir: filepath.Join(dir, "downloads"),
		MediaDir:    filepath.Join(dir, "shows"),
		MoviesDir:   filepath.Join(dir, "movies"),
	}
	if err := os.Mkdir(cfg.DownloadDir, 0755); err != nil {
		t.Fatal(err)
	}
	var messages atomic.Int32
	webhook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		messages.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer webhook.Close()
	s := &Server{Config: cfg}
	s.Notifier.Store(newNotifier(webhook.URL))
	router := NewRouter(s, http.Dir(dir))
	session, err := auth.CreateSession()
	if err != nil {
		t.Fatal(err)
	}
	defer auth.DestroySession(session)
	request := func(method, path string, body any, status int, out any) {
		t.Helper()
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(method, "/api"+path, bytes.NewReader(data))
		req.AddCookie(&http.Cookie{Name: "link-anime-session", Value: session})
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != status {
			t.Fatalf("%s %s returned %d: %s", method, path, rec.Code, rec.Body.String())
		}
		if out != nil {
			if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
	}

	var input batchRequest
	for _, name := range []string{"Example - 01.mkv", "Example - 02.mkv"} {
		if err := os.WriteFile(filepath.Join(cfg.DownloadDir, name), []byte(name), 0644); err != nil {
			t.Fatal(err)
		}
		input.Items = append(input.Items, models.LinkRequest{Source: name, Type: "series", Name: "Example", Season: 1})
	}
	request("POST", "/link/batch", input, 400, nil)
	var preview, result models.LinkBatch
	request("POST", "/link/batch/preview", input, 200, &preview)
	input.Revision = preview.Revision
	input.Items[0].Season = 3
	request("POST", "/link/batch", input, 409, nil)
	if _, err := os.Stat(cfg.MediaDir); !os.IsNotExist(err) || messages.Load() != 0 {
		t.Fatal("unreviewed changes took effect")
	}
	input.Items[0].Season = 1
	request("POST", "/link/batch", input, 200, &result)
	if messages.Load() != 1 || result.ID == "" {
		t.Fatal("expected one notification per batch", messages.Load(), result.ID)
	}
	path := "/history/batches/" + result.ID
	var files []linker.HistoryFile
	request("GET", path, nil, 200, &files)
	if len(files) != 2 {
		t.Fatal(files)
	}
	season := 2
	repair := linker.RepairRequest{FileID: files[0].ID, Action: "move", Name: "Correct", Season: &season}
	var plan linker.RepairPlan
	request("POST", "/library/repairs/apply", repair, 400, nil)
	request("POST", "/library/repairs/preview", repair, 200, &plan)
	if plan.Revision == "" {
		t.Fatal("no preview")
	}
	if _, err := os.Stat(plan.NewPath); !os.IsNotExist(err) {
		t.Fatal("preview changed disk")
	}
	repair.Revision = plan.Revision
	request("POST", "/library/repairs/apply", repair, 200, nil)
	request("POST", "/library/repairs/apply", repair, 409, nil)
	var health linker.Health
	request("GET", "/library/health", nil, 200, &health)
	if len(health.Repairs) != 1 || health.Repairs[0].NewPath != plan.NewPath || messages.Load() != 1 {
		t.Fatal(health)
	}
	request("POST", path+"/undo", map[string][]int64{"fileIds": {files[1].ID}}, 200, nil)
	request("GET", path, nil, 200, &files)
	if len(files) != 2 || files[0].Status != "linked" || files[1].Status != "undone" || messages.Load() != 2 {
		t.Fatal(files, messages.Load())
	}
}
