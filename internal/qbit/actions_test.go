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
