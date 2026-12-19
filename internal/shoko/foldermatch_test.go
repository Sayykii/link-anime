package shoko

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCatalogAllPagesAndCache(t *testing.T) {
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Query().Get("pageSize") != "100" {
			t.Error("wrong page size")
		}
		if r.URL.Query().Get("page") == "1" {
			fmt.Fprint(w, `{"Total":101,"List":[`)
			for i := 1; i <= 100; i++ {
				if i > 1 {
					fmt.Fprint(w, ",")
				}
				fmt.Fprintf(w, `{"IDs":{"ID":%d}}`, i)
			}
			fmt.Fprint(w, "]}")
		} else {
			fmt.Fprint(w, `{"Total":101,"List":[{"IDs":{"ID":101},"Name":"Zeta","AniDB":{"AirDate":"2024-01"},"Sizes":{"Missing":{"Episodes":3}}}]}`)
		}
	}))
	defer srv.Close()
	client := New(srv.URL, "test")
	for i, refresh := range []bool{false, false, true} {
		catalog, err := client.Catalog(refresh)
		if err != nil || len(catalog) != 101 || catalog[100].Missing != 3 || catalog[100].Name != "Zeta" {
			t.Fatalf("catalog: %v, %d results", err, len(catalog))
		}
		if calls != []int{2, 2, 4}[i] {
			t.Fatalf("requests = %d", calls)
		}
	}
}

func TestFolderMatchEvidence(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"Total":2,"List":[
   {"Locations":[{"RelativePath":"Other/01.mkv"},{"RelativePath":"\\Local\\Season 1\\01.mkv"}],"SeriesIDs":[{"SeriesID":{"ID":1}}]},
   {"Locations":[{"RelativePath":"Other/02.mkv"}],"SeriesIDs":[{"SeriesID":{"ID":2}}]}
  ]}`)
	}))
	defer srv.Close()
	files, err := New(srv.URL, "test").BuildFolderMap(false)
	if err != nil || files["Local"] != 1 {
		t.Fatal(files, err)
	}
	catalog := []SeriesSummary{{ID: 1, Name: "First", Title: "Duplicate"}, {ID: 2, Name: "Other", Title: "Duplicate"}}
	paths := []string{"/shows/Local", "/movies/Local", "/shows/Other", "/shows/First", "/shows/Duplicate", "/shows/First sequel"}
	matches := MatchFolders(paths, catalog, files, map[string]int{"/movies/Local": 2})
	if matches[paths[0]].ShokoID != 1 || matches[paths[1]].ShokoID != 2 || matches[paths[3]].Source != "title" || len(matches) != 3 {
		t.Fatalf("unexpected matches: %+v", matches)
	}
}

func TestCatalogExposesAniDBIDForGuideLookup(t *testing.T) {
	var series ShokoSeries
	series.IDs.ID = 5
	series.IDs.AniDB = 42
	result := summarize(&series)
	if result.AniDB != 42 || result.ID != 5 {
		t.Fatal("mixed catalog and external ids", result)
	}
}
