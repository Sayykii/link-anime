package qbit

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestLogin(t *testing.T) {
	tests := []struct {
		name    string
		status  int
		body    string
		wantErr bool
	}{
		{"legacy success 200 Ok.", 200, "Ok.", false},
		{"qbit 5.2+ success 204 no content", 204, "", false},
		{"legacy bad creds 200 Fails.", 200, "Fails.", true},
		{"qbit 5.2+ bad creds 401", 401, "Unauthorized", true},
		{"banned 403", 403, "Forbidden", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/v2/auth/login" {
					t.Errorf("unexpected path: %s", r.URL.Path)
				}
				w.WriteHeader(tt.status)
				w.Write([]byte(tt.body))
			}))
			defer srv.Close()

			c := New(srv.URL, "admin", "pass")
			err := c.Login()
			if (err != nil) != tt.wantErr {
				t.Errorf("Login() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestListTorrentsRetriesOnce(t *testing.T) {
	for _, recovers := range []bool{false, true} {
		var logins, polls int
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/v2/auth/login":
				logins++
				w.WriteHeader(http.StatusNoContent)
			case "/api/v2/torrents/info":
				polls++
				if r.URL.Query().Get("category") != "anime" {
					t.Error("lost category")
				}
				if polls == 1 || !recovers {
					w.WriteHeader(http.StatusForbidden)
					return
				}
				w.Write([]byte("[]"))
			default:
				t.Errorf("unexpected path %s", r.URL.Path)
			}
		}))
		items, err := New(srv.URL, "user", "pass").ListTorrents("anime")
		srv.Close()
		if logins != 2 || polls != 2 || (err == nil) != recovers || recovers && items == nil {
			t.Fatalf("recovers=%v logins=%d polls=%d items=%v err=%v", recovers, logins, polls, items, err)
		}
	}
}
