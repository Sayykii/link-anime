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

	"link-anime/internal/shoko"
)

// A folder listing and the episode screen have already read cross-references
// and watched state. Opening Files should need only the relevant detail pages.
func TestSeriesInspectionUsesSharedEvidence(t *testing.T) {
	s := indexServer(t)
	root := filepath.Join(s.Config.MediaDir, "Rain", "Season 01")
	if err := os.MkdirAll(root, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "unidentified.mkv"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	var rich, light, episodes, global, catalog atomic.Int32
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch r.URL.Path {
		case "/api/v3/Series":
			catalog.Add(1)
			fmt.Fprint(w, `{"Total":2,"List":[{"IDs":{"ID":1},"Name":"Rain"},{"IDs":{"ID":2},"Name":"Snow"}]}`)
		case "/api/v3/Series/1/Episode":
			episodes.Add(1)
			fmt.Fprint(w, `{"Total":1,"List":[{"IDs":{"ID":41,"ParentSeries":1},"Size":2,"AniDB":{"EpisodeNumber":1,"Type":"Episode"}}]}`)
		case "/api/v3/Episode":
			global.Add(1)
			fmt.Fprint(w, `{"Total":2,"List":[{"IDs":{"ID":41,"ParentSeries":1}},{"IDs":{"ID":42,"ParentSeries":2}}]}`)
		case "/api/v3/File":
			first, last, detail := 1, 302, ""
			if strings.Contains(q.Get("include"), "MediaInfo") {
				rich.Add(1)
				detail = `,"Release":{"Source":"BluRay","Version":2}`
				fmt.Sscan(q.Get("page"), &first)
				first = (first-1)*150 + 1
				last = min(first+149, last)
			} else {
				light.Add(1)
			}
			fmt.Fprint(w, `{"Total":302,"List":[`)
			for i := first; i <= last; i++ {
				if i != first {
					fmt.Fprint(w, ",")
				}
				name, id := "Snow", 2
				if i == 301 || i == 302 {
					name, id = "Rain", 1
				}
				fmt.Fprintf(w, `{"ID":%d,"Size":1,"Locations":[{"RelativePath":"%s/Season 01/file-%d.mkv"}],"SeriesIDs":[{"SeriesID":{"ID":%d},"EpisodeIDs":[{"ID":%d}]}]%s}`, i, name, i, id, id+40, detail)
			}
			fmt.Fprint(w, "]}")
		default:
			t.Error(r.URL)
			w.WriteHeader(404)
		}
	}))
	defer mock.Close()
	c := shoko.New(mock.URL, "test")
	s.Shoko.Store(c)
	if _, err := c.BuildFolderMap(false); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Catalog(false); err != nil {
		t.Fatal(err)
	}
	if _, err := c.SeriesEpisodes(1, true, true); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		w := getIndex(s.handleInspection, "/?series=1")
		var rows []shoko.FileReview
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &rows) != nil || len(rows) != 3 || rows[0].Status != "not-found" {
			t.Fatalf("expected two releases and unmatched local file, got %d %.500s", w.Code, w.Body.String())
		}
		for _, row := range rows[1:] {
			if row.Status != "recognized" || row.ID < 301 || row.Quality == nil || row.Quality.Source != "BluRay" || len(row.Duplicates) != 1 || row.Matches[0].Number == nil {
				t.Errorf("wrong scoped evidence: %+v", row)
			}
		}
	}
	if global.Load() != 0 || episodes.Load() != 1 || rich.Load() != 1 || light.Load() != 1 || catalog.Load() != 1 {
		t.Fatalf("unnecessary reads: %d global and %d individual episodes, %d rich and %d light file pages, %d catalogs", global.Load(), episodes.Load(), rich.Load(), light.Load(), catalog.Load())
	}
}
