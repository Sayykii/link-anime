package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"link-anime/internal/database"
	"link-anime/internal/models"
	"link-anime/internal/qbit"
	"link-anime/internal/rankings"
)

func TestDiscoveryGuidesDoNotRequireWorkingProviders(t *testing.T) {
	s := indexServer(t)
	s.Guides = rankings.New(s.Config.DataDir)
	for _, tc := range []struct {
		body   string
		status int
	}{
		{`{"anidb":23,"hashes":["` + strings.Repeat("a", 40) + `"]}`, 200},
		{`{"hashes":["not an identity"]}`, 400},
		{`{"anidb":-2}`, 400},
		{`{"hashes":null}`, 200},
	} {
		r := httptest.NewRequest(http.MethodPost, "/api/discovery/guides", strings.NewReader(tc.body))
		w := httptest.NewRecorder()
		s.handleGuides(w, r)
		if w.Code != tc.status {
			t.Fatalf("request %s: %d %s", tc.body, w.Code, w.Body)
		}
		var data rankings.Guides
		if tc.status == 200 && (json.Unmarshal(w.Body.Bytes(), &data) != nil || len(data.Sources) != 3 || data.Sources["trash"].Available || data.Series != nil || len(data.Matches) != 0) {
			t.Fatal(w.Body)
		}
	}
}

func TestReviewInboxIsSeparateFromApprovalAndAlertState(t *testing.T) {
	s := indexServer(t)
	_, err := database.DB.Exec(`INSERT INTO rss_rules (id,name,query,show_name) VALUES(1,'Weekly','Harbor','Harbor')`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = database.DB.Exec(`INSERT INTO rss_matches (id,rule_id,title,hash,status,download_url) VALUES(1,1,'Harbor - 01','a','pending','secret-url'),(2,1,'Harbor - 02','b','queued','')`)
	if err != nil {
		t.Fatal(err)
	}
	call := func(id, action string, want int) {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"id": id, "action": action})
		w := httptest.NewRecorder()
		s.handleInboxMark(w, httptest.NewRequest(http.MethodPut, "/", bytes.NewReader(body)))
		if w.Code != want {
			t.Fatal(w.Code, w.Body)
		}
	}
	state := func() int64 {
		t.Helper()
		w := getIndex(s.handleInbox, "/")
		var got struct {
			Pending []models.RSSMatch
			Marks   map[string]int64
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &got) != nil || len(got.Pending) != 1 || got.Pending[0].ID != 1 || got.Pending[0].Status != "pending" || !strings.Contains(w.Body.String(), `"ambiguous":true`) || strings.Contains(w.Body.String(), "secret-url") {
			t.Fatal(w.Code, w.Body)
		}
		return got.Marks["rss/1"]
	}
	call("rss/1", "snooze", 200)
	if remaining := state() - time.Now().Unix(); remaining < 86390 || remaining > 86400 {
		t.Fatalf("snooze length %d", remaining)
	}
	call("rss/1", "dismiss", 200)
	if state() != -1 {
		t.Fatal("did not dismiss review")
	}
	call("rss/1", "restore", 200)
	if state() != 0 {
		t.Fatal("did not restore review")
	}
	call("rss/1", "approve", 400)
	call("shoko_api_key", "dismiss", 400)
}

func TestDiscoveryChecksOnlyRequestedHashesAcrossCategories(t *testing.T) {
	s := indexServer(t)
	s.Config.QbitCategory = "anime"
	a := strings.Repeat("a", 40)
	b := strings.Repeat("b", 40)
	other := strings.Repeat("c", 40)
	calls := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			w.WriteHeader(204)
		case "/api/v2/torrents/info":
			calls++
			if r.URL.Query().Has("category") || r.URL.Query().Get("hashes") != a+"|"+b {
				t.Errorf("incorrect query %v", r.URL.Query())
			}
			// A server that ignores the filter may include unrelated torrents.
			fmt.Fprintf(w, `[{"name":"Private torrent","hash":%q,"category":"other","progress":1,"state":"uploading"},{"hash":%q,"state":"checkingDL","progress":0.4,"category":"different"}]`, other, strings.ToUpper(a))
		default:
			t.Error(r.URL.Path)
		}
	}))
	defer upstream.Close()
	s.Qbit.Store(qbit.New(upstream.URL, "", ""))
	call := func(hashes []string, status int) string {
		t.Helper()
		body, _ := json.Marshal(hashes)
		w := httptest.NewRecorder()
		s.handleDiscoveryTransfers(w, httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(body)))
		if w.Code != status {
			t.Fatal(w.Code, w.Body)
		}
		return w.Body.String()
	}
	call([]string{"all"}, 400)
	call([]string{"", b}, 400)
	call([]string{}, 200)
	response := call([]string{strings.ToUpper(a), b, a}, 200)
	if calls != 1 || !strings.Contains(response, a) || !strings.Contains(response, "checkingDL") || !strings.Contains(response, "0.4") || strings.Contains(response, other) || strings.Contains(response, "Private") || strings.Contains(response, "different") {
		t.Fatal(calls, response)
	}
}
