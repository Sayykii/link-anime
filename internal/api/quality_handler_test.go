package api

import (
	"bytes"
	"encoding/json"
	"fmt"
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
	"link-anime/internal/shoko"
)

func TestQualityProfilesAndAlternateReview(t *testing.T) {
	dir := t.TempDir()
	if err := database.Init(dir); err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	var changed atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Error("unexpected write", r.URL)
		}
		switch r.URL.Path {
		case "/api/v3/Series":
			fmt.Fprint(w, `{"Total":1,"List":[{"Name":"Rain","IDs":{"ID":2}}]}`)
		case "/api/v3/File":
			assignments := `[{"ID":12}]`
			if changed.Load() {
				assignments = `[{"ID":12},{"ID":13}]`
			}
			fmt.Fprintf(w, `{"Total":2,"List":[
			{"ID":1,"Size":5,"Locations":[{"RelativePath":"Rain/Season 1/a.mkv"}],"SeriesIDs":[{"SeriesID":{"ID":2},"EpisodeIDs":[{"ID":12}]}],"MediaInfo":{"Video":[{"Height":1080}]}},
			{"ID":2,"Size":5,"Locations":[{"RelativePath":"Rain/Season 1/b.mkv"}],"SeriesIDs":[{"SeriesID":{"ID":2},"EpisodeIDs":%s}],"Resolution":"720p"}]}`, assignments)
		case "/api/v3/Episode":
			fmt.Fprint(w, `{"Total":2,"List":[{"IDs":{"ID":12,"ParentSeries":2},"AniDB":{"EpisodeNumber":45},"TMDB":{"Episodes":[{"SeasonNumber":2,"EpisodeNumber":1}]}},{"IDs":{"ID":13,"ParentSeries":2}}]}`)
		default:
			t.Error(r.URL)
		}
	}))
	defer srv.Close()
	s := &Server{Config: &config.Config{DownloadDir: t.TempDir(), MediaDir: t.TempDir(), MoviesDir: t.TempDir()}}
	s.Shoko.Store(shoko.New(srv.URL, "test"))
	router := NewRouter(s, http.Dir(dir))
	session, err := auth.CreateSession()
	if err != nil {
		t.Fatal(err)
	}
	defer auth.DestroySession(session)
	request := func(method, path string, body any, status int, out any) {
		t.Helper()
		payload, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(method, "/api/library/"+path, bytes.NewReader(payload))
		req.AddCookie(&http.Cookie{Name: "link-anime-session", Value: session})
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != status {
			t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body)
		}
		if out != nil {
			if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
	}

	request("PUT", "quality/profiles/0", database.QualityProfile{Minimum: 720, Groups: []string{"Team"}}, 200, nil)
	request("PUT", "quality/profiles/2", database.QualityProfile{Minimum: 1080, Dual: true}, 200, nil)
	request("PUT", "quality/profiles/77", database.QualityProfile{}, 409, nil)
	request("PUT", "quality/profiles/-3", nil, 400, nil)
	request("PUT", "quality/profiles/2", database.QualityProfile{Minimum: -1}, 400, nil)
	request("PUT", "quality/profiles/2", database.QualityProfile{Groups: []string{"A", "a"}}, 400, nil)
	var profiles map[int]database.QualityProfile
	request("GET", "quality/profiles", nil, 200, &profiles)
	if len(profiles) != 2 || !profiles[2].Dual || profiles[0].Minimum != 720 || profiles[0].Audio == nil {
		t.Fatal(profiles)
	}
	if other, err := database.QualityProfiles("another server"); err != nil || len(other) != 1 || other[0].Minimum != 720 {
		t.Fatal(other, err)
	}
	request("PUT", "quality/profiles/2", nil, 200, nil)
	if after, _ := database.QualityProfiles(srv.URL); len(after) != 1 {
		t.Fatal(after)
	}

	roots := s.linkRoots()
	var items []models.LinkRequest
	for _, name := range []string{"a.mkv", "b.mkv"} {
		if err := os.WriteFile(filepath.Join(roots.Downloads, name), []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
		items = append(items, models.LinkRequest{Source: name, Type: "series", Name: "Rain", Season: 1})
	}
	plan := linker.Preview(items, roots.Downloads, roots.Shows, roots.Movies)
	if _, err := linker.Execute(items, plan.Revision, roots.Downloads, roots.Shows, roots.Movies, nil); err != nil {
		t.Fatal(err)
	}
	inspect := func() map[int]shoko.FileReview {
		t.Helper()
		var rows []shoko.FileReview
		request("GET", "inspection", nil, 200, &rows)
		files := map[int]shoko.FileReview{}
		for _, row := range rows {
			files[row.ID] = row
		}
		return files
	}
	files := inspect()
	if len(files) != 2 || !files[1].NeedsReview() || files[1].Quality.Height != 1080 || len(files[1].Matches[0].Placements) != 1 {
		t.Fatal(files)
	}
	key := database.EpisodeKey{Series: 2, Episode: 12}
	id := 77
	choice := database.ReleaseChoice{EpisodeKey: key, Files: []int{1, 2}, Keep: &id}
	request("PUT", "quality/choice", choice, 400, nil)
	id = 0
	request("PUT", "quality/choice", choice, 200, nil)
	files = inspect()
	if !files[1].Reviewed || files[2].NeedsReview() || *files[1].Matches[0].Keep != 0 {
		t.Fatal(files)
	}
	unlink := map[string]any{"series": 2, "episode": 12, "keep": files[1], "remove": files[2]}
	request("POST", "quality/unlink", unlink, 409, nil)
	choice.Keep = nil
	request("PUT", "quality/choice", choice, 200, nil)
	if !inspect()[1].NeedsReview() {
		t.Fatal("reset failed")
	}
	id, choice.Keep = 1, &id
	request("PUT", "quality/choice", choice, 200, nil)
	choice.Files = []int{1, 2, 3}
	request("PUT", "quality/choice", choice, 409, nil)
	changed.Store(true)
	request("POST", "quality/unlink", unlink, 409, nil)
	changed.Store(false)
	b := files[2]
	b.Path = files[1].Path
	unlink["remove"] = b
	request("POST", "quality/unlink", unlink, 409, nil)
	unlink["remove"] = files[2]
	for _, f := range files {
		if _, err := os.Stat(f.Path); err != nil {
			t.Fatal("unexpected removal", err)
		}
	}
	request("POST", "quality/unlink", unlink, 200, nil)
	request("POST", "quality/unlink", unlink, 409, nil)
	if _, err := os.Stat(files[2].Path); !os.IsNotExist(err) {
		t.Fatal("reviewed alternate still present", err)
	}
	for _, path := range []string{files[1].Path, files[1].Source, files[2].Source} {
		if _, err := os.Stat(path); err != nil {
			t.Fatal("must keep", path, err)
		}
	}
}

func TestNewVersionReopensDuplicateReview(t *testing.T) {
	key := database.EpisodeKey{Series: 7, Episode: 12}
	id := 1
	rows := []shoko.FileReview{}
	for i := 1; i <= 3; i++ {
		rows = append(rows, shoko.FileReview{Status: "recognized", ID: i, Matches: []shoko.Reference{{Series: 7, Episode: 12}}, Duplicates: []string{"another.mkv"}})
	}
	applyChoices(rows, map[database.EpisodeKey]database.ReleaseChoice{key: {EpisodeKey: key, Keep: &id, Files: []int{1, 2}}})
	if rows[0].Reviewed || !rows[0].NeedsReview() {
		t.Fatal(rows)
	}
}
