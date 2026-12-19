package shoko

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestInspectionSharesCatalogEpisodesAndReleaseData(t *testing.T) {
	var files, episodes, catalog atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Errorf("unexpected write %s", r.URL)
		}
		switch r.URL.Path {
		case "/api/v3/File":
			files.Add(1)
			fmt.Fprint(w, `{"Total":1,"List":[{"ID":1,"Size":6,"Locations":[{"RelativePath":"Rain/S01/1.mkv"}],"SeriesIDs":[{"SeriesID":{"ID":7},"EpisodeIDs":[{"ID":2}]}]}]}`)
		case "/api/v3/Episode":
			episodes.Add(1)
			fmt.Fprint(w, `{"Total":1,"List":[{"IDs":{"ID":2,"ParentSeries":7}}]}`)
		case "/api/v3/Series":
			catalog.Add(1)
			fmt.Fprint(w, `{"Total":1,"List":[{"Name":"Rain","IDs":{"ID":7}}]}`)
		default:
			t.Error(r.URL)
		}
	}))
	defer srv.Close()
	c := New(srv.URL, "test")
	inspect := func(refresh bool) {
		rows, err := c.Inspection(nil, nil, refresh)
		if err != nil || len(rows) != 1 || rows[0].Status != "recognized" || rows[0].Quality.Partial {
			t.Errorf("inspection: %v %v", rows, err)
		}
	}
	var wg sync.WaitGroup
	for range 12 {
		wg.Add(1)
		go func() { defer wg.Done(); inspect(false) }()
	}
	wg.Wait()
	if episodes.Load() != 1 || files.Load() != 1 || catalog.Load() != 1 {
		t.Errorf("cold requests = files %d, episodes %d, series %d", files.Load(), episodes.Load(), catalog.Load())
	}
	if _, err := c.BuildFolderMap(true); err != nil {
		t.Fatal(err)
	}
	inspect(false)
	if episodes.Load() != 1 || files.Load() != 2 {
		t.Errorf("light refresh discarded full inspection, %d %d", episodes.Load(), files.Load())
	}
	inspect(true)
	if episodes.Load() != 2 || files.Load() != 3 || catalog.Load() != 2 {
		t.Error("refresh must verify all three upstream lists")
	}
	c.Invalidate()
	inspect(false)
	if episodes.Load() != 3 || files.Load() != 4 || catalog.Load() != 3 {
		t.Error("edits must invalidate all evidence")
	}
}

func TestVerificationDoesNotJoinOlderBrowse(t *testing.T) {
	var count atomic.Int32
	reading, release := make(chan struct{}), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if count.Add(1) == 1 {
			close(reading)
			<-release
			fmt.Fprint(w, `{"Total":1,"List":[{"Name":"Old","IDs":{"ID":1}}]}`)
			return
		}
		fmt.Fprint(w, `{"Total":1,"List":[{"Name":"Current","IDs":{"ID":2}}]}`)
	}))
	defer server.Close()
	c := New(server.URL, "test")
	defer close(release)
	go func() { _, _ = c.CatalogContext(t.Context(), false) }()
	select {
	case <-reading:
	case <-time.After(2 * time.Second):
		t.Fatal("missing initial read")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	titles, err := c.ForVerification().CatalogContext(ctx, true)
	if err != nil || len(titles) != 1 || titles[0].ID != 2 || count.Load() != 2 {
		t.Fatal(titles, err, count.Load())
	}
}

func TestCacheInvalidationDuringLoad(t *testing.T) {
	var m memo[int, string]
	ctx := context.Background()
	reading, release := make(chan struct{}), make(chan struct{})
	result := make(chan error, 1)
	go func() {
		_, err := m.get(ctx, 1, false, false, func(bool) (string, error) { close(reading); <-release; return "old", nil })
		result <- err
	}()
	<-reading
	m.invalidate()
	newValue, err := m.get(ctx, 1, false, false, func(bool) (string, error) { return "new", nil })
	close(release)
	if err != nil || newValue != "new" || <-result == nil {
		t.Error("accepted a superseded read")
	}
	if got, ok := m.previous(1); !ok || got != "new" {
		t.Fatal("replaced fresh value", got)
	}
}

func TestSyncCancellationAbortsInFlightPage(t *testing.T) {
	started := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/api/v3/Series" {
			t.Error(r.URL)
		}
		close(started)
		<-r.Context().Done()
	}))
	defer srv.Close()
	c := New(srv.URL, "test")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result := make(chan error, 1)
	go func() { _, err := c.Sync(ctx, nil); result <- err }()
	<-started
	cancel()
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Error("cancel did not stop the page")
	}
	if _, ok := c.PreviousCatalog(); ok {
		t.Fatal("partial catalog")
	}
}

// The lightweight XRef positions are hints. A rescanned file may have the
// same ID in a different location, even when the file count hasn't changed.
func TestDetailPageRechecksRevision(t *testing.T) {
	var rich atomic.Int32
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v3/Series":
			fmt.Fprint(w, `{"Total":1,"List":[{"IDs":{"ID":7},"Name":"Rain"}]}`)
		case "/api/v3/Series/7/Episode":
			fmt.Fprint(w, `{"Total":1,"List":[{"IDs":{"ID":1,"ParentSeries":7},"Size":1}]}`)
		case "/api/v3/File":
			loc := "old.mkv"
			if r.URL.Query().Get("include") != "XRefs" {
				rich.Add(1)
				loc = "new.mkv"
			}
			fmt.Fprintf(w, `{"Total":1,"List":[{"ID":11,"Size":2,"Locations":[{"RelativePath":"Rain/%s"}],"SeriesIDs":[{"SeriesID":{"ID":7},"EpisodeIDs":[{"ID":1}]}],"Release":{"Source":"BluRay"}}]}`, loc)
		default:
			t.Error(r.URL)
			w.WriteHeader(404)
		}
	}))
	defer mock.Close()
	c := New(mock.URL, "test")
	scope := &SeriesScope{ID: 7}
	rows, err := c.MatchContext(t.Context(), nil, nil, false, true, scope)
	if err != nil || len(rows) != 1 || rows[0].Path != "Rain/new.mkv" || rows[0].Quality.Source != "BluRay" || rich.Load() != 2 {
		t.Fatalf("expected a fresh complete inventory, got %+v %v %d", rows, err, rich.Load())
	}
}

func TestScopedCrossSeriesReviewKeepsOtherDuplicates(t *testing.T) {
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v3/Series":
			fmt.Fprint(w, `{"Total":2,"List":[{"IDs":{"ID":7},"Name":"Rain"},{"IDs":{"ID":8},"Name":"Snow"}]}`)
		case "/api/v3/Episode":
			fmt.Fprint(w, `{"Total":2,"List":[{"IDs":{"ID":1,"ParentSeries":7}},{"IDs":{"ID":2,"ParentSeries":8}}]}`)
		case "/api/v3/File":
			fmt.Fprint(w, `{"Total":2,"List":[
   {"ID":11,"Locations":[{"RelativePath":"Rain/a.mkv"}],"SeriesIDs":[{"SeriesID":{"ID":7},"EpisodeIDs":[{"ID":1}]},{"SeriesID":{"ID":8},"EpisodeIDs":[{"ID":2}]}],"Release":{"Version":3}},
   {"ID":12,"Locations":[{"RelativePath":"Snow/b.mkv"}],"SeriesIDs":[{"SeriesID":{"ID":8},"EpisodeIDs":[{"ID":2}]}]}]}`)
		default:
			t.Error(r.URL)
			w.WriteHeader(404)
		}
	}))
	defer mock.Close()
	c := New(mock.URL, "test")
	scope := &SeriesScope{ID: 7}
	rows, err := c.MatchContext(t.Context(), nil, nil, false, true, scope)
	if err != nil || len(rows) != 2 || len(rows[0].Duplicates) != 1 || rows[0].Duplicates[0] != "Snow/b.mkv" ||
		!scope.Includes(rows[0]) || scope.Includes(rows[1]) || rows[0].Quality.Version != 3 {
		t.Fatalf("lost peer from a shared episode: %+v %v", rows, err)
	}
}

// Proxies and service restarts can return empty JSON with HTTP 200. It is
// unsafe to replace a working shelf with an incomplete page.
func TestBadPagesDoNotReplaceLastCompleteCatalog(t *testing.T) {
	var body atomic.Value
	body.Store(`{"Total":1,"List":[{"IDs":{"ID":1},"Name":"Rain"}]}`)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, body.Load().(string)) }))
	defer srv.Close()
	c := New(srv.URL, "test")
	if _, err := c.Catalog(false); err != nil {
		t.Fatal(err)
	}
	for _, broken := range []string{
		`{}`, `null`, `{"Total":1,"List":[]}`, `{"Total":0,"List":null}`, `{"List":[]}`,
		`{"Total":2,"List":[{"IDs":{"ID":11}},{"IDs":{"ID":11}}]}`,
		`{"Total":0,"List":[{"IDs":{"ID":1}}]}`,
	} {
		body.Store(broken)
		if _, err := c.Catalog(true); err == nil {
			t.Error("accepted a partial catalog", broken)
		}
		saved, ok := c.PreviousCatalog()
		if !ok || len(saved) != 1 || saved[0].Name != "Rain" {
			t.Fatal("discarded complete catalog")
		}
	}
	body.Store(`{"Total":0,"List":[]}`)
	if current, err := c.Catalog(false); err != nil || len(current) != 0 {
		t.Fatal(current, err)
	}
}

func TestScopedInspectionReadsOnlyRelatedHardlinks(t *testing.T) {
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v3/Series":
			fmt.Fprint(w, `{"Total":2,"List":[{"IDs":{"ID":7},"Name":"Rain"},{"IDs":{"ID":8},"Name":"Snow"}]}`)
		case "/api/v3/Series/7/Episode":
			fmt.Fprint(w, `{"Total":1,"List":[{"IDs":{"ID":1,"ParentSeries":7},"Size":1}]}`)
		case "/api/v3/Episode":
			fmt.Fprint(w, `{"Total":2,"List":[{"IDs":{"ID":1,"ParentSeries":7}},{"IDs":{"ID":2,"ParentSeries":8}}]}`)
		case "/api/v3/File":
			fmt.Fprint(w, `{"Total":2,"List":[
   {"ID":11,"Size":1,"Locations":[{"RelativePath":"Other/a.mkv"}],"SeriesIDs":[{"SeriesID":{"ID":7},"EpisodeIDs":[{"ID":1}]}]},
   {"ID":12,"Size":1,"Locations":[{"RelativePath":"Snow/b.mkv"}],"SeriesIDs":[{"SeriesID":{"ID":8},"EpisodeIDs":[{"ID":2}]}]}]}`)
		default:
			t.Error(r.URL)
			w.WriteHeader(404)
		}
	}))
	defer mock.Close()
	c := New(mock.URL, "test")
	checked := map[string]int{}
	var links []LocalLink
	for _, path := range []string{"Other/a.mkv", "Rain/missing.mkv", "Chosen/loose.mkv", "Snow/b.mkv"} {
		folder, _, _ := strings.Cut(path, "/")
		links = append(links, LocalLink{Path: "/shows/" + path, Relative: path, Folder: "/shows/" + folder, Size: -1, Verify: func() (string, int64) {
			checked[path]++
			if path == "Rain/missing.mkv" {
				return "missing-link", -1
			}
			return "linked", 1
		}})
	}
	scope := &SeriesScope{ID: 7, Paths: []string{"/shows/Rain", "/shows/Snow", "/shows/Chosen"}}
	overrides := map[string]int{"/shows/Chosen": 7}
	rows, err := c.MatchContext(t.Context(), links, overrides, false, true, scope)
	if err != nil || len(rows) != 3 || rows[0].LinkStatus != "linked" || rows[1].Status != "missing-local" || rows[2].ExpectedID != 7 {
		t.Fatal(rows, err)
	}
	if len(checked) != 3 || checked["Snow/b.mkv"] != 0 {
		t.Fatal("unrelated link read", checked)
	}
	rows, err = c.MatchContext(t.Context(), links, overrides, true, true, nil)
	if err != nil || len(rows) != 4 || checked["Snow/b.mkv"] != 1 || checked["Other/a.mkv"] != 2 {
		t.Fatal("global check skipped files", checked, err)
	}
	// A manual match that disagrees with Shoko can involve another series.
	// Verify all its peers before deciding whether duplicates were reviewed.
	checked = map[string]int{}
	overrides["/shows/Other"] = 8
	rows, err = c.MatchContext(t.Context(), links, overrides, false, true, &SeriesScope{ID: 8})
	if err != nil || len(rows) != 4 || checked["Snow/b.mkv"] == 0 || checked["Rain/missing.mkv"] == 0 {
		t.Fatal("mixed-series evidence dropped", checked, rows, err)
	}
}
