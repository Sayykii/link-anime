package scanner

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"link-anime/internal/models"
)

func writeFile(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func hardlink(t *testing.T, src, dest string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(dest), err)
	}
	if err := os.Link(src, dest); err != nil {
		t.Fatalf("link %s -> %s: %v", src, dest, err)
	}
}

func folderCoverage(t *testing.T, path string) models.DownloadItem {
	t.Helper()
	b, err := readBranch(context.Background(), filepath.Dir(path), filepath.Base(path))
	if err != nil {
		t.Fatal(err)
	}
	return b.download(filepath.Dir(path))
}

// Regression test: a download folder whose episodes live in "Season NN"
// subdirectories was reported as unlinked even when every file was hardlinked,
// so it kept being offered for linking (Bleach/Orb on the media host).
func TestHasLinkedVideosRecursesIntoSubdirectories(t *testing.T) {
	root := t.TempDir()
	downloads := filepath.Join(root, "downloads")

	src := filepath.Join(downloads, "Season 01", "ep01.mkv")
	writeFile(t, src)
	hardlink(t, src, filepath.Join(root, "library", "Season 1", "ep01.mkv"))

	if folderCoverage(t, downloads).LinkedCount == 0 {
		t.Fatal("expected a hardlinked video nested in a season subdirectory to be detected")
	}
}

func TestHasLinkedVideosFalseWhenNothingLinked(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "Season 01", "ep01.mkv"))
	writeFile(t, filepath.Join(root, "Season 01", "ep02.mkv"))
	writeFile(t, filepath.Join(root, "Season 02", "ep01.mkv"))

	if folderCoverage(t, root).LinkedCount != 0 {
		t.Fatal("expected unlinked nested videos not to be reported as linked")
	}
}

func TestHasLinkedVideosDetectsFlatHardlink(t *testing.T) {
	root := t.TempDir()
	downloads := filepath.Join(root, "downloads")

	src := filepath.Join(downloads, "ep01.mkv")
	writeFile(t, src)
	hardlink(t, src, filepath.Join(root, "library", "ep01.mkv"))

	if folderCoverage(t, downloads).LinkedCount == 0 {
		t.Fatal("expected a flat hardlinked video to be detected")
	}
}

func TestHasLinkedVideosIgnoresNonVideoHardlinks(t *testing.T) {
	root := t.TempDir()
	downloads := filepath.Join(root, "downloads")

	src := filepath.Join(downloads, "notes.txt")
	writeFile(t, src)
	hardlink(t, src, filepath.Join(root, "library", "notes.txt"))

	if folderCoverage(t, downloads).LinkedCount != 0 {
		t.Fatal("expected a hardlinked non-video file to be ignored")
	}
}

// One linked episode is enough to consider the download already in the library,
// even when other files in the tree are not linked (e.g. NCED/NCOP extras).
func TestHasLinkedVideosTrueWhenOnlySomeFilesLinked(t *testing.T) {
	root := t.TempDir()
	downloads := filepath.Join(root, "downloads")

	linked := filepath.Join(downloads, "Season 1", "ep01.mkv")
	writeFile(t, linked)
	hardlink(t, linked, filepath.Join(root, "library", "ep01.mkv"))
	writeFile(t, filepath.Join(downloads, "Other", "NCED1.mkv"))

	if item := folderCoverage(t, downloads); item.LinkedCount != 1 || item.VideoCount != 1 || item.ExcludedVideos != 1 {
		t.Fatalf("extras should not keep a linked show pending: %+v", item)
	}
}

func TestEmptyLibraryLists(t *testing.T) {
	root := t.TempDir()
	if movies, err := ScanMovies(root); err != nil || movies == nil {
		t.Errorf("movies = %#v, %v", movies, err)
	}
	if shows, err := ScanLibrary(root); err != nil || shows == nil {
		t.Errorf("shows = %#v, %v", shows, err)
	}
	if _, err := ScanLibrary(filepath.Join(root, "missing")); !errors.Is(err, ErrUnavailable) {
		t.Fatal("missing root should report unavailable", err)
	}
	if err := os.Mkdir(filepath.Join(root, "Show"), 0755); err != nil {
		t.Fatal(err)
	}
	shows, err := ScanLibrary(root)
	if err != nil || len(shows) != 1 || shows[0].Seasons == nil {
		t.Fatalf("shows = %#v, %v", shows, err)
	}
}

func TestDownloadCoverage(t *testing.T) {
	root := t.TempDir()
	downloads := filepath.Join(root, "downloads")
	src := filepath.Join(downloads, "Show", "Season 01", "01.mkv")
	writeFile(t, src)
	writeFile(t, filepath.Join(downloads, "Show", "Season 01", "02.mkv"))
	hardlink(t, src, filepath.Join(root, "media", "01.mkv"))
	items, err := ScanDownloads(downloads)
	if err != nil || len(items) != 1 || items[0].LinkedCount != 1 || items[0].VideoCount != 2 || !items[0].Linked {
		t.Fatalf("partial link: %+v %v", items, err)
	}
}

func TestLibrarySpecialsReuseAndDownloadScope(t *testing.T) {
	root := t.TempDir()
	show := filepath.Join(root, "Show")
	specials := filepath.Join(show, "Specials")
	writeFile(t, filepath.Join(specials, "Extra.mkv"))
	shows, err := ScanLibrary(root)
	if err != nil || len(shows) != 1 || len(shows[0].Seasons) != 1 || shows[0].Seasons[0].Number != 0 || shows[0].Episodes != 1 {
		t.Fatal(shows, err)
	}
	if got := SeasonDestination(show, 0); got != specials {
		t.Fatal("expected to reuse the existing specials folder", got)
	}
	if len(FindSeasonDirs(show)) != 0 {
		t.Fatal("a download with a bonus directory must not become a season pack")
	}
	defaultDir := filepath.Join(show, "Season 0")
	writeFile(t, filepath.Join(defaultDir, "Extra2.mkv"))
	if got := SeasonDestination(show, 0); got != defaultDir {
		t.Fatal("duplicate directories must prefer Season 0", got)
	}
}
