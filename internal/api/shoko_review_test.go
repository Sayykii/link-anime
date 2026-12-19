package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"link-anime/internal/config"
	"link-anime/internal/database"
	"link-anime/internal/shoko"
)

func TestImportVerification(t *testing.T) {
	dir := t.TempDir()
	if err := database.Init(dir); err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	s := &Server{Config: &config.Config{MediaDir: dir}}
	path := filepath.Join(dir, "Show", "Season 2", "S02E01.mkv")
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("video"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := database.DB.Exec(`INSERT INTO history(media_type,show_name,file_count,dest_path,batch_id) VALUES('series','Show',1,'Show','test')`); err != nil {
		t.Fatal(err)
	}
	if _, err := database.DB.Exec("INSERT INTO linked_files(history_id,file_path) VALUES(1,?)", path); err != nil {
		t.Fatal(err)
	}
	var state atomic.Value
	var found atomic.Bool
	var scans atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Error("unexpected write", r.Method)
		}
		const actions = "/api/v3/Action/Scheduled"
		const id = "c04c07e2-7f66-435d-b7ec-75ac561ceb65"
		switch r.URL.Path {
		case actions:
			fmt.Fprint(w, `[{"Name":"Import New Files","ID":"`+id+`"}]`)
		case actions + "/" + id:
			if state.Load() == "offline" {
				w.WriteHeader(503)
				return
			}
			fmt.Fprintf(w, `{"State":%q}`, state.Load())
		case "/api/v3/Series":
			fmt.Fprint(w, `{"Total":1,"List":[{"IDs":{"ID":2},"Name":"Show"}]}`)
		case "/api/v3/File":
			scans.Add(1)
			if !found.Load() {
				fmt.Fprint(w, `{"Total":0,"List":[]}`)
				return
			}
			fmt.Fprint(w, `{"Total":1,"List":[{"ID":5,"Size":5,"Locations":[{"RelativePath":"Show/Season 2/S02E01.mkv"}],"SeriesIDs":[{"SeriesID":{"ID":2},"EpisodeIDs":[{"ID":1}]}]}]}`)
		case "/api/v3/Episode":
			fmt.Fprint(w, `{"Total":1,"List":[{"IDs":{"ID":1,"ParentSeries":2},"AniDB":{"EpisodeNumber":21}}]}`)
		default:
			t.Error(r.URL)
		}
	}))
	defer srv.Close()
	c := shoko.New(srv.URL, "test")
	for _, v := range []string{"Running", "offline", "Cancelled", "Failed"} {
		state.Store(v)
		if got := s.checkImport(c, true); !got.Failed || got.Pending || scans.Load() != 0 {
			t.Fatal(v, got)
		}
	}
	state.Store("Idle")
	if got := s.checkImport(c, false); !got.Pending || got.Failed {
		t.Fatal(got)
	}
	if got := s.checkImport(c, true); !got.Failed || got.Pending {
		t.Fatal(got)
	}
	found.Store(true)
	if got := s.checkImport(c, true); got.Failed || got.Pending {
		t.Fatal(got)
	}
	if _, err := database.DB.Exec("INSERT INTO linked_files(history_id,file_path,undone) VALUES(1,?,1)", path); err != nil {
		t.Fatal(err)
	}
	if rows, err := s.review(c, true); err != nil || len(rows) != 0 {
		t.Fatal(rows, err)
	}
}
