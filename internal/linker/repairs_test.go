package linker

import (
	"os"
	"path/filepath"
	"testing"

	"link-anime/internal/database"
	"link-anime/internal/models"
)

func repairFixture(t *testing.T) (Roots, HistoryFile) {
	t.Helper()
	r := testLibrary(t)
	video(t, r.Downloads, "Original/Show.S02E01.mkv")
	_, files := runBatch(t, r, models.LinkRequest{Source: "Original", Name: "Show", Type: "series", Season: 1})
	return r, files[0]
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func repairHealth(t *testing.T, r Roots) Health {
	t.Helper()
	h, err := r.CheckHealth()
	must(t, err)
	return h
}

func applyReviewed(t *testing.T, r Roots, req RepairRequest) *RepairPlan {
	t.Helper()
	p, err := r.PreviewRepair(req)
	must(t, err)
	req.Revision = p.Revision
	result, err := r.ApplyRepair(req)
	must(t, err)
	if result.Revision != p.Revision {
		t.Fatal(result)
	}
	return result
}

func undoLatest(t *testing.T, r Roots) {
	t.Helper()
	a := repairHealth(t, r).Repairs[0]
	applyReviewed(t, r, RepairRequest{FileID: a.FileID, Action: "undo", RepairID: a.ID})
}

func TestRepairReconnectMoveAndUndo(t *testing.T) {
	r, f := repairFixture(t)
	_, err := database.DB.Exec("UPDATE linked_files SET identity=''")
	must(t, err)
	actual := filepath.Join(r.Downloads, "renamed.mkv")
	must(t, os.Rename(f.SourcePath, actual))
	copy := video(t, r.Downloads, "Similar/Show.S02E01.mkv")
	link := filepath.Join(r.Downloads, "pointer.mkv")
	must(t, os.Symlink(actual, link))
	h := repairHealth(t, r)
	row := h.Files[0]
	if row.Status != "missing-source" || len(row.Candidates) != 1 || row.Candidates[0] != actual || row.FilenameSeason == nil || *row.FilenameSeason != 2 {
		t.Fatal(row)
	}
	req := RepairRequest{FileID: f.ID, Action: "reconnect"}
	for _, src := range []string{copy, link, f.FilePath, r.Downloads + "/missing/../renamed.mkv"} {
		req.Source = src
		if _, err := r.PreviewRepair(req); err == nil {
			t.Fatal("unsafe candidate", src)
		}
	}
	req.Source = actual
	applyReviewed(t, r, req)
	first := repairHealth(t, r).Repairs[0]
	n := 2
	must(t, os.MkdirAll(filepath.Join(r.Shows, "Correct/S02"), 0755))
	move := RepairRequest{FileID: f.ID, Action: "move", Season: &n, Name: "Correct"}
	plan := applyReviewed(t, r, move)
	sources, err := GetLinkedSourceDirs(r.Downloads)
	must(t, err)
	entry := sources["renamed.mkv"]
	if entry.ShowName != "Correct" || entry.Season == nil || *entry.Season != 2 {
		t.Fatal(sources)
	}
	if plan.NewPath != filepath.Join(r.Shows, "Correct/S02/Show.S02E01.mkv") || videoIdentity(r.Shows, plan.NewPath) != videoIdentity(r.Downloads, actual) {
		t.Fatal(plan)
	}
	if _, err := os.Stat(f.FilePath); !os.IsNotExist(err) {
		t.Fatal("old link left behind")
	}
	if _, err := r.PreviewRepair(RepairRequest{FileID: f.ID, Action: "undo", RepairID: first.ID}); err == nil {
		t.Fatal("undo out of order")
	}
	undoLatest(t, r)
	undoLatest(t, r)
	h = repairHealth(t, r)
	if len(h.Repairs) != 0 || h.Files[0].FilePath != f.FilePath || h.Files[0].SourcePath != f.SourcePath || h.Files[0].Status != "missing-source" {
		t.Fatal(h)
	}
}

func TestRestoreArchiveAndUndo(t *testing.T) {
	r, f := repairFixture(t)
	must(t, os.Remove(f.FilePath))
	req := RepairRequest{FileID: f.ID, Action: "restore"}
	if _, err := r.ApplyRepair(req); err == nil {
		t.Fatal("missing preview accepted")
	}
	preview, err := r.PreviewRepair(req)
	must(t, err)
	req.Revision = preview.Revision
	must(t, os.WriteFile(f.SourcePath, []byte("updated"), 0644))
	if _, err = r.ApplyRepair(req); err == nil {
		t.Fatal("changed download accepted")
	}
	applyReviewed(t, r, req)
	if repairHealth(t, r).Files[0].Status != "linked" {
		t.Fatal("missing hardlink")
	}
	undoLatest(t, r)
	alias := filepath.Join(r.Shows, "new-location.mkv")
	must(t, os.Link(f.SourcePath, alias))
	if _, err = r.PreviewRepair(req); err == nil {
		t.Fatal("would duplicate existing library video")
	}
	if links := repairHealth(t, r).Files[0].OtherLinks; len(links) != 1 || links[0] != alias {
		t.Fatal(links)
	}
	must(t, os.Remove(f.SourcePath))
	if repairHealth(t, r).Files[0].Status != "missing-both" {
		t.Fatal("expected orphan")
	}
	applyReviewed(t, r, RepairRequest{FileID: f.ID, Action: "archive"})
	if repairHealth(t, r).Checked != 0 {
		t.Fatal("archive still active")
	}
	undoLatest(t, r)
	if repairHealth(t, r).Checked != 1 || videoIdentity(r.Shows, alias) == "" {
		t.Fatal("archive altered disk")
	}
}

func TestRepairMoveRejectsConflictsAndRollsBack(t *testing.T) {
	r, f := repairFixture(t)
	n := 2
	req := RepairRequest{FileID: f.ID, Action: "move", Name: "../escape", Season: &n}
	if _, err := r.PreviewRepair(req); err == nil {
		t.Fatal("traversal")
	}
	must(t, os.Symlink(r.Downloads, filepath.Join(r.Shows, "alias")))
	req.Name = "alias"
	if _, err := r.PreviewRepair(req); err == nil {
		t.Fatal("symlink")
	}
	req.Name = "New"
	p, err := r.PreviewRepair(req)
	must(t, err)
	req.Revision = p.Revision
	conflict := video(t, r.Shows, "New/Season 2/Show.S02E01.mkv")
	if _, err := r.ApplyRepair(req); err == nil || videoIdentity(r.Shows, conflict) == "" {
		t.Fatal("overwritten destination")
	}
	req.Name = "Elsewhere"
	_, err = database.DB.Exec(`CREATE TRIGGER reject_directory BEFORE INSERT ON link_directories BEGIN SELECT RAISE(FAIL,'directory rejected'); END;`)
	must(t, err)
	p, err = r.PreviewRepair(req)
	must(t, err)
	req.Revision = p.Revision
	if _, err = r.ApplyRepair(req); err == nil {
		t.Fatal("expected database error")
	}
	h := repairHealth(t, r)
	if len(h.Repairs) != 0 || h.Files[0].Status != "linked" || h.Files[0].FilePath != f.FilePath {
		t.Fatal(h)
	}
	if _, err = os.Stat(filepath.Join(r.Shows, req.Name)); !os.IsNotExist(err) {
		t.Fatal("failed repair left a new path")
	}
}

func TestHealthNeverResurrectsPreviousOwner(t *testing.T) {
	r, f := repairFixture(t)
	_, err := database.DB.Exec("INSERT INTO linked_files(history_id,file_path,source_path,undone) VALUES(?,?,?,1)", f.HistoryID, f.FilePath, f.SourcePath)
	must(t, err)
	if repairHealth(t, r).Checked != 0 {
		t.Fatal("older history became current")
	}
	if _, err = r.PreviewRepair(RepairRequest{FileID: f.ID, Action: "archive"}); err == nil {
		t.Fatal("superseded row accepted")
	}
}

func TestRestoreUsesRecordedIdentityAndWarnsForLegacyFiles(t *testing.T) {
	r, f := repairFixture(t)
	must(t, os.Remove(f.FilePath))
	must(t, os.Rename(f.SourcePath, f.SourcePath+".bak"))
	must(t, os.WriteFile(f.SourcePath, []byte("different"), 0644))
	req := RepairRequest{FileID: f.ID, Action: "restore"}
	if _, err := r.PreviewRepair(req); err == nil {
		t.Fatal("replacement download accepted")
	}
	_, err := database.DB.Exec("UPDATE linked_files SET identity=''")
	must(t, err)
	if _, err = r.PreviewRepair(req); err == nil {
		t.Fatal("different legacy download size accepted")
	}
	must(t, os.Rename(f.SourcePath+".bak", f.SourcePath))
	p := applyReviewed(t, r, req)
	if p.Warning == "" {
		t.Fatal("missing legacy warning")
	}
	a := repairHealth(t, r).Repairs[0]
	must(t, os.Remove(f.FilePath))
	replacement := video(t, r.Downloads, "other.mkv")
	must(t, os.Link(replacement, f.FilePath))
	if _, err := r.PreviewRepair(RepairRequest{FileID: f.ID, Action: "undo", RepairID: a.ID}); err == nil {
		t.Fatal("unsafe undo of replacement")
	}
}

func TestArchiveLegacyRecordWithoutSource(t *testing.T) {
	r, f := repairFixture(t)
	_, err := database.DB.Exec("UPDATE linked_files SET source_path='', identity=''")
	must(t, err)
	archive := RepairRequest{FileID: f.ID, Action: "archive"}
	if _, err = r.PreviewRepair(archive); err == nil {
		t.Fatal("archiving existing file")
	}
	must(t, os.Remove(f.FilePath))
	if _, err = r.PreviewRepair(RepairRequest{FileID: f.ID, Action: "restore"}); err == nil {
		t.Fatal("missing source accepted")
	}
	applyReviewed(t, r, archive)
	undoLatest(t, r)
	if repairHealth(t, r).Checked != 1 || videoIdentity(r.Downloads, f.SourcePath) == "" {
		t.Fatal("legacy archive lost link or download")
	}
}
