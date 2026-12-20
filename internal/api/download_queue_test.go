package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"link-anime/internal/auth"
	"link-anime/internal/database"
	"link-anime/internal/qbit"
	"link-anime/internal/shoko"
)

func queueRequest(count int) downloadRequest {
	req := downloadRequest{ID: "1234567890abcdef1234567890abcdef", Name: "Rain"}
	for n := 1; n <= count; n++ {
		req.Items = append(req.Items, downloadInput{Title: fmt.Sprintf("[Wave] Rain S02E%02d [1080p]", n), InfoHash: fmt.Sprintf("%040x", n), Magnet: fmt.Sprintf("https://nyaa.si/download/%d.torrent", n), Size: "1 GiB", Number: n, Season: 2})
	}
	return req
}

func postQueue(t *testing.T, h http.HandlerFunc, input any, want int) downloadBatch {
	t.Helper()
	b, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	h(w, httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(b)))
	if w.Code != want || strings.Contains(w.Body.String(), "torrent\"") || strings.Contains(w.Body.String(), "magnet") {
		t.Fatalf("status %d response %s", w.Code, w.Body)
	}
	var got downloadBatch
	if want == 202 && json.Unmarshal(w.Body.Bytes(), &got) != nil {
		t.Fatal(w.Body)
	}
	return got
}

func awaitQueue(t *testing.T, s *Server, id string, statuses ...string) downloadBatch {
	t.Helper()
	deadline := time.Now().Add(4 * time.Second)
	for {
		w := getIndex(s.handleDownloadQueue, "/")
		var batches []downloadBatch
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &batches) != nil || strings.Contains(w.Body.String(), "https://") || strings.Contains(w.Body.String(), "magnet") {
			t.Fatal(w.Body)
		}
		for _, batch := range batches {
			if batch.ID != id || batch.Running {
				continue
			}
			if len(batch.Items) != len(statuses) {
				t.Fatal(w.Body)
			}
			for i, item := range batch.Items {
				if item.Status != statuses[i] || item.Message == "" {
					t.Fatalf("want %v, got %s", statuses, w.Body)
				}
			}
			return batch
		}
		if time.Now().After(deadline) {
			t.Fatalf("queue timed out: %s", w.Body)
		}
		time.Sleep(time.Millisecond)
	}
}

func queueServer(t *testing.T, handler http.HandlerFunc) *Server {
	s := indexServer(t)
	s.Config.QbitCategory = "anime"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v2/auth/login" {
			w.WriteHeader(204)
			return
		}
		handler(w, r)
	}))
	t.Cleanup(upstream.Close)
	s.Qbit.Store(qbit.New(upstream.URL, "", ""))
	t.Cleanup(s.downloads.close)
	return s
}

func TestDownloadQueueOutlivesRequestTracksResultsAndRetriesOnlyFailures(t *testing.T) {
	req := queueRequest(5)
	var adds, failures atomic.Int32
	gate := make(chan struct{})
	s := queueServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/torrents/info":
			if r.URL.Query().Get("hashes") == req.Items[1].InfoHash {
				fmt.Fprintf(w, `[{"hash":%q,"category":"elsewhere"}]`, req.Items[1].InfoHash)
			} else {
				fmt.Fprint(w, "[]")
			}
		case "/api/v2/torrents/add":
			adds.Add(1)
			if r.FormValue("category") != "anime" {
				t.Error("wrong category")
			}
			switch r.FormValue("urls") {
			case req.Items[0].Magnet:
				<-gate
			case req.Items[2].Magnet:
				if failures.Add(1) == 1 {
					fmt.Fprint(w, "Fails.")
					return
				}
			case req.Items[4].Magnet:
				panic(http.ErrAbortHandler)
			default:
				t.Errorf("unexpected add %v", r.Form)
			}
			fmt.Fprint(w, "Ok.")
		default:
			t.Error(r.URL.Path)
		}
	})
	defer func() {
		select {
		case <-gate:
		default:
			close(gate)
		}
	}()
	if _, err := database.DB.Exec(`INSERT INTO rss_rules(id,name,query,show_name) VALUES(1,'Weekly','Rain','Rain')`); err != nil {
		t.Fatal(err)
	}
	if _, err := database.DB.Exec(`INSERT INTO rss_matches(id,rule_id,title,hash,status,info_hash) VALUES(1,1,'Rain','key','pending',?)`, req.Items[3].InfoHash); err != nil {
		t.Fatal(err)
	}
	got := postQueue(t, s.handleQueueDownloads, req, 202)
	if !got.Running || got.ID != req.ID {
		t.Fatal(got)
	}
	postQueue(t, s.handleQueueDownloads, req, 202)
	retry := map[string]any{"id": req.ID, "attempt": 1}
	postQueue(t, s.handleRetryDownloads, retry, 409)
	close(gate)
	awaitQueue(t, s, req.ID, "added", "skipped", "failed", "skipped", "unknown")
	if adds.Load() != 3 {
		t.Fatal(adds.Load())
	}
	postQueue(t, s.handleRetryDownloads, retry, 202)
	batch := awaitQueue(t, s, req.ID, "added", "skipped", "added", "skipped", "unknown")
	if adds.Load() != 4 || batch.Attempt != 2 {
		t.Fatal(batch, adds.Load())
	}
	postQueue(t, s.handleRetryDownloads, retry, 409)
	postQueue(t, s.handleQueueDownloads, req, 202)
	req.Items[0].Title = "Other"
	postQueue(t, s.handleQueueDownloads, req, 409)
	if adds.Load() != 4 {
		t.Error("replayed an old batch")
	}
}

func TestDownloadQueueRechecksMissingEpisodesOnceAndAvoidsAlternateSubmissions(t *testing.T) {
	req := queueRequest(7)
	req.Series = 7
	// Episode five is selected by absolute number and listed by season.
	// Episode seven has the reverse mapping. S01E13 must not block S02E01.
	req.Items[4].Title = "[Wave] Rain - 17 [1080p]"
	for i := range req.Items {
		req.Items[i].Episode = i + 1
	}
	var calls, adds atomic.Int32
	s := queueServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v2/torrents/info" {
			fmt.Fprint(w, `[{"name":"[Other] Rain S02E05 [720p]","state":"downloading"},{"name":"[Other] Rain - 19 [1080p]","state":"checkingDL"},{"name":"[Other] Rain S01E13 [1080p]","state":"uploading"}]`)
			return
		}
		adds.Add(1)
		if r.FormValue("urls") != req.Items[0].Magnet {
			t.Error(r.Form)
		}
		fmt.Fprint(w, "Ok.")
	})
	sh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/api/v3/Series/7/Episode" || r.URL.Query().Get("includeMissing") != "true" {
			t.Error(r.URL)
		}
		var eps []map[string]any
		for n := 1; n <= 7; n++ {
			date, season, size := "2020-03-04", 2, 0
			if n == 2 {
				size = 1
			}
			if n == 3 {
				date = "2999-02-01"
			}
			if n == 6 {
				season = 3
			}
			eps = append(eps, map[string]any{"IDs": map[string]int{"ID": n, "ParentSeries": 7}, "IsHidden": n == 4, "Size": size, "AniDB": map[string]any{"EpisodeNumber": n + 12, "Type": "Episode", "AirDate": date}, "TMDB": map[string]any{"Episodes": []map[string]int{{"ShowID": 5, "SeasonNumber": season, "EpisodeNumber": n}}}})
		}
		json.NewEncoder(w).Encode(map[string]any{"Total": len(eps), "List": eps})
	}))
	defer sh.Close()
	s.Shoko.Store(shoko.New(sh.URL, "key"))
	postQueue(t, s.handleQueueDownloads, req, 202)
	awaitQueue(t, s, req.ID, "added", "skipped", "skipped", "skipped", "skipped", "skipped", "skipped")
	if calls.Load() != 1 || adds.Load() != 1 {
		t.Fatal(calls.Load(), adds.Load())
	}
	// A second browser can select an alternate before the first transfer appears.
	req.ID = strings.Repeat("c", 32)
	req.Items = append([]downloadInput{}, req.Items[:1]...)
	req.Items[0].InfoHash = strings.Repeat("d", 40)
	req.Items[0].Magnet = "https://nyaa.si/download/1234.torrent"
	postQueue(t, s.handleQueueDownloads, req, 202)
	awaitQueue(t, s, req.ID, "skipped")
	if adds.Load() != 1 {
		t.Error("added an alternate twice")
	}
}

func TestDownloadQueueRejectsBadTargetsBeforeSchedulingAnything(t *testing.T) {
	s := queueServer(t, func(w http.ResponseWriter, r *http.Request) { t.Error("unexpected request") })
	for _, mutate := range []func(*downloadRequest){
		func(r *downloadRequest) { r.ID = "" },
		func(r *downloadRequest) { r.Items = nil },
		func(r *downloadRequest) { r.Items[1].Magnet = "https://example.com/a.torrent" },
		func(r *downloadRequest) { r.Items[1].Magnet = "magnet:?xt=urn:btih:" + r.Items[0].InfoHash },
		func(r *downloadRequest) {
			r.Items[1].Magnet = "magnet:?xt=urn:btih:" + r.Items[1].InfoHash + "\nhttp://example.com"
		},
		func(r *downloadRequest) { r.Items[1].InfoHash = r.Items[0].InfoHash },
		func(r *downloadRequest) { r.Items[1].Number = r.Items[0].Number },
		func(r *downloadRequest) { r.Items[1].Episode = 32 },
		func(r *downloadRequest) { r.Series = 7 },
		func(r *downloadRequest) { r.Items[1].InfoHash = "invalid" },
	} {
		r := queueRequest(2)
		mutate(&r)
		postQueue(t, s.handleQueueDownloads, r, 400)
	}
	postQueue(t, s.handleQueueDownloads, queueRequest(101), 400)
	if got := getIndex(s.handleDownloadQueue, "/"); strings.TrimSpace(got.Body.String()) != "[]" {
		t.Fatal(got.Body)
	}
}

func TestQueuedDownloadsCannotSwitchClientsWhileWaiting(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	var switched atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switched.Add(1)
		if r.URL.Path == "/api/v2/torrents/info" {
			fmt.Fprint(w, "[]")
		} else {
			fmt.Fprint(w, "Ok.")
		}
	}))
	defer target.Close()
	s := queueServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v2/torrents/info" {
			fmt.Fprint(w, "[]")
			return
		}
		close(started)
		<-release
		fmt.Fprint(w, "Ok.")
	})
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	a := queueRequest(1)
	b := queueRequest(2)
	b.ID = strings.Repeat("b", 32)
	b.Items = b.Items[1:]
	postQueue(t, s.handleQueueDownloads, a, 202)
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("not started")
	}
	postQueue(t, s.handleQueueDownloads, b, 202)
	s.Qbit.Store(qbit.New(target.URL, "", ""))
	close(release)
	awaitQueue(t, s, b.ID, "failed")
	if switched.Load() != 0 {
		t.Fatal("new client used for old confirmation")
	}
	postQueue(t, s.handleRetryDownloads, map[string]any{"id": b.ID, "attempt": 1}, 202)
	awaitQueue(t, s, b.ID, "added")
	if switched.Load() == 0 {
		t.Fatal("explicit retry did not use updated client")
	}
}

func TestDownloadQueueFullSeasonIsOrderedAndReceiptsAreBounded(t *testing.T) {
	req := queueRequest(24)
	var count atomic.Int32
	s := queueServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/torrents/info":
			fmt.Fprint(w, "[]")
		case "/api/v2/torrents/add":
			index := int(count.Add(1)) - 1
			if index >= len(req.Items) || r.FormValue("urls") != req.Items[index].Magnet {
				t.Error("wrong order")
			}
			fmt.Fprint(w, `{"pending_count":1}`)
		default:
			t.Error(r.URL)
		}
	})
	postQueue(t, s.handleQueueDownloads, req, 202)
	want := make([]string, 24)
	for i := range want {
		want[i] = "added"
	}
	awaitQueue(t, s, req.ID, want...)
	if count.Load() != 24 {
		t.Fatal(count.Load())
	}
	for i := 1; i <= maxReceipts; i++ {
		single := queueRequest(1)
		single.ID = fmt.Sprintf("%032x", i)
		postQueue(t, s.handleQueueDownloads, single, 202)
		awaitQueue(t, s, single.ID, "skipped")
	}
	got := getIndex(s.handleDownloadQueue, "/")
	var batches []downloadBatch
	if json.Unmarshal(got.Body.Bytes(), &batches) != nil || len(batches) != maxReceipts || strings.Contains(got.Body.String(), req.ID) {
		t.Fatal("unexpected receipt history")
	}
	if count.Load() != 24 {
		t.Fatal("duplicate adds", count.Load())
	}
}

func TestDownloadQueueRoutesAndShokoRecovery(t *testing.T) {
	var adds atomic.Int32
	s := queueServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v2/torrents/info" {
			fmt.Fprint(w, "[]")
			return
		}
		adds.Add(1)
		fmt.Fprint(w, "Ok.")
	})
	router := NewRouter(s, nil)
	session, err := auth.CreateSession()
	if err != nil {
		t.Fatal(err)
	}
	defer auth.DestroySession(session)
	call := func(method, path string, data any, want int) string {
		t.Helper()
		payload, err := json.Marshal(data)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(method, "/api/discovery/queue"+path, bytes.NewReader(payload))
		r.AddCookie(&http.Cookie{Name: "link-anime-session", Value: session})
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != want || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
			t.Fatalf("status %d: %s", w.Code, w.Body)
		}
		return w.Body.String()
	}
	req := queueRequest(1)
	req.Series = 7
	req.Items[0].Episode = 18
	req.Items[0].Magnet = "magnet:?xt=urn:btih:" + req.Items[0].InfoHash
	call("POST", "", req, 202)
	awaitQueue(t, s, req.ID, "failed")
	if adds.Load() != 0 {
		t.Fatal("queued without verifying Shoko")
	}
	sh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"Total":1,"List":[{"IDs":{"ID":18,"ParentSeries":7},"AniDB":{"EpisodeNumber":13,"Type":"Episode","AirDate":"2019-03-01"},"TMDB":{"Episodes":[{"SeasonNumber":2,"EpisodeNumber":1}]}}]}`)
	}))
	defer sh.Close()
	s.Shoko.Store(shoko.New(sh.URL, "key"))
	call("POST", "/retry", map[string]any{"id": req.ID, "attempt": 1}, 202)
	awaitQueue(t, s, req.ID, "added")
	info := call("GET", "", nil, 200)
	if !strings.Contains(info, `"status":"added"`) || strings.Contains(info, "magnet") || adds.Load() != 1 {
		t.Fatal(info)
	}
}
