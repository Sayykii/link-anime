package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/go-chi/chi/v5"

	"link-anime/internal/config"
	"link-anime/internal/database"
	"link-anime/internal/models"
	"link-anime/internal/shoko"
)

func indexServer(t *testing.T) *Server {
	t.Helper()
	cfg := &config.Config{DataDir: t.TempDir(), MediaDir: filepath.Join(t.TempDir(), "shows"), MoviesDir: t.TempDir(), DownloadDir: t.TempDir()}
	if err := database.Init(cfg.DataDir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(database.Close)
	return &Server{Config: cfg}
}

func getIndex(h http.HandlerFunc, path string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h(w, httptest.NewRequest(http.MethodGet, path, nil))
	return w
}

func TestUnavailableStorageCannotMasqueradeAsEmpty(t *testing.T) {
	s := indexServer(t)
	for _, h := range []http.HandlerFunc{s.handleGetStats, s.handleGetShows} {
		w := getIndex(h, "/")
		if w.Code != 503 {
			t.Errorf("missing storage returned %d %s", w.Code, w.Body)
		}
	}
	root := s.Config.MediaDir
	dir := filepath.Join(root, "Example", "Season 01")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "one.mkv"), []byte("example"), 0600); err != nil {
		t.Fatal(err)
	}
	w := getIndex(s.handleGetStats, "/")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"episodes":1`) {
		t.Fatal(w.Code, w.Body)
	}
	if err := os.Rename(root, root+"-offline"); err != nil {
		t.Fatal(err)
	}
	for _, h := range []http.HandlerFunc{s.handleGetStats, s.handleGetShows} {
		w := getIndex(h, "/")
		if w.Code != 200 || w.Header().Get("X-Library-Stale") == "" || !strings.Contains(w.Body.String(), `"episodes":1`) {
			t.Errorf("lost previous snapshot %d %s", w.Code, w.Body)
		}
	}
	if err := os.Rename(root+"-offline", root); err != nil {
		t.Fatal(err)
	}
	w = getIndex(s.handleGetShows, "/?summary=true")
	var shows []models.Show
	if json.Unmarshal(w.Body.Bytes(), &shows) != nil || w.Header().Get("X-Library-Stale") != "" || len(shows) != 1 || shows[0].Episodes != 1 || strings.Contains(w.Body.String(), "one.mkv") {
		t.Fatal(w.Code, w.Body)
	}
	w = getIndex(s.handleGetShows, "/")
	if !strings.Contains(w.Body.String(), "one.mkv") {
		t.Fatal("original response must retain filenames", w.Body)
	}
}

func TestShokoBrowseFallbackIsOptInAndScopedToTheConnection(t *testing.T) {
	var offline atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if offline.Load() {
			w.WriteHeader(503)
			return
		}
		switch r.URL.Path {
		case "/api/v3/Series":
			fmt.Fprint(w, `{"Total":1,"List":[{"IDs":{"ID":7},"Name":"Rain"}]}`)
		case "/api/v3/Series/7":
			fmt.Fprint(w, `{"IDs":{"ID":7},"Name":"Rain"}`)
		case "/api/v3/Series/7/Episode":
			fmt.Fprint(w, `{"Total":1,"List":[{"IDs":{"ID":1,"ParentSeries":7},"Name":"Rain"}]}`)
		default:
			t.Error(r.URL)
		}
	}))
	defer srv.Close()
	s := indexServer(t)
	s.Shoko.Store(shoko.New(srv.URL, "test"))
	router := chi.NewRouter()
	router.Get("/catalog", s.handleShokoCatalog)
	router.Get("/{id}", s.handleShokoSeriesDetail)
	router.Get("/{id}/episodes", s.handleShokoSeriesEpisodes)
	request := func(path string, want int, stale bool) {
		t.Helper()
		w := getIndex(router.ServeHTTP, path)
		if w.Code != want || (w.Header().Get("X-Shoko-Stale") != "") != stale || (want == 200) != strings.Contains(w.Body.String(), "Rain") {
			t.Fatalf("%s got %d %v %s", path, w.Code, w.Header(), w.Body)
		}
	}
	for _, p := range []string{"/catalog", "/7", "/7/episodes"} {
		request(p, 200, false)
	}
	offline.Store(true)
	for _, p := range []string{"/catalog", "/7", "/7/episodes"} {
		request(p+"?refresh=true&cached=true", 200, true)
		request(p, 502, false)
	}
	request("/7/episodes?includeMissing=true&cached=true", 502, false)
	s.Shoko.Store(shoko.New(srv.URL, "next"))
	request("/catalog?cached=true", 502, false)
}

func TestUnavailableRootDoesNotGetRecreatedByLink(t *testing.T) {
	s := indexServer(t)
	if err := os.WriteFile(filepath.Join(s.Config.DownloadDir, "01.mkv"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	s.handleLink(w, httptest.NewRequest("POST", "/link", strings.NewReader(`{"name":"Example","source":"01.mkv","type":"series","season":1}`)))
	if w.Code != 503 {
		t.Fatal(w.Code, w.Body)
	}
	if _, err := os.Stat(s.Config.MediaDir); !os.IsNotExist(err) {
		t.Fatal("created an unmounted library")
	}
}
