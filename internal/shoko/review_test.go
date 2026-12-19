package shoko

import (
	"context"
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
		if r.URL.Path != "/api/v3/Episode" || q.Get("type") != "Episode" || q.Get("includeDataFrom") != "AniDB,TMDB" {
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
		case "/api/v3/Episode":
			fmt.Fprint(w, `{"Total":1,"List":[{"IDs":{"ID":20,"ParentSeries":1},"AniDB":{"EpisodeNumber":1,"Type":"Episode"}}]}`)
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
	if err != nil || rows[0].Status != "size-mismatch" || rows[0].ID != 0 {
		t.Fatal(rows, err)
	}
}

func TestVerifyEpisodeIndexAndDuplicates(t *testing.T) {
	var incomplete bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.Method != "GET" || r.URL.Path != "/api/v3/Episode" || q.Get("includeMissing") != "False" || q.Get("includeDataFrom") != "AniDB" {
			t.Error("wrong request", r.URL)
		}
		if q.Get("page") == "1" {
			fmt.Fprint(w, `{"Total":2,"List":[{"IDs":{"ID":1,"ParentSeries":2}}]}`)
			return
		}
		if incomplete {
			fmt.Fprint(w, `{"Total":2,"List":[]}`)
			return
		}
		fmt.Fprint(w, `{"Total":2,"List":[{"IDs":{"ID":2,"ParentSeries":2},"AniDB":{"EpisodeNumber":43,"Type":"Episode","Title":"Start"}}]}`)
	}))
	defer srv.Close()
	c := New(srv.URL, "test")
	rows := []FileReview{
		{Path: "S02E01.mkv", Status: "recognized", Matches: []Reference{{Series: 2, Episode: 2}}},
		{Path: "alternate.mkv", Status: "recognized", Matches: []Reference{{Series: 2, Episode: 2}, {Series: 2, Episode: 1}}},
		{Path: "ignored.mkv", Status: "ignored", Matches: []Reference{{Series: 2, Episode: 2}}},
		{Path: "other.mkv", Status: "recognized", Matches: []Reference{{Series: 3, Episode: 1}}},
		{Path: "missing.mkv", Status: "recognized", Matches: []Reference{{Series: 2, Episode: 3}}},
	}
	if err := c.verifyMatches(readOptions{ctx: context.Background(), refresh: true}, rows); err != nil {
		t.Fatal(err)
	}
	if !rows[0].NeedsReview() || rows[0].Status != "recognized" || len(rows[0].Duplicates) != 1 || rows[0].Duplicates[0] != rows[1].Path || *rows[0].Matches[0].Number != 43 || rows[0].Matches[0].Title != "Start" {
		t.Fatal(rows)
	}
	if rows[2].NeedsReview() || rows[3].Status != "unverified" || rows[4].Status != "unverified" {
		t.Fatal(rows)
	}
	incomplete = true
	if err := c.verifyMatches(readOptions{ctx: context.Background(), refresh: true}, rows); err == nil {
		t.Fatal("accepted incomplete page")
	}
}

func TestReviewIncludesExternalDuplicateButSkipsUnrelatedFiles(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v3/File":
			fmt.Fprint(w, `{"Total":3,"List":[
                {"ID":1,"Size":12,"Locations":[{"RelativePath":"Blue/A.mkv"}],"SeriesIDs":[{"SeriesID":{"ID":1},"EpisodeIDs":[{"ID":10}]}]},
                {"ID":2,"Size":15,"Locations":[{"RelativePath":"Other/B.mkv"}],"SeriesIDs":[{"SeriesID":{"ID":1},"EpisodeIDs":[{"ID":10}]}]},
                {"ID":3,"Size":20,"Locations":[{"RelativePath":"Other/C.mkv"}],"SeriesIDs":[{"SeriesID":{"ID":1},"EpisodeIDs":[{"ID":11}]}]}
            ]}`)
		case "/api/v3/Episode":
			fmt.Fprint(w, `{"Total":2,"List":[{"IDs":{"ID":10,"ParentSeries":1}},{"IDs":{"ID":11,"ParentSeries":1}}]}`)
		case "/api/v3/Series":
			fmt.Fprint(w, `{"Total":1,"List":[{"IDs":{"ID":1},"Name":"Blue"}]}`)
		default:
			t.Error(r.URL)
		}
	}))
	defer srv.Close()
	link := LocalLink{Path: "/shows/Blue/A.mkv", Relative: "Blue/A.mkv", Batch: "abc", Size: 12}
	rows, err := New(srv.URL, "test").Review([]LocalLink{link}, nil, true)
	if err != nil || len(rows) != 2 || len(rows[0].Duplicates) != 1 || rows[0].Duplicates[0] != "Other/B.mkv" || rows[1].ID != 2 {
		t.Fatal(rows, err)
	}
}
