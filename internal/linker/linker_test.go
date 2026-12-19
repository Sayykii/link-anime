package linker

import (
	"os"
	"path/filepath"
	"testing"

	"link-anime/internal/database"
	"link-anime/internal/models"
)

func TestSeasonDestinationAndRelink(t *testing.T) {
	for _, tc := range []struct{ source, file, season string }{
		{"02.mkv", "02.mkv", "Season 01"},
		{"pack", "pack/Season 1/02.mkv", "S01"},
		{"pack", "pack/S01/02.mkv", "Season 01 - First"},
	} {
		t.Run(tc.season, func(t *testing.T) {
			root := t.TempDir()
			if err := database.Init(root); err != nil {
				t.Fatal(err)
			}
			defer database.Close()
			src := filepath.Join(root, tc.file)
			dest := filepath.Join(root, "Show", tc.season)
			for _, dir := range []string{dest, filepath.Dir(src)} {
				if err := os.MkdirAll(dir, 0755); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(src, []byte("episode"), 0644); err != nil {
				t.Fatal(err)
			}
			target := filepath.Join(dest, "02.mkv")
			run := func(dry bool) *models.LinkResult {
				t.Helper()
				res, err := Link(models.LinkRequest{Type: "series", Name: "Show", Season: 1, Source: tc.source, DryRun: dry}, root, root, "", nil)
				if err != nil {
					t.Fatal(err)
				}
				return res
			}
			if res := run(true); len(res.Files) != 1 || res.Files[0] != target {
				t.Fatalf("wrong preview: %+v", res)
			}
			if _, err := os.Stat(target); !os.IsNotExist(err) {
				t.Fatalf("preview changed filesystem: %v", err)
			}
			if res := run(false); res.Linked != 1 || res.Files[0] != target {
				t.Fatalf("wrong link: %+v", res)
			}
			for _, dry := range []bool{true, false} {
				if res := run(dry); res.Files == nil || len(res.Files) != 0 || res.Skipped != 1 {
					t.Fatalf("expected skipped and empty file list: %+v", res)
				}
			}
		})
	}
}
