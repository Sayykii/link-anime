package scanner

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestIndexIncrementalAndDurable(t *testing.T) {
	ctx := context.Background()
	data, root := t.TempDir(), t.TempDir()
	idx := NewIndex(data)
	for _, file := range []string{"One/Season 1/01.mkv", "One/Season 1/Sub/02.mp4", "One/Specials/extra.mkv", "One/Bonus/interview.mkv", "Two/01.mkv", "loose.mp4", "Two/Notes.txt"} {
		writeFile(t, filepath.Join(root, file))
	}
	old, res, err := idx.Refresh(ctx, Shows, root, false, nil)
	if err != nil || res.Read != 3 || old.Episodes != 4 || old.Seasons != 2 || old.Size != 6 || len(old.Shows) != 2 || len(old.Shows[0].Seasons[1].Files) != 2 || len(old.ShowList[0].Seasons[1].Files) != 0 {
		t.Fatal(old, res, err)
	}
	idx = NewIndex(data)
	if idx.Last(Shows, root) == nil {
		t.Fatal("lost persistent inventory")
	}
	warm, res, err := idx.Refresh(ctx, Shows, root, false, nil)
	if err != nil || res.Read != 0 || res.Reused != 3 || warm.Episodes != 4 {
		t.Fatal(res, err)
	}
	season := filepath.Join(root, "One/Season 1/Sub")
	writeFile(t, filepath.Join(season, "03.mkv"))
	future := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(season, future, future); err != nil {
		t.Fatal(err)
	}
	v, res, err := idx.Refresh(ctx, Shows, root, false, nil)
	if err != nil || res.Read != 1 || res.Reused != 2 || v.Episodes != 5 || warm.Episodes != 4 {
		t.Fatal(v, res, err)
	}
	if err := os.RemoveAll(filepath.Join(root, "Two")); err != nil {
		t.Fatal(err)
	}
	v, res, err = idx.Refresh(ctx, Shows, root, false, nil)
	if err != nil || res.Read != 0 || v.Episodes != 4 || len(v.Shows) != 1 {
		t.Fatal(res, err)
	}
	if err := os.WriteFile(filepath.Join(season, "03.mkv"), []byte("resized"), 0600); err != nil {
		t.Fatal(err)
	}
	v, res, err = idx.Refresh(ctx, Shows, root, true, nil)
	if err != nil || res.Read != 2 || v.Size != 12 {
		t.Fatal(v, res, err)
	}
	if err := os.Rename(root, root+"-offline"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	for _, force := range []bool{false, true} {
		stale, _, err := idx.Refresh(ctx, Shows, root, force, nil)
		if !errors.Is(err, ErrReplaced) || stale != v {
			t.Fatal("empty replacement overwrote library", err)
		}
	}
	if err := idx.Check(Shows, root); !errors.Is(err, ErrReplaced) {
		t.Fatal(err)
	}
	if stale, err := idx.View(ctx, Shows, root+"/wrong"); stale != nil || err == nil {
		t.Fatal("mixed settings", err)
	}
	if got := NewIndex(data).Last(Shows, root); got == nil || got.Size != 12 {
		t.Fatal(got)
	}
}

func TestDirtyDownloadsAndCancelledScan(t *testing.T) {
	ctx := context.Background()
	idx := NewIndex(t.TempDir())
	downloads, shows := t.TempDir(), t.TempDir()
	src := filepath.Join(downloads, "A/Season 1/01.mkv")
	dest := filepath.Join(shows, "A/Season 1/01.mkv")
	writeFile(t, src)
	writeFile(t, filepath.Join(downloads, "B/01.mkv"))
	before, err := idx.View(ctx, Downloads, downloads)
	if err != nil || before.Downloads[0].Linked {
		t.Fatal(err)
	}
	hardlink(t, src, dest)
	idx.Changed(Downloads, downloads, src)
	cancelled, stop := context.WithCancel(ctx)
	v, _, err := idx.Refresh(cancelled, Downloads, downloads, false, func(done, total int) {
		if done == 1 {
			stop()
		}
	})
	if !errors.Is(err, context.Canceled) || v != before || idx.Last(Downloads, downloads) != before {
		t.Fatal("published partial scan", err)
	}
	v, res, err := idx.Refresh(ctx, Downloads, downloads, false, nil)
	if err != nil || !v.Downloads[0].Linked || res.Read != 1 || res.Reused != 1 {
		t.Fatal(v, res, err)
	}
	if _, err := idx.View(ctx, Shows, shows); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(dest); err != nil {
		t.Fatal(err)
	}
	idx.Changed(Shows, shows, dest)
	v, err = idx.View(ctx, Downloads, downloads)
	if err != nil || v.Downloads[0].Linked {
		t.Fatal(v, err)
	}
}

func TestConcurrentIndexReadersNeverSeeHalfAScan(t *testing.T) {
	ctx := context.Background()
	idx := NewIndex(t.TempDir())
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "Movie/film.mkv"))
	if err := os.Symlink(root, filepath.Join(root, "Movie/loop")); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := range 15 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 5 {
				if i%4 == 0 {
					idx.Changed(Movies, root, filepath.Join(root, "Movie", "film.mkv"))
				}
				v, err := idx.View(ctx, Movies, root)
				if err != nil || len(v.Movies) != 1 || v.Movies[0].Files != 1 || len(v.MovieList[0].Filenames) != 0 {
					t.Errorf("invalid view %v", err)
					return
				}
			}
		}()
	}
	wg.Wait()
}

func TestLibraryViewChecksReplacementAtSameName(t *testing.T) {
	idx, root := NewIndex(""), t.TempDir()
	writeFile(t, filepath.Join(root, "A", "old.mkv"))
	if _, err := idx.View(t.Context(), Shows, root); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(root, "A"), filepath.Join(t.TempDir(), "A")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(root, "A", "new.mkv"))
	later := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(root, later, later); err != nil {
		t.Fatal(err)
	}
	current, err := idx.View(t.Context(), Shows, root)
	if err != nil || len(current.Shows) != 1 || current.Shows[0].LooseFiles[0] != "new.mkv" {
		t.Fatal("reused a replaced directory", err)
	}
}

func TestRefreshDoesNotLoseEventsWhileReading(t *testing.T) {
	idx, root := NewIndex(""), t.TempDir()
	file := filepath.Join(root, "One", "video.mkv")
	writeFile(t, file)
	if _, err := idx.View(t.Context(), Shows, root); err != nil {
		t.Fatal(err)
	}
	_, _, err := idx.Refresh(t.Context(), Shows, root, false, func(done, total int) {
		if done == total {
			if err := os.WriteFile(file, []byte("new size"), 0600); err != nil {
				t.Fatal(err)
			}
			idx.Changed(Shows, root, file)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	v, err := idx.View(t.Context(), Shows, root)
	if err != nil || v.Size != 8 {
		t.Fatal("concurrent change lost", err)
	}
}

func TestForceRescanRefusesEmptyReplacementWithSystemDirectories(t *testing.T) {
	root := filepath.Join(t.TempDir(), "mount")
	idx := NewIndex(t.TempDir())
	writeFile(t, filepath.Join(root, "Rain", "01.mkv"))
	v, err := idx.View(t.Context(), Shows, root)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(root, root+"-offline"); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "lost+found"), 0755); err != nil {
		t.Fatal(err)
	}
	next, _, err := idx.Refresh(t.Context(), Shows, root, true, nil)
	if !errors.Is(err, ErrReplaced) || next != v {
		t.Fatal("lost good inventory when mount was replaced", err)
	}
	writeFile(t, filepath.Join(root, "New", "02.mkv"))
	if _, err := idx.Verify(t.Context(), Shows, root); !errors.Is(err, ErrReplaced) || idx.Last(Shows, root) != v {
		t.Fatal("verifying a manual action silently accepted a different volume", err)
	}
	next, _, err = idx.Refresh(t.Context(), Shows, root, true, nil)
	if err != nil || next == v || next.Episodes != 1 {
		t.Fatal("full rescan did not accept verified populated mount", err)
	}
}
