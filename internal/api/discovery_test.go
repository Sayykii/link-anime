package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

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
