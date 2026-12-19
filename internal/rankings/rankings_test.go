package rankings

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Simulate the public services at the HTTP boundary. Use overlapping group
// names, a redacted torrent and a shared pack so a name-only join fails.
func fixture(t *testing.T, dir string, broken *atomic.Bool) *Manager {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/ids":
			fmt.Fprint(w, `[{"anidb_id":44,"anilist_id":9},{"anidb_id":45,"anilist_id":12},{"anidb_id":45,"anilist_id":13},{"anidb_id":11}]`)
		case r.URL.Path == "/sea":
			q := r.URL.Query()
			if q.Get("expand") != "trs" || q.Get("sort") != "alID" || q.Has("filter") || !strings.Contains(q.Get("fields"), "expand.trs.infoHash") {
				t.Error("wrong public index request", q)
			}
			if q.Get("page") == "1" {
				fmt.Fprintf(w, `{"page":1,"totalPages":2,"totalItems":2,"items":[{"alID":9,"theoreticalBest":"","incomplete":false,"expand":{"trs":[
     {"tracker":"Nyaa","releaseGroup":"Orchid","url":"https://nyaa.si/view/123","infoHash":%q,"isBest":true,"dualAudio":true,"tags":["HDR"]},
     {"tracker":"Nyaa","releaseGroup":"Poppy","url":"https://elsewhere.invalid/view/987","infoHash":%q,"isBest":false},
     {"tracker":"AB","releaseGroup":"Private","infoHash":%q,"isBest":true},
     {"tracker":"Nyaa","releaseGroup":"Bad","infoHash":"bad","isBest":true}
    ]}}]}`, strings.Repeat("A", 40), strings.Repeat("b", 40), strings.Repeat("c", 40))
			} else if broken.Load() {
				fmt.Fprint(w, `{"page":2,"totalPages":2,"totalItems":2,"items":[]}`)
			} else {
				fmt.Fprintf(w, `{"page":2,"totalPages":2,"totalItems":2,"items":[{"alID":16,"theoreticalBest":"Unmuxed","incomplete":true,"expand":{"trs":[{"tracker":"Nyaa","releaseGroup":"Poppy","url":"https://elsewhere.invalid/view/987","infoHash":%q,"isBest":false}]}}]}`, strings.Repeat("b", 40))
			}
		case strings.HasPrefix(r.URL.Path, "/cf/"):
			var tier int
			kind := "BD"
			if strings.Contains(r.URL.Path, "-web-") {
				kind = "Web"
			}
			if _, err := fmt.Sscanf(filepath.Base(r.URL.Path), "anime-"+strings.ToLower(kind)+"-tier-%d.json", &tier); err != nil {
				t.Error(r.URL.Path)
			}
			if broken.Load() && tier == 3 {
				w.WriteHeader(503)
				return
			}
			group := fmt.Sprintf("%s-%d", kind, tier)
			if kind == "BD" && tier == 2 || kind == "Web" && tier == 1 {
				group = "Orchid"
			}
			fmt.Fprintf(w, `{"name":"Anime %s Tier %02d","specifications":[
     {"name":"WEB","implementation":"SourceSpecification"},
     {"name":"Ignore","negate":true,"implementation":"ReleaseTitleSpecification"},
     {"name":%q,"implementation":"ReleaseTitleSpecification","fields":{"value":"never evaluate upstream expressions"}}
   ]}`, kind, tier, group)
		default:
			t.Error(r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	m := New(dir)
	m.feeds = feeds{tiers: srv.URL + "/cf/", sea: srv.URL + "/sea", ids: srv.URL + "/ids", client: srv.Client()}
	return m
}

func TestPublishedMetadataOnlyAndExactHashEvidence(t *testing.T) {
	dir := t.TempDir()
	var broken atomic.Bool
	m := fixture(t, dir, &broken)
	m.sync(t.Context(), true)
	a, b, c := strings.Repeat("a", 40), strings.Repeat("B", 40), strings.Repeat("c", 40)
	data := m.Lookup(44, []string{a, b, c, "bad"})
	if data.Tiers.Labels["orchid"] != "Orchid" || data.Tiers.BD["orchid"] != 2 || data.Tiers.Web["orchid"] != 1 || data.Tiers.Web["web-6"] != 6 || data.Tiers.BD["bd-8"] != 8 || len(data.Tiers.Web) != 6 {
		t.Fatalf("incorrect source-specific tiers: %+v", data.Tiers)
	}
	if data.AniList != 9 || data.Series == nil || len(data.Series.Picks) != 2 || data.Series.Unmuxed {
		t.Fatalf("title mapping: %+v", data.Series)
	}
	hits := data.Matches[a]
	if len(hits) != 1 || hits[0].Nyaa != 123 || !hits[0].Best || !hits[0].Dual || hits[0].Group != "Orchid" || hits[0].Tags[0] != "HDR" || len(data.Matches) != 2 {
		t.Fatalf("invalid exact matches: %+v", data.Matches)
	}
	pack := data.Matches[strings.ToLower(b)]
	if len(pack) != 2 || pack[0].Nyaa != 0 || pack[1].Nyaa != 0 || pack[0].Best || pack[1].Best {
		t.Fatalf("shared pack lost: %+v", pack)
	}
	if lookup := m.Lookup(45, nil); lookup.AniList != 0 || len(lookup.Matches) != 0 || lookup.Series != nil {
		t.Fatal("guessed an ambiguous mapping or sent unrelated matches")
	}
	if data.Sources["seadex"].Updated <= 0 || data.Sources["trash"].Failed {
		t.Fatal(data.Sources)
	}
}

func TestIncompleteUpdatePreservesLastGoodDataAcrossRestarts(t *testing.T) {
	dir := t.TempDir()
	var broken atomic.Bool
	m := fixture(t, dir, &broken)
	m.sync(t.Context(), true)
	broken.Store(true)
	m.sync(t.Context(), false)
	if m.Lookup(44, nil).Sources["seadex"].Failed {
		t.Fatal("fetched fresh data again")
	}
	m.sync(t.Context(), true)
	data := m.Lookup(44, nil)
	if !data.Sources["seadex"].Failed || !data.Sources["trash"].Failed || data.Sources["mapping"].Failed || data.Series == nil || data.Tiers.Web["orchid"] != 1 {
		t.Fatalf("expected partial failure and cached data: %+v", data)
	}
	again := New(dir).Lookup(44, []string{strings.Repeat("b", 40)})
	if again.Series == nil || len(again.Series.Picks) != 2 || len(again.Matches[strings.Repeat("b", 40)]) != 2 || again.Tiers.BD["orchid"] != 2 {
		t.Fatal("incomplete refresh replaced persisted data")
	}
}

func TestBackgroundRefreshStopsOnCancellation(t *testing.T) {
	var broken atomic.Bool
	m := fixture(t, t.TempDir(), &broken)
	stop := m.Start()
	deadline := time.After(4 * time.Second)
	for m.Lookup(44, nil).Series == nil {
		select {
		case <-deadline:
			stop()
			t.Fatal("no refresh on startup")
		case <-time.After(10 * time.Millisecond):
		}
	}
	stop()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	m.sync(ctx, true)
	if m.Lookup(44, nil).Series == nil {
		t.Fatal("canceled refresh cleared cache")
	}
}

func TestLiveSources(t *testing.T) {
	if os.Getenv("LA_TEST_PUBLIC_GUIDES") != "1" {
		t.Skip("opt in to public metadata checks")
	}
	m := New(t.TempDir())
	m.sync(t.Context(), true)
	got := m.Lookup(23, nil)
	for key, source := range got.Sources {
		if source.Failed || !source.Available {
			t.Fatalf("source %s unavailable: %+v", key, source)
		}
	}
	if len(got.Tiers.Web) < 20 || len(got.Tiers.BD) < 50 || got.AniList == 0 || got.Series == nil || len(got.Series.Picks) == 0 {
		t.Fatalf("no coverage for AniDB 23, AniList %d, sources %+v", got.AniList, got.Sources)
	}
	for _, p := range got.Series.Picks {
		if len(m.Lookup(0, []string{p.Hash}).Matches[p.Hash]) == 0 {
			t.Fatal("public hash not searchable")
		}
	}
	t.Logf("real metadata: %d BD, %d WEB groups; AniDB 23 mapped to AniList %d and %d public releases", len(got.Tiers.BD), len(got.Tiers.Web), got.AniList, len(got.Series.Picks))
}

func TestManualRefreshCoalescesAndPreservesPreviousGuide(t *testing.T) {
	var broken atomic.Bool
	m := fixture(t, t.TempDir(), &broken)
	stop := m.Start()
	defer stop()
	idle := func() Guides {
		t.Helper()
		deadline := time.After(4 * time.Second)
		for {
			if data := m.Lookup(44, nil); !data.Refreshing {
				return data
			}
			select {
			case <-deadline:
				t.Fatal("guide update did not finish")
			case <-time.After(10 * time.Millisecond):
			}
		}
	}
	if data := idle(); data.Series == nil || data.Sources["trash"].Failed {
		t.Fatal(data.Sources)
	}
	broken.Store(true)
	if !m.RequestRefresh() || m.RequestRefresh() {
		t.Fatal("expected exactly one refresh")
	}
	if data := idle(); !data.Sources["seadex"].Failed || data.Series == nil || !data.Sources["trash"].Failed || data.Tiers.Web["orchid"] != 1 || data.Sources["mapping"].Failed {
		t.Fatalf("manual update lost previous data or missed a failure: %+v", data.Sources)
	}
	if m.RequestRefresh() {
		t.Fatal("repeated refresh accepted within one minute")
	}
}
