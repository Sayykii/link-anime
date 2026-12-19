package qbit

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestControlsAndDeduplication(t *testing.T) {
	hash := strings.Repeat("a", 40)
	var calls []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			w.WriteHeader(204)
		case "/api/v2/torrents/info":
			fmt.Fprintf(w, `[{"hash":%q}]`, hash)
		case "/api/v2/torrents/stop", "/api/v2/torrents/start", "/api/v2/torrents/resume":
			if r.Method != "POST" || r.FormValue("hashes") != hash {
				t.Error("wrong target")
			}
			calls = append(calls, strings.TrimPrefix(r.URL.Path, "/api/v2/torrents/"))
			if r.URL.Path == "/api/v2/torrents/start" {
				w.WriteHeader(404)
			}
		default:
			t.Error("unexpected request", r.URL.Path)
		}
	}))
	defer server.Close()
	client := New(server.URL, "", "")
	if err := client.Control("all", "pause"); err == nil {
		t.Fatal("accepted all")
	}
	for _, action := range []string{"pause", "resume"} {
		if err := client.Control(hash, action); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := client.Add("magnet:?xt=urn:btih:"+hash, "", "", "", ""); !errors.Is(err, ErrDuplicate) {
		t.Fatal(err)
	}
	if strings.Join(calls, ",") != "stop,start,resume" {
		t.Fatal(calls)
	}
}

func TestDuplicateWhileClientHasNotListedAcceptedTorrent(t *testing.T) {
	var adds int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			w.WriteHeader(204)
		case "/api/v2/torrents/info":
			fmt.Fprint(w, "[]")
		case "/api/v2/torrents/add":
			adds++
			fmt.Fprint(w, `{"pending_count":1}`)
		}
	}))
	defer server.Close()
	client := New(server.URL, "", "")
	hash := strings.Repeat("a", 40)
	if _, err := client.Add("https://nyaa.si/download/123.torrent", "", "", hash, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Add("magnet:?xt=urn:btih:"+strings.ToUpper(hash), "", "", "", ""); !errors.Is(err, ErrDuplicate) || adds != 1 {
		t.Errorf("second add before the transfer appeared, adds %d, err %v", adds, err)
	}
	if _, err := client.Add("magnet:?xt=urn:btih:"+hash, "", "", strings.Repeat("b", 40), ""); err == nil {
		t.Error("download link and claimed identity disagree")
	}
}
