package linker

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestUnlinkRejectsChangedSelectionAndLastCopy(t *testing.T) {
	r := testLibrary(t)
	src := video(t, r.Downloads, "01.mkv")
	folder := filepath.Join(r.Shows, "Rain")
	if err := os.Mkdir(folder, 0755); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(folder, "01.mkv")
	if err := os.Link(src, dest); err != nil {
		t.Fatal(err)
	}
	preview, err := UnlinkPreview(folder)
	if err != nil || len(preview.SafeFiles) != 1 || preview.Revision == "" {
		t.Fatal(preview, err)
	}
	if err := os.Remove(src); err != nil {
		t.Fatal(err)
	}
	if _, err := UnlinkReviewed(folder, true, preview.Revision); !errors.Is(err, ErrChanged) {
		t.Fatal("lost download copy after preview", err)
	}
	preview, err = UnlinkPreview(folder)
	if err != nil || len(preview.UnsafeFiles) != 1 {
		t.Fatal(preview, err)
	}
	newFile := video(t, r.Shows, "Rain/02.mkv")
	if _, err := UnlinkReviewed(folder, true, preview.Revision); !errors.Is(err, ErrChanged) {
		t.Fatal("removed a new file", err)
	}
	for _, path := range []string{dest, newFile} {
		if _, err := os.Stat(path); err != nil {
			t.Fatal(err)
		}
	}
}

func TestUnlinkChecksCopiesInSameFolderAndSkipsSymlinks(t *testing.T) {
	r := testLibrary(t)
	original := video(t, r.Shows, "Rain/01.mkv")
	folder := filepath.Dir(original)
	if err := os.Link(original, filepath.Join(folder, "02.mkv")); err != nil {
		t.Fatal(err)
	}
	outside := video(t, r.Movies, "Snow/01.mkv")
	shortcut := filepath.Join(folder, "03.mkv")
	if err := os.Symlink(outside, shortcut); err != nil {
		t.Fatal(err)
	}
	preview, err := UnlinkPreview(folder)
	if err != nil || len(preview.SafeFiles) != 1 || len(preview.UnsafeFiles) != 1 {
		t.Fatal(preview, err)
	}
	result, err := UnlinkReviewed(folder, false, preview.Revision)
	if err != nil || result.Linked != 1 || result.Skipped != 1 {
		t.Fatal(result, err)
	}
	preview, err = UnlinkPreview(folder)
	if err != nil || len(preview.UnsafeFiles) != 1 {
		t.Fatal(preview, err)
	}
	result, err = UnlinkReviewed(folder, true, preview.Revision)
	if err != nil || result.Linked != 1 {
		t.Fatal(result, err)
	}
	if _, err := os.Lstat(shortcut); err != nil {
		t.Fatal("changed a symlink", err)
	}
	if _, err := os.Stat(outside); err != nil {
		t.Fatal("changed a movie", err)
	}
	if _, err := UnlinkPreview(filepath.Join(folder, "unavailable")); err == nil {
		t.Fatal("missing folder looked empty")
	}
}
