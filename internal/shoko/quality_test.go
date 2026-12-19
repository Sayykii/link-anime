package shoko

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func TestReleaseDetailsUseDefaultStreamAndKeepFileRevision(t *testing.T) {
	const file = `"ID":9,"Size":79,"Locations":[{"RelativePath":"Rain/S01/1.mkv"}],"SeriesIDs":[]`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/api/v3/File" {
			t.Error(r.Method, r.URL)
		}
		q := r.URL.Query()
		switch {
		case q.Get("include") == "XRefs":
			fmt.Fprint(w, `{"Total":1,"List":[{`+file+`}]}`)
		case q.Get("include") != "XRefs,MediaInfo,ReleaseInfo":
			t.Error(q)
		case q.Get("page") == "1":
			fmt.Fprint(w, `{"Total":2,"List":[{`+file+`,
			"MediaInfo":{"BitRate":4420000,"Video":[{"Height":480},{"IsDefault":true,"Height":1080,"Width":1920,"BitDepth":10,"Codec":{"Simplified":"HEVC"},"BitRate":3000000}],
			"Audio":[{"Language":"Japanese"},{"Language":"Unknown","LanguageCode":"eng"},{"Language":"Japanese"}],"Subtitles":[{"LanguageCode":"bul"}]},
			"AudioLanguages":["Spanish"],"Release":{"Version":2,"Source":"BluRay","OriginalFilename":"a.mkv","Group":{"Name":"Rain Team","ShortName":"RT"},"IsDeprecated":true}}]}`)
		default:
			fmt.Fprint(w, `{"Total":2,"List":[{"ID":11,"AudioLanguages":["Japanese"],"SubtitleLanguages":["English"],"MediaInfo":{"Video":[{"BitRate":987,"Format":{"Name":"AVC"}}]}}]}`)
		}
	}))
	defer srv.Close()
	client := New(srv.URL, "test")
	_, light, err := client.fileIndex(false, false)
	if err != nil || len(light) != 1 {
		t.Fatal(light, err)
	}
	_, full, err := client.fileIndex(false, true)
	if err != nil || len(full) != 2 || full[0].revision(srv.URL) != light[0].revision(srv.URL) {
		t.Fatal(full, err)
	}
	q := full[0].quality
	if q.Partial || q.Height != 1080 || q.Width != 1920 || q.BitDepth != 10 || q.Codec != "HEVC" || q.BitRate != 4420000 || q.VideoRate ||
		q.Group != "RT" || q.GroupName != "Rain Team" || q.Version != 2 || q.Source != "BluRay" || !q.Deprecated || q.OriginalName != "a.mkv" ||
		q.AudioTracks != 3 || !slices.Equal(q.Audio, []string{"Japanese", "eng"}) || q.UnknownAudio || !slices.Equal(q.Subtitles, []string{"bul"}) {
		t.Fatalf("wrong stream: %+v", q)
	}
	q = full[1].quality
	if !q.VideoRate || q.BitRate != 987 || q.Codec != "AVC" || !slices.Equal(q.Audio, []string{"Japanese"}) || !slices.Equal(q.Subtitles, []string{"English"}) {
		t.Fatal(q)
	}
}

func TestOptionalReleaseDataFallback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("include") != "XRefs" {
			w.WriteHeader(400)
			return
		}
		fmt.Fprint(w, `{"Total":1,"List":[{"ID":9,"Resolution":"720p","AudioLanguages":["Japanese","Unknown"]}]}`)
	}))
	defer srv.Close()
	_, files, err := New(srv.URL, "test").fileIndex(false, true)
	if err != nil || len(files) != 1 || !files[0].quality.Partial || files[0].quality.Resolution != "720p" || !files[0].quality.UnknownAudio {
		t.Fatal(files, err)
	}
}

func TestInspectionWithoutOptionalPlacements(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("includeDataFrom") != "AniDB" {
			w.WriteHeader(400)
			return
		}
		fmt.Fprint(w, `{"Total":1,"List":[{"IDs":{"ID":77,"ParentSeries":2},"AniDB":{"EpisodeNumber":41,"Type":"Episode"}}]}`)
	}))
	defer srv.Close()
	rows := []FileReview{
		{ID: 1, Path: "a.mkv", Quality: &FileQuality{}, Status: "recognized", Matches: []Reference{{Series: 2, Episode: 77}}},
		{ID: 1, Path: "another.mkv", Quality: &FileQuality{}, Status: "recognized", Matches: []Reference{{Series: 2, Episode: 77}}},
		{ID: 2, Path: "unknown.mkv", Quality: &FileQuality{}, Status: "recognized", Matches: []Reference{{Series: 2, Episode: 78}}},
	}
	if err := New(srv.URL, "test").verifyMatches(readOptions{ctx: context.Background(), refresh: true}, rows); err != nil {
		t.Fatal(err)
	}
	ref := rows[0].Matches[0]
	if ref.Number == nil || *ref.Number != 41 || len(ref.Placements) != 0 || rows[0].NeedsReview() || rows[1].NeedsReview() || rows[2].Status != "unverified" {
		t.Fatal(rows)
	}
}
