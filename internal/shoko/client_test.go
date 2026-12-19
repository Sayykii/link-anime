package shoko

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestImportNewFiles(t *testing.T) {
	const id = "cf16357a-a7ef-5d04-9271-0123456789ab"
	var queued int
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v3/Init/Version", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{"Server":{"Version":"6.0.1"}}`) })
	mux.HandleFunc("GET /api/v3/ManagedFolder", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "[]") })
	mux.HandleFunc("GET /api/v3/Action/Scheduled", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("apikey") != "test" {
			t.Error("missing key")
		}
		fmt.Fprintf(w, `[{"Name":"Run Import"},{"Name":"Import New Files","ID":%q}]`, id)
	})
	mux.HandleFunc("POST /api/v3/Action/Scheduled/"+id, func(w http.ResponseWriter, r *http.Request) {
		queued++
		fmt.Fprint(w, "{}")
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	client := New(srv.URL, "test")
	version, err := client.TestConnection()
	if err != nil || version != "6.0.1" || queued != 0 {
		t.Fatalf("test connection: %q, %v, queued %d", version, err, queued)
	}
	if err := client.ImportNewFiles(); err != nil || queued != 1 {
		t.Fatalf("import: %v, queued %d", err, queued)
	}
}

func TestImportFailures(t *testing.T) {
	for _, tc := range []struct {
		name, actions string
		status        int
	}{
		{"forbidden", "", 403},
		{"action missing", "[]", 200},
		{"malformed ID", `[{"Name":"Import New Files","ID":"bad"}]`, 200},
		{"server error", "", 500},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" || r.URL.Path != "/api/v3/Action/Scheduled" {
					t.Errorf("unexpected request %s %s", r.Method, r.URL)
				}
				w.WriteHeader(tc.status)
				fmt.Fprint(w, tc.actions)
			}))
			defer srv.Close()
			if err := New(srv.URL, "test").ImportNewFiles(); err == nil {
				t.Fatal("expected import error")
			}
		})
	}
}
