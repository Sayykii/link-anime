package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"link-anime/internal/config"
	"link-anime/internal/database"
	"link-anime/internal/linker"
	"link-anime/internal/models"
	"link-anime/internal/shoko"
)

func TestWebUIBase(t *testing.T) {
	for url, want := range map[string]string{
		"https://anime.local":            "https://anime.local/webui",
		"http://example.org:8111/webui/": "http://example.org:8111/webui",
		"https://example.org/shoko/":     "https://example.org/shoko/webui",
		"//example.org":                  "", "https://": "", "file:///example": "",
		"https://user@example.org": "", "https://example.org/?test=1": "", "https://example.org/#test": "",
	} {
		if got := webUIBase(url); got != want {
			t.Errorf("webUIBase(%q) = %q, want %q", url, got, want)
		}
	}
}

func TestBrowserURLIsIndependentOfShokoAPI(t *testing.T) {
	if err := database.Init(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Error("unexpected write", r.URL)
		}
		w.WriteHeader(404)
	}))
	defer srv.Close()
	s := &Server{}
	s.Shoko.Store(shoko.New(srv.URL, "key"))
	router := chi.NewRouter()
	router.Get("/{id}", s.handleSeriesExtras)
	for browser, expected := range map[string]string{
		"":                           srv.URL + "/webui/collection/series/7",
		"https://anime.local/webui/": "https://anime.local/webui/collection/series/7",
	} {
		if err := database.SetSetting("shoko_web_url", browser); err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest("GET", "/7", nil))
		var extras shoko.SeriesExtras
		if err := json.Unmarshal(w.Body.Bytes(), &extras); err != nil || len(extras.Unavailable) != 2 || extras.WebURL != expected || s.Shoko.Load().ServerURL() != srv.URL {
			t.Fatal(w.Body, err)
		}
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest("GET", "/0", nil))
	if w.Code != 400 {
		t.Fatal(w.Code)
	}
}

func TestInspectLocalLinksAndSeasonChoices(t *testing.T) {
	if err := database.Init(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	s := &Server{Config: &config.Config{DownloadDir: t.TempDir(), MediaDir: t.TempDir(), MoviesDir: t.TempDir()}}
	roots := s.linkRoots()
	const name = "Harbor.S02E01.mkv"
	source := filepath.Join(roots.Downloads, name)
	if err := os.WriteFile(source, []byte("video"), 0600); err != nil {
		t.Fatal(err)
	}
	link := []models.LinkRequest{{Source: name, Name: "Harbor", Type: "series", Season: 1}}
	plan := linker.Preview(link, roots.Downloads, roots.Shows, roots.Movies)
	if _, err := linker.Execute(link, plan.Revision, roots.Downloads, roots.Shows, roots.Movies, nil); err != nil {
		t.Fatal(err)
	}
	show := filepath.Join(roots.Shows, "Harbor")
	season := filepath.Join(show, "Season 1")
	other := filepath.Join(season, "other.mkv")
	if err := os.WriteFile(other, []byte("other"), 0600); err != nil {
		t.Fatal(err)
	}
	movieSeason := filepath.Join(roots.Movies, "Harbor", "Season 1")
	for _, dir := range []string{movieSeason, filepath.Join(show, "Specials"), filepath.Join(show, "Behind the scenes"), filepath.Join(season, "S02")} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(roots.Downloads, filepath.Join(show, "S03")); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Error("unexpected Shoko change")
		}
		switch r.URL.Path {
		case "/api/v3/File":
			fmt.Fprint(w, `{"Total":2,"List":[{"ID":4,"Size":5,"Locations":[{"RelativePath":"Anime/Harbor/Season 1/Harbor.S02E01.mkv"}],"SeriesIDs":[{"SeriesID":{"ID":7},"EpisodeIDs":[{"ID":11}]}]},
			{"ID":5,"Size":5,"Locations":[{"RelativePath":"Anime/Harbor/Season 1/other.mkv"}]}]}`)
		case "/api/v3/Series":
			fmt.Fprint(w, `{"Total":1,"List":[{"Name":"Harbor","IDs":{"ID":7}}]}`)
		case "/api/v3/Episode":
			fmt.Fprint(w, `{"Total":1,"List":[{"IDs":{"ID":11,"ParentSeries":7},"AniDB":{"EpisodeNumber":21,"Type":"Episode"}}]}`)
		default:
			t.Error(r.URL)
		}
	}))
	defer srv.Close()
	s.Shoko.Store(shoko.New(srv.URL, "key"))
	save := func(path, id string, status int) {
		t.Helper()
		w := httptest.NewRecorder()
		body := fmt.Sprintf(`{"path":%q,"shokoId":%s}`, path, id)
		s.handleSaveFolderMatch(w, httptest.NewRequest("PUT", "/", strings.NewReader(body)))
		if w.Code != status {
			t.Fatal(path, w.Code, w.Body)
		}
	}
	for _, path := range []string{movieSeason, roots.Downloads, filepath.Join(show, "S03"), filepath.Join(show, "Behind the scenes"), filepath.Join(season, "S02")} {
		save(path, "7", 400)
	}
	save(filepath.Join(show, "Specials"), "7", 200)
	save(season, "7", 200)
	inspect := func() []shoko.FileReview {
		t.Helper()
		w := httptest.NewRecorder()
		s.handleInspection(w, httptest.NewRequest("GET", "/", nil))
		var rows []shoko.FileReview
		if err := json.Unmarshal(w.Body.Bytes(), &rows); err != nil || len(rows) != 2 {
			t.Fatal(w.Body, err)
		}
		return rows
	}
	rows := inspect()
	f := rows[0]
	if f.Status != "recognized" || f.LinkStatus != "linked" || f.LinkID == 0 || f.Source != source || f.Path != filepath.Join(season, name) || f.ExpectedID != 7 || !f.SeasonConfirmed || f.FilenameSeason == nil || *f.FilenameSeason != 2 {
		t.Fatalf("tracked: %+v", f)
	}
	if other := rows[1]; other.Status != "unrecognized" || other.LinkStatus != "untracked" || other.LinkID != 0 || other.ID != 5 || other.Revision == "" {
		t.Fatalf("untracked: %+v", other)
	}
	save(season, "null", 200)
	if inspect()[0].SeasonConfirmed {
		t.Fatal("automatic matching must restore the warning when there is no season evidence")
	}
}
