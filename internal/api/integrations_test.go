package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"link-anime/internal/config"
	"link-anime/internal/database"
	"link-anime/internal/shoko"
)

func TestConnectionDraft(t *testing.T) {
	if err := database.Init(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v2/auth/login" {
			if r.FormValue("username") != "new" || r.FormValue("password") != "saved" {
				t.Error("wrong credentials")
			}
			w.WriteHeader(204)
			return
		}
		if r.Header.Get("apikey") != "draft" || r.Method != "GET" {
			t.Error("unexpected Shoko request")
		}
		switch r.URL.Path {
		case "/api/v3/Init/Version":
			fmt.Fprint(w, `{"Server":{"Version":"6.0.1"}}`)
		case "/api/v3/ManagedFolder":
			fmt.Fprint(w, "[]")
		case "/api/v3/Action/Scheduled":
			fmt.Fprint(w, `[{"Name":"Import New Files","ID":"cf16357a-a7ef-5d04-9271-0123456789ab"}]`)
		default:
			t.Errorf("unexpected route %s", r.URL.Path)
		}
	}))
	defer upstream.Close()
	s := &Server{Config: &config.Config{QbitURL: upstream.URL, QbitPass: "saved"}}
	for _, tc := range []struct {
		body    string
		handler http.HandlerFunc
		status  int
	}{
		{fmt.Sprintf(`{"qbitUrl":%q,"qbitUser":"new","qbitPass":"********"}`, upstream.URL), s.handleQbitTest, 200},
		{`{"qbitUrl":"http://changed","qbitPass":"********"}`, s.handleQbitTest, 400},
		{fmt.Sprintf(`{"shokoUrl":%q,"shokoApiKey":"draft"}`, upstream.URL), s.handleShokoTest, 200},
		{fmt.Sprintf(`{"shokoUrl":%q}`, upstream.URL), s.handleShokoTest, 502},
	} {
		r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(tc.body))
		w := httptest.NewRecorder()
		tc.handler(w, r)
		if w.Code != tc.status {
			t.Errorf("status %d: %s", w.Code, w.Body.String())
		}
	}
	if s.Shoko.Load() != nil || s.Qbit.Load() != nil {
		t.Fatal("draft changed live clients")
	}
}

func TestDashboardReportsFailedSections(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v3/Dashboard/Stats" {
			fmt.Fprint(w, `{"SeriesCount":42}`)
			return
		}
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer upstream.Close()
	s := &Server{}
	s.Shoko.Store(shoko.New(upstream.URL, "test"))
	w := httptest.NewRecorder()
	s.handleShokoDashboard(w, httptest.NewRequest(http.MethodGet, "/", nil))
	var got struct {
		Stats       *shoko.ShokoDashboardStats
		Unavailable []string
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || got.Stats == nil || got.Stats.SeriesCount != 42 || len(got.Unavailable) != 3 {
		t.Fatalf("dashboard: %s", w.Body.String())
	}
}
