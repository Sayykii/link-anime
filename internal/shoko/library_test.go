package shoko

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func TestSeriesMetadataAndExtras(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Errorf("unexpected write: %s", r.URL)
		}
		switch r.URL.Path {
		case "/api/v3/Series/7":
			if r.URL.Query().Get("includeDataFrom") != "AniDB,TMDB" {
				t.Error("missing title or genre source")
			}
			fmt.Fprint(w, `{"IDs":{"ID":7},"Name":"Rain","AniDB":{"Titles":[
				{"Name":"Rain","Language":"en"},{"Name":"雨","Language":"ja"},{"Name":"Ame","Language":"x-jat"},{"Name":"Ame","Language":"x-jat"}
			]},"TMDB":{"Shows":[{"Genres":["Drama"]}]}}`)
		case "/api/v3/WebUI/Series/7":
			fmt.Fprint(w, `{"Studios":[{"Name":"Studio North"}],"FirstAirSeason":"Winter 2025","SourceMaterial":"Manga"}`)
		case "/api/v3/Series/7/AniDB/Related", "/api/v3/Series/8/AniDB/Related":
			fmt.Fprint(w, `[{"ID":17,"ShokoID":2,"Relation":"Sequel","Title":"Sun","Poster":{"UID":"a"}},{"ID":18,"Relation":"Prequel","Title":"Cloud"}]`)
		case "/api/v3/WebUI/Series/8":
			w.WriteHeader(503)
		default:
			t.Error(r.URL)
		}
	}))
	defer srv.Close()
	client := New(srv.URL, "test")
	series, err := client.GetSeriesDetails(7)
	if err != nil || series.TMDB == nil || len(series.TMDB.Shows) != 1 || !slices.Equal(series.TMDB.Shows[0].Genres, []string{"Drama"}) ||
		!slices.Equal(summarize(series).Aliases, []string{"雨", "Ame"}) {
		t.Fatal(series, err)
	}
	extras := client.Extras(7)
	if len(extras.Unavailable) != 0 || !slices.Equal(extras.Studios, []string{"Studio North"}) || extras.FirstAirSeason != "Winter 2025" ||
		extras.SourceMaterial != "Manga" || len(extras.Related) != 2 || extras.Related[0].ShokoID == nil || *extras.Related[0].ShokoID != 2 ||
		extras.Related[1].ShokoID != nil || extras.Related[0].Poster.UID != "a" {
		t.Fatal(extras)
	}
	partial := client.Extras(8)
	if len(partial.Related) != 2 || len(partial.Unavailable) != 1 || partial.Studios == nil {
		t.Fatal(partial)
	}
}

func TestSeriesEpisodePaginationAndSpecials(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.Method != "GET" || q.Get("includeDataFrom") != "AniDB,TMDB" || q.Get("pageSize") != "500" {
			t.Error("unexpected request", r.URL)
		}
		if q.Get("type") == "Episode" && q.Get("includeMissing") == "false" && q.Get("includeUnaired") == "false" {
			fmt.Fprint(w, `{"Total":0,"List":[]}`)
			return
		}
		if q.Has("type") || q.Get("includeMissing") != "true" || q.Get("includeUnaired") != "true" {
			t.Error("filtered out episodes", r.URL)
		}
		switch {
		case r.URL.Path == "/api/v3/Series/8/Episode":
			fmt.Fprint(w, `{"Total":1,"List":[]}`)
		case q.Get("page") == "1":
			fmt.Fprint(w, `{"Total":2,"List":[{"IDs":{"ID":1},"AniDB":{"EpisodeNumber":21,"Type":"Episode"},"TMDB":{"Episodes":[{"SeasonNumber":2,"EpisodeNumber":1,"ShowID":5}]}}]}`)
		case q.Get("page") == "2":
			fmt.Fprint(w, `{"Total":2,"List":[{"IDs":{"ID":2},"AniDB":{"EpisodeNumber":1,"Type":"Special"}}]}`)
		default:
			t.Error(r.URL)
		}
	}))
	defer srv.Close()
	client := New(srv.URL, "key")
	all, err := client.SeriesEpisodes(7, true, true)
	if err != nil || len(all) != 2 || all[1].AniDB.Type != "Special" || all[0].AniDB.Number != 21 || !all[0].TMDB.confirmsSeason(2) {
		t.Fatal(all, err)
	}
	if regular, err := client.GetSeriesEpisodes(7, false); err != nil || regular == nil || len(regular) > 0 {
		t.Fatal(regular, err)
	}
	if _, err := client.SeriesEpisodes(8, true, true); err == nil {
		t.Fatal("incomplete page accepted")
	}
}

func TestSeasonEvidenceDoesNotMergeSequels(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v3/File":
			fmt.Fprint(w, `{"Total":3,"List":[
				{"ID":1,"Size":1,"Locations":[{"RelativePath":"Anime/Harbor/S01/1.mkv"}],"SeriesIDs":[{"SeriesID":{"ID":1},"EpisodeIDs":[{"ID":10}]}]},
				{"ID":2,"Size":2,"Locations":[{"RelativePath":"Anime/Harbor/Season 2/1.mkv"}],"SeriesIDs":[{"SeriesID":{"ID":2},"EpisodeIDs":[{"ID":20}]}]},
				{"ID":3,"Size":3,"Locations":[{"RelativePath":"Anime/Harbor/Specials/1.mkv"}],"SeriesIDs":[{"SeriesID":{"ID":2},"EpisodeIDs":[{"ID":21}]}]}
			]}`)
		case "/api/v3/Series":
			fmt.Fprint(w, `{"Total":2,"List":[{"IDs":{"ID":1},"Name":"Harbor"},{"IDs":{"ID":2},"Name":"Sequel"}]}`)
		case "/api/v3/Episode":
			fmt.Fprint(w, `{"Total":3,"List":[{"IDs":{"ID":10,"ParentSeries":1}},{"IDs":{"ID":20,"ParentSeries":2},"AniDB":{"EpisodeNumber":23}},{"IDs":{"ID":21,"ParentSeries":2}}]}`)
		default:
			t.Error(r.URL)
		}
	}))
	defer srv.Close()
	c := New(srv.URL, "key")
	folders, err := c.BuildFolderMap(false)
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := c.Catalog(false)
	if err != nil {
		t.Fatal(err)
	}
	const show = "/media/Harbor"
	const season = show + "/Season 2"
	paths := []string{show, show + "/S01", season, show + "/Specials"}
	matches := MatchFolders(paths, catalog, folders, nil)
	if len(matches) != 3 || matches[show].ShokoID != 0 || matches[paths[1]].ShokoID != 1 || matches[season].ShokoID != 2 || matches[paths[3]].ShokoID != 2 {
		t.Fatal(matches)
	}
	n := 1
	links := []LocalLink{{Folder: show, Path: season + "/1.mkv", Relative: "Harbor/Season 2/1.mkv", Size: 2, FilenameSeason: &n}}
	for _, tc := range []struct {
		manual    map[string]int
		status    string
		confirmed bool
	}{
		{nil, "recognized", false},
		{map[string]int{show: 1}, "different", false},
		{map[string]int{show: 1, season: 2}, "recognized", true},
		{map[string]int{show: 1, season: 0}, "recognized", false},
	} {
		got, err := c.Inspection(links, tc.manual, false)
		if err != nil || len(got) != 3 || got[0].Status != tc.status || got[0].SeasonConfirmed != tc.confirmed {
			t.Fatal(tc, got, err)
		}
	}
	matches = MatchFolders(paths, catalog, folders, map[string]int{show: 1, season: 2})
	if len(matches) != 2 || matches[show].ShokoID != 1 || matches[season].ShokoID != 2 {
		t.Fatal(matches)
	}
}

func TestVerifySeasonDisagreement(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("includeDataFrom") != "AniDB,TMDB" {
			t.Error(r.URL)
		}
		fmt.Fprint(w, `{"Total":2,"List":[
			{"IDs":{"ID":100,"ParentSeries":1},"TMDB":{"Episodes":[{"SeasonNumber":2,"EpisodeNumber":1},{"SeasonNumber":3,"EpisodeNumber":3,"IsHidden":true}]}},
			{"IDs":{"ID":101,"ParentSeries":1},"TMDB":{"Episodes":[{"SeasonNumber":2,"EpisodeNumber":2},{"SeasonNumber":3,"EpisodeNumber":1}]}}
		]}`)
	}))
	defer srv.Close()
	n := 1
	rows := []FileReview{
		{Status: "recognized", Path: "/A/S02/01.mkv", FilenameSeason: &n, Matches: []Reference{{Series: 1, Episode: 100}}},
		{Status: "recognized", Path: "/A/S02/02.mkv", FilenameSeason: &n, Matches: []Reference{{Series: 1, Episode: 101}}},
		{Status: "recognized", Path: "/A/S02/03.mkv", FilenameSeason: &n, SeasonConfirmed: true, Matches: []Reference{{Series: 1, Episode: 102}}},
	}
	if err := New(srv.URL, "key").verifyMatches(readOptions{ctx: context.Background(), refresh: true}, rows); err != nil || !rows[0].SeasonConfirmed || rows[1].SeasonConfirmed || rows[2].SeasonConfirmed {
		t.Fatal(rows, err)
	}
}
