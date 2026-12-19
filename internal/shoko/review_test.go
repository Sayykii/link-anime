package shoko

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestGapPagination(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/v3/Episode" || q.Get("type") != "Episode" || q.Get("includeDataFrom") != "AniDB" {
			t.Error(r.URL)
		}
		switch {
		case q.Get("includeUnaired") == "Only":
			fmt.Fprint(w, `{"Total":2,"List":[{"IDs":{"ID":3,"ParentSeries":2},"AniDB":{"EpisodeNumber":6}},{"IDs":{"ID":4},"IsHidden":true,"AniDB":{}}]}`)
		case q.Get("includeMissing") != "Only":
			t.Error("wrong availability filter")
		case q.Get("page") == "1":
			fmt.Fprint(w, `{"Total":2,"List":[{"IDs":{"ID":1,"ParentSeries":2},"AniDB":{"EpisodeNumber":4,"AirDate":"2024-01-01"}}]}`)
		default:
			fmt.Fprint(w, `{"Total":2,"List":[{"IDs":{"ID":2},"Size":1,"AniDB":{}}]}`)
		}
	}))
	defer server.Close()
	gaps, err := New(server.URL, "test").Gaps()
	if err != nil || len(gaps) != 2 || gaps[0].Series != 2 || gaps[1].Date != nil || gaps[1].Number != 6 {
		t.Fatal(gaps, err)
	}
}

func TestReviewAndCorrect(t *testing.T) {
	var changed atomic.Bool
	var writes atomic.Int32
	const original = `{"ID":7,"Size":100,"Locations":[{"RelativePath":"Anime\\Harbor\\Season 01\\01.mkv"}],"SeriesIDs":[{"SeriesID":{"ID":1},"EpisodeIDs":[{"ID":20}]}]}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("apikey") != "test" {
			t.Error("missing key")
		}
		switch r.URL.Path {
		case "/api/v3/Series":
			fmt.Fprint(w, `{"Total":2,"List":[{"IDs":{"ID":1},"Name":"First"},{"IDs":{"ID":2},"Name":"Harbor"}]}`)
		case "/api/v3/File":
			if r.URL.Query().Get("include") != "XRefs" {
				t.Error("missing references")
			}
			fmt.Fprint(w, `{"Total":2,"List":[`+original+`,{"ID":9,"Size":5,"Locations":[{"RelativePath":"unknown.mkv"}],"SeriesIDs":[]}]}`)
		case "/api/v3/File/7":
			if changed.Load() {
				fmt.Fprint(w, `{"ID":7,"Size":55}`)
			} else {
				fmt.Fprint(w, original)
			}
		case "/api/v3/Episode/22":
			fmt.Fprint(w, `{"IDs":{"ID":22,"ParentSeries":2}}`)
		case "/api/v3/File/7/Link":
			var input struct{ EpisodeIDs []int }
			if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&input) != nil || len(input.EpisodeIDs) != 1 || input.EpisodeIDs[0] != 22 {
				t.Error("bad assignment")
			}
			writes.Add(1)
		case "/api/v3/File/7/Rescan":
			if r.Method != "POST" {
				t.Error(r.Method)
			}
			writes.Add(1)
		default:
			t.Error(r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	c := New(server.URL, "test")
	link := LocalLink{Path: "/shows/Harbor/Season 01/01.mkv", Folder: "/shows/Harbor", Relative: "Harbor/Season 01/01.mkv", Batch: "abc", Size: 100}
	rows, err := c.Review([]LocalLink{link}, nil, false)
	if err != nil || len(rows) != 2 || rows[0].Status != "different" || rows[0].Expected != "Harbor" || rows[1].Status != "unrecognized" {
		t.Fatal(rows, err)
	}
	input := Correction{ID: 7, Revision: rows[0].Revision, Action: "assign", Episode: 22, Series: 1}
	if err := c.Correct(input); err == nil {
		t.Fatal("wrong series accepted")
	}
	input.Series = 2
	if err := c.Correct(input); err != nil {
		t.Fatal(err)
	}
	input.Action = "rescan"
	if err := c.Correct(input); err != nil {
		t.Fatal(err)
	}
	changed.Store(true)
	if err := c.Correct(input); err == nil || writes.Load() != 2 {
		t.Fatal("stale correction accepted")
	}
	link.Size = 90
	rows, err = c.Review([]LocalLink{link}, nil, false)
	if err != nil || rows[0].Status != "not-found" || rows[0].ID != 0 {
		t.Fatal(rows, err)
	}
}
