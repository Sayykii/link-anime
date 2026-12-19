package rss

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"link-anime/internal/database"
	"link-anime/internal/models"
	"link-anime/internal/qbit"
	"link-anime/internal/scanner"
)

func fixture(t *testing.T, client *qbit.Client) (*Poller, models.RSSRule) {
	t.Helper()
	root := t.TempDir()
	if err := database.Init(root); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(database.Close)
	p := NewPoller(nil, func() *qbit.Client { return client }, 0)
	p.MediaDir = func() string { return root }
	p.Category = func() string { return "anime" }
	r := models.RSSRule{Name: "Weekly", Enabled: true, MediaType: "series", Query: "Harbor", ShowName: "Harbor", Season: 1, MinSeeders: 2, Approval: true, AutoLink: true}
	if err := CreateRule(&r); err != nil {
		t.Fatal(err)
	}
	return p, r
}
func release(group, quality string, n, seeders int) models.NyaaResult {
	return models.NyaaResult{Title: fmt.Sprintf("[%s] Harbor - %02d [%s].mkv", group, n, quality), Seeders: seeders, Magnet: "https://nyaa.si/download/1234.torrent"}
}

func TestRecoveryHoldPreventsAutomaticLinking(t *testing.T) {
	p, rule := fixture(t, nil)
	_, err := database.DB.Exec(`INSERT INTO rss_matches(rule_id,title,hash,info_hash,status,episode_key)
		VALUES(?, 'Harbor - 01.mkv','match','transfer','downloading',?)`, rule.ID, episodeKey(rule, "Harbor - 01.mkv", 1))
	if err != nil {
		t.Fatal(err)
	}
	links := 0
	p.Link = func(models.RSSRule, string) error { links++; return nil }
	done := []models.TorrentStatus{{Hash: "transfer", Name: "Harbor - 01.mkv", State: "uploading", Progress: 1}}
	if err := database.SetSetting("recovery_hold", "1"); err != nil {
		t.Fatal(err)
	}
	if p.applyFeed(rule, []models.NyaaResult{release("New", "1080p", 2, 5)}, nil) {
		t.Fatal("continued a feed poll while recovery paused RSS")
	}
	p.Reconcile(done)
	rows, err := ListMatches(rule.ID, 0)
	if err != nil || len(rows) != 1 || rows[0].Status != "downloading" || links != 0 {
		t.Fatal("automatic processing while paused", rows, err)
	}
	if err := database.SetSetting("recovery_hold", "0"); err != nil {
		t.Fatal(err)
	}
	p.Reconcile(done)
	p.Reconcile(done)
	if links != 1 {
		t.Fatalf("want exactly one link after resume, got %d", links)
	}
}

func TestPreferences(t *testing.T) {
	p, r := fixture(t, nil)
	r.Groups = "Alpha, Beta"
	r.Resolution = "1080p, 720p"
	r.Approval = false
	if err := UpdateRule(&r); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(p.MediaDir(), "Harbor", "Season 01")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Harbor S01E10.mkv"), []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	candidates := []models.NyaaResult{
		release("Beta", "1080p", 1, 100), release("Alpha", "720p", 1, 80), release("Alpha", "1080p", 1, 4),
		release("Alpha", "1080p", 10, 8), release("NoMatch", "1080p", 2, 3), release("Alpha", "1080p", 3, 1),
		release("Alpha", "480p", 4, 10),
	}
	plan, err := p.Preview(r, candidates)
	if err != nil || len(plan) != 7 || plan[0].Action != "queue" || plan[0].Title != candidates[2].Title {
		t.Fatal(plan, err)
	}
	for _, d := range plan[1:] {
		if d.Action != "skip" || d.Reason == "" {
			t.Fatal(d)
		}
	}
	if rows, _ := ListMatches(0, 0); len(rows) != 0 {
		t.Fatal("preview mutated matches")
	}
	for i := 0; i < 2; i++ {
		if err := p.process(r, candidates); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := ListMatches(0, 0)
	if err != nil || len(rows) != 1 || rows[0].Status != "pending" {
		t.Fatal(rows, err)
	}
}

func TestApproveRetryAndRenamedCompletion(t *testing.T) {
	var adds atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			w.WriteHeader(204)
		case "/api/v2/torrents/info":
			fmt.Fprint(w, "[]")
		case "/api/v2/torrents/add":
			if r.FormValue("category") != "anime" {
				t.Error("wrong category")
			}
			if adds.Add(1) == 1 {
				fmt.Fprint(w, "Fails.")
			} else {
				w.WriteHeader(202)
				fmt.Fprint(w, `{"pending_count":1}`)
			}
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
		}
	}))
	defer server.Close()
	client := qbit.New(server.URL, "", "")
	p, r := fixture(t, client)
	item := release("Alpha", "1080p", 7, 20)
	item.InfoHash = strings.Repeat("a", 40)
	if err := p.process(r, []models.NyaaResult{item}); err != nil || adds.Load() != 0 {
		t.Fatal("approval bypassed", err)
	}
	state := func(want string) models.RSSMatch {
		t.Helper()
		rows, err := ListMatches(r.ID, 0)
		if err != nil || len(rows) != 1 || rows[0].Status != want {
			t.Fatal(rows, want, err)
		}
		return rows[0]
	}
	m := state("pending")
	if err := p.Act(m.ID, "pending", "approve"); err != nil {
		t.Fatal(err)
	}
	state("failed")
	events, err := database.Events(0, true, "rss", 20)
	if err != nil || len(events) != 1 || events[0].MatchID != m.ID || events[0].MatchStatus != "failed" {
		t.Fatal(events, err)
	}
	if err := p.Act(m.ID, "pending", "approve"); err == nil {
		t.Fatal("accepted stale approval")
	}
	if err := p.Act(m.ID, "failed", "retry"); err != nil {
		t.Fatal(err)
	}
	state("queued")
	renamed := []models.TorrentStatus{{Hash: item.InfoHash, Name: "Renamed.mkv"}}
	AttachTitles(renamed)
	if renamed[0].ReleaseTitle != item.Title {
		t.Fatal("lost RSS title", renamed)
	}
	if adds.Load() != 2 {
		t.Fatal("wrong submission count")
	}
	if err := p.process(r, []models.NyaaResult{release("Other", "720p", 7, 8)}); err != nil {
		t.Fatal(err)
	}
	state("queued")
	completed := models.TorrentStatus{Progress: 1, State: "stalledUP", Name: item.Title, ContentPath: "/complete/actual.mkv", Hash: strings.Repeat("f", 40)}
	p.Reconcile([]models.TorrentStatus{completed})
	state("queued")
	completed.Hash = item.InfoHash
	completed.Name = "Renamed"
	completed.State = "checkingUP"
	p.Reconcile([]models.TorrentStatus{completed})
	state("downloading")
	// A fresh poller has no in-memory download history.
	p = NewPoller(nil, func() *qbit.Client { return client }, 0)
	calls := 0
	p.Link = func(rule models.RSSRule, source string) error {
		calls++
		if source != "actual.mkv" || rule.ID != r.ID {
			t.Fatal(source, rule.ID)
		}
		if calls == 1 {
			return errors.New("destination conflict")
		}
		return nil
	}
	completed.State = "stalledUP"
	p.Reconcile([]models.TorrentStatus{completed})
	state("link_failed")
	p.Reconcile([]models.TorrentStatus{completed})
	if calls != 1 {
		t.Fatal("silent link retry")
	}
	if err := p.finish(state("link_failed"), r, completed, true); err != nil {
		t.Fatal(err)
	}
	p.Reconcile([]models.TorrentStatus{completed})
	state("linked")
	alerts, err := database.Events(0, true, "rss", 20)
	if err != nil || len(alerts) != 0 || calls != 2 {
		t.Fatal(alerts, err, calls)
	}
}
func TestEpisodeNumbers(t *testing.T) {
	for title, want := range map[string]int{"Title S01E01.mkv": 1, "Title - 05v2 [1080p]": 5, "Title 2024": 0, "Title - 01-12": 0, "02.mkv": 2, "[Group] Something S01E123.mkv": 123, "Title E0001": 1} {
		if got := EpisodeNumber(title); got != want {
			t.Errorf("%s = %d, want %d", title, got, want)
		}
	}
}

func TestReviewAndDismiss(t *testing.T) {
	p, r := fixture(t, nil)
	r.Approval = false
	if err := UpdateRule(&r); err != nil {
		t.Fatal(err)
	}
	item := release("Alpha", "1080p", 1, 5)
	item.Title = "Harbor - 01-12 [1080p]"
	plan, err := p.Preview(r, []models.NyaaResult{item})
	if err != nil || len(plan) != 1 || plan[0].Action != "review" {
		t.Fatal(plan, err)
	}
	if err := p.process(r, []models.NyaaResult{item}); err != nil {
		t.Fatal(err)
	}
	rows, err := ListMatches(r.ID, 1)
	if err != nil || len(rows) != 1 {
		t.Fatal(rows, err)
	}
	if err := p.Act(rows[0].ID, "pending", "dismiss"); err != nil {
		t.Fatal(err)
	}
	if err := p.process(r, []models.NyaaResult{item}); err != nil {
		t.Fatal(err)
	}
	if rows, err := ListMatches(r.ID, 0); err != nil || len(rows) != 1 || rows[0].Status != "dismissed" {
		t.Fatal(rows, err)
	}
	if err := ClearMatches(r.ID); err != nil {
		t.Fatal(err)
	}
	if err := p.process(r, []models.NyaaResult{item}); err != nil {
		t.Fatal(err)
	}
	if err := DeleteRule(r.ID); err != nil {
		t.Fatal(err)
	}
	if events, err := database.Events(0, true, "rss", 20); err != nil || len(events) != 0 {
		t.Fatal(events, err)
	}
}

func TestNoReplayingHistoricalSubmissions(t *testing.T) {
	dir := t.TempDir()
	if err := database.Init(dir); err != nil {
		t.Fatal(err)
	}
	r := models.RSSRule{Enabled: true, AutoLink: true}
	if err := CreateRule(&r); err != nil {
		t.Fatal(err)
	}
	if _, err := database.DB.Exec("INSERT INTO rss_matches(rule_id,title,torrent_name,status,hash) VALUES(?,?,?,'downloaded','old')", r.ID, "A", "A"); err != nil {
		t.Fatal(err)
	}
	database.Close()
	if err := database.Init(dir); err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	p := NewPoller(nil, nil, 0)
	p.Link = func(models.RSSRule, string) error { t.Fatal("replayed earlier release"); return nil }
	p.Reconcile([]models.TorrentStatus{{Hash: strings.Repeat("a", 40), Name: "A", Progress: 1, State: "uploading"}})
	if rows, err := ListMatches(r.ID, 0); err != nil || len(rows) != 1 || rows[0].Status != "legacy" {
		t.Fatal(rows, err)
	}
}

func TestUnavailableRootIsNotAnEmptySeason(t *testing.T) {
	for _, kind := range []string{"series", "movie"} {
		t.Run(kind, func(t *testing.T) {
			var adds atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/api/v2/auth/login":
					w.WriteHeader(204)
				case "/api/v2/torrents/info":
					fmt.Fprint(w, "[]")
				case "/api/v2/torrents/add":
					adds.Add(1)
					fmt.Fprint(w, "Ok.")
				}
			}))
			defer server.Close()
			p, rule := fixture(t, qbit.New(server.URL, "", ""))
			rule.MediaType = kind
			if err := UpdateRule(&rule); err != nil {
				t.Fatal(err)
			}
			root := t.TempDir()
			p.MediaDir = func() string { return root }
			p.MoviesDir = p.MediaDir
			pick := release("A", "1080p", 8, 24)
			if kind == "movie" {
				pick.Title = "[A] Harbor (2025) [1080p].mkv"
			}
			if err := p.process(rule, []models.NyaaResult{pick}); err != nil {
				t.Fatal(err)
			}
			rows, err := ListMatches(rule.ID, 0)
			if err != nil || len(rows) != 1 {
				t.Fatal(rows, err)
			}

			root = filepath.Join(root, "unmounted")
			if err := p.Act(rows[0].ID, "pending", "approve"); err == nil {
				t.Error("approved a download with an offline library")
			}
			rule.Approval = false
			if err := UpdateRule(&rule); err != nil {
				t.Fatal(err)
			}
			if err := ClearMatches(rule.ID); err != nil {
				t.Fatal(err)
			}
			p.applyFeed(rule, []models.NyaaResult{pick}, nil)
			if rows, err := ListMatches(rule.ID, 0); err != nil || len(rows) > 0 || adds.Load() != 0 {
				t.Fatalf("feed recorded a missing episode or submitted it while offline: %+v, adds %d, err %v", rows, adds.Load(), err)
			}
			if events, err := database.Events(0, true, "rss", 10); err != nil || len(events) != 1 {
				t.Fatalf("missing actionable feed error: %+v %v", events, err)
			}
			if err := os.Mkdir(root, 0755); err != nil {
				t.Fatal(err)
			}
			p.applyFeed(rule, []models.NyaaResult{pick}, nil)
			if adds.Load() != 1 {
				t.Fatal("did not recover with a healthy root and new season")
			}
		})
	}
}

func TestAutomaticDownloadWaitsForDuplicateCheck(t *testing.T) {
	var adds atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			w.WriteHeader(204)
		case "/api/v2/torrents/info":
			w.WriteHeader(http.StatusBadGateway)
		case "/api/v2/torrents/add":
			adds.Add(1)
			fmt.Fprint(w, "Ok.")
		}
	}))
	defer server.Close()
	p, rule := fixture(t, qbit.New(server.URL, "", ""))
	rule.Approval = false
	if err := UpdateRule(&rule); err != nil {
		t.Fatal(err)
	}
	if err := p.process(rule, []models.NyaaResult{release("A", "1080p", 9, 3)}); err == nil || adds.Load() != 0 {
		t.Fatalf("submission with unknown transfers: %v, adds %d", err, adds.Load())
	}
}

func TestReviewPacksAndMixedNumberingInsteadOfQueueingOneEpisode(t *testing.T) {
	p, rule := fixture(t, nil)
	rule.Approval = false
	for _, title := range []string{"Harbor S01E01+E02", "Harbor S01E01–12", "Harbor - 02 [Batch]", "Harbor - 02.5 [1080p]", "Harbor S01E04 S01E05"} {
		result := release("A", "1080p", 8, 24)
		result.Title = title
		plan, err := p.Preview(rule, []models.NyaaResult{result})
		if err != nil || len(plan) != 1 || plan[0].Action != "review" || plan[0].key != "" {
			t.Errorf("%s must be reviewed, got %+v %v", title, plan, err)
		}
	}
}

func TestReplacedLibraryStopsFeed(t *testing.T) {
	p, rule := fixture(t, nil)
	root := filepath.Join(t.TempDir(), "media")
	if err := os.Mkdir(root, 0755); err != nil {
		t.Fatal(err)
	}
	p.MediaDir = func() string { return root }
	if _, err := p.Index.View(t.Context(), scanner.Shows, root); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(root, root+"-offline"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(root, 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Preview(rule, []models.NyaaResult{release("A", "1080p", 8, 24)}); !errors.Is(err, scanner.ErrReplaced) {
		t.Fatalf("treated a replaced mount as an empty season: %v", err)
	}
}

func TestCreditAndMoviePackReview(t *testing.T) {
	p, rule := fixture(t, nil)
	p.MoviesDir = p.MediaDir
	rule.Approval = false
	for _, test := range []struct{ kind, title, action string }{
		{"series", "Harbor S01E03 NCOP [1080p]", "review"},
		{"series", "Harbor - 03 (Preview)", "review"},
		{"series", "Harbor S01E03 [Season 2]", "review"},
		{"series", "Harbor.S01E03.1080p.WEB-DL.mkv", "queue"},
		{"series", "Harbor - 02.5 [1080p]", "review"},
		{"movie", "Harbor (2025) [1080p]", "queue"},
		{"movie", "Harbor S01E03 [1080p]", "review"},
		{"movie", "Harbor S01 [BD]", "review"},
		{"movie", "Harbor 01-12 [BD]", "review"},
		{"movie", "Harbor Complete [BD]", "review"},
	} {
		rule.MediaType = test.kind
		candidate := release("A", "1080p", 1, 10)
		candidate.Title = test.title
		plan, err := p.Preview(rule, []models.NyaaResult{candidate})
		if err != nil || len(plan) != 1 || plan[0].Action != test.action || (plan[0].key == "") != (test.action == "review") {
			t.Errorf("%s as %s should %s, got %+v %v", test.title, test.kind, test.action, plan, err)
		}
	}
}
