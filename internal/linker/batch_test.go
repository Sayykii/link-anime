package linker

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"link-anime/internal/database"
	"link-anime/internal/models"
)

func testLibrary(t *testing.T) Roots {
	t.Helper()
	dir := t.TempDir()
	if err := database.Init(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(database.Close)
	r := Roots{filepath.Join(dir, "downloads"), filepath.Join(dir, "shows"), filepath.Join(dir, "movies")}
	for _, p := range []string{r.Downloads, r.Shows, r.Movies} {
		if err := os.Mkdir(p, 0755); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

func video(t *testing.T, root, name string) string {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(name), 0644); err != nil {
		t.Fatal(err)
	}
	return path
}

func runBatch(t *testing.T, r Roots, items ...models.LinkRequest) (string, []HistoryFile) {
	t.Helper()
	plan := Preview(items, r.Downloads, r.Shows, r.Movies)
	batch, err := Execute(items, plan.Revision, r.Downloads, r.Shows, r.Movies, nil)
	if err != nil {
		t.Fatal(err)
	}
	files, err := r.BatchFiles(batch.ID)
	if err != nil || len(files) == 0 {
		t.Fatal(files, err)
	}
	for _, f := range files {
		if f.Status != "linked" {
			t.Fatal(f)
		}
	}
	return batch.ID, files
}

func TestUndoAlternateRequiresTwoDistinctIntactHardlinks(t *testing.T) {
	r := testLibrary(t)
	makeLink := func(name string) ReviewedLink {
		t.Helper()
		batch, files := runBatch(t, r, models.LinkRequest{Source: name, Type: "series", Name: "Rain", Season: 1})
		f := files[0]
		info, err := os.Stat(f.FilePath)
		if err != nil {
			t.Fatal(err)
		}
		return ReviewedLink{ID: f.ID, Batch: batch, Path: f.FilePath, Source: f.SourcePath, Size: info.Size()}
	}
	first := video(t, r.Downloads, "a.mkv")
	video(t, r.Downloads, "b.mkv")
	if err := os.Link(first, filepath.Join(r.Downloads, "another.mkv")); err != nil {
		t.Fatal(err)
	}
	keep := makeLink("a.mkv")
	alt := makeLink("b.mkv")
	alias := makeLink("another.mkv")
	if err := r.UndoAlternate(keep, alias); err == nil {
		t.Fatal("allowed two paths to one inode")
	}
	stale := keep
	stale.Size++
	if err := r.UndoAlternate(stale, alt); err == nil {
		t.Fatal("allowed changed size")
	}
	if err := os.Remove(keep.Source); err != nil {
		t.Fatal(err)
	}
	if err := r.UndoAlternate(keep, alt); err == nil {
		t.Fatal("allowed missing source for preferred release")
	}
	for _, path := range []string{keep.Path, alt.Source, alt.Path, alias.Source, alias.Path} {
		if _, err := os.Stat(path); err != nil {
			t.Fatal("lost file after rejected request", err)
		}
	}
}

func TestBatchUndo(t *testing.T) {
	r := testLibrary(t)
	video(t, r.Downloads, "Pack/S01/01.mkv")
	video(t, r.Downloads, "Pack/S02/02.mkv")
	video(t, r.Downloads, "Film.mkv")
	batch, files := runBatch(t, r, models.LinkRequest{Source: "Pack", Name: "Show", Type: "series", SeasonMap: map[int]int{2: 3}}, models.LinkRequest{Source: "Film.mkv", Name: "Film", Type: "movie"})
	if len(files) != 3 || files[1].FilePath != filepath.Join(r.Shows, "Show/Season 3/02.mkv") {
		t.Fatal(files)
	}
	if entries, err := HistoryBatches(1); err != nil || len(entries) != 3 {
		t.Fatal(entries, err)
	}
	video(t, r.Downloads, "Next.mkv")
	other, next := runBatch(t, r, models.LinkRequest{Source: "Next.mkv", Name: "Next", Type: "movie"})
	if other == batch {
		t.Fatal("two sessions share an ID")
	}
	for _, invalid := range [][]int64{nil, {files[0].ID, next[0].ID}, {files[0].ID, files[0].ID}} {
		if _, err := r.Undo(batch, invalid); err == nil {
			t.Fatal("accepted invalid selection", invalid)
		}
	}
	result, err := r.Undo(batch, []int64{files[0].ID})
	if err != nil || result.Linked != 1 {
		t.Fatal(result, err)
	}
	current, err := r.BatchFiles(batch)
	if err != nil || current[0].Status != "undone" || current[1].Status != "linked" || current[2].Status != "linked" {
		t.Fatal(current, err)
	}
	result, err = r.Undo(batch, []int64{files[0].ID, files[1].ID, files[2].ID})
	if err != nil || result.Linked != 2 || result.Skipped != 1 {
		t.Fatal(result, err)
	}
	for _, f := range files {
		if _, err := os.Stat(f.SourcePath); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(f.FilePath); !os.IsNotExist(err) {
			t.Fatal(f, err)
		}
	}
	if _, err := os.Stat(next[0].FilePath); err != nil {
		t.Fatal(err)
	}
	if active, err := GetHistory(20); err != nil || len(active) != 1 || active[0].BatchID != other {
		t.Fatal(active, err)
	}
	if sources, err := GetLinkedSourceDirs(r.Downloads); err != nil || len(sources) != 1 {
		t.Fatal(sources, err)
	}
}

func TestUndoRechecksAndHealth(t *testing.T) {
	r := testLibrary(t)
	for _, n := range []string{"01", "02", "03", "04"} {
		video(t, r.Downloads, "Show/"+n+".mkv")
	}
	batch, files := runBatch(t, r, models.LinkRequest{Source: "Show", Name: "Show", Type: "series", Season: 1})
	if err := os.Remove(files[0].SourcePath); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(files[1].FilePath); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(files[2].FilePath); err != nil {
		t.Fatal(err)
	}
	replacement := video(t, r.Downloads, "replacement.mkv")
	if err := os.Link(replacement, files[1].FilePath); err != nil {
		t.Fatal(err)
	}
	video(t, r.Shows, "Show/S01/orphan.mkv")
	report, err := r.CheckHealth()
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]bool{}
	for _, issue := range report.Issues {
		kinds[issue.Kind] = true
	}
	for _, kind := range []string{"missing-source", "replaced", "missing-link", "duplicate-season", "untracked"} {
		if !kinds[kind] {
			t.Fatal(report)
		}
	}
	result, err := r.Undo(batch, []int64{files[0].ID, files[1].ID, files[2].ID, files[3].ID})
	if err != nil || result.Skipped != 3 || result.Linked != 1 {
		t.Fatal(result, err)
	}
	for _, f := range files[:2] {
		if _, err := os.Stat(f.FilePath); err != nil {
			t.Fatal(err)
		}
	}
	if active, err := GetHistory(5); err != nil || len(active) != 1 || active[0].Undone != 1 {
		t.Fatal(active, err)
	}
}

func TestBatchConflictsAndChangedPreview(t *testing.T) {
	r := testLibrary(t)
	a := video(t, r.Downloads, "a/01.mkv")
	b := video(t, r.Downloads, "b/01.mkv")
	items := []models.LinkRequest{{Source: "a", Name: "Show", Type: "series"}, {Source: "b", Name: "Show", Type: "series"}}
	preview := func() *models.LinkBatch { return Preview(items, r.Downloads, r.Shows, r.Movies) }
	exec := func(plan *models.LinkBatch) error {
		_, err := Execute(items, plan.Revision, r.Downloads, r.Shows, r.Movies, nil)
		return err
	}
	plan := preview()
	if plan.Results[0].Conflicts != 1 || plan.Results[1].Linked != 0 || !errors.Is(exec(plan), ErrBlocked) {
		t.Fatal(plan)
	}
	items[1].Season = 1
	plan = preview()
	target := plan.Results[0].Files[0]
	if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(b, target); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(exec(plan), ErrChanged) {
		t.Fatal("stale preview accepted")
	}
	plan = preview()
	if plan.Results[0].Details[0].Status != "conflict" || !errors.Is(exec(plan), ErrBlocked) {
		t.Fatal(plan)
	}
	if _, err := os.Stat(plan.Results[1].Files[0]); !os.IsNotExist(err) {
		t.Fatal("partial batch written")
	}
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(a, target); err != nil {
		t.Fatal(err)
	}
	plan = preview()
	if plan.Results[0].Skipped != 1 || plan.Results[0].Details[0].Status != "same" {
		t.Fatal(plan)
	}
	_, files := runBatch(t, r, items...)
	if len(files) != 1 || files[0].FilePath == target {
		t.Fatal("pre-existing link included in undo")
	}
}

func TestMappingAndWriteFailure(t *testing.T) {
	r := testLibrary(t)
	req := models.LinkRequest{Source: "[Team] Title S02E03.mkv", Type: "series", Name: "Other", Season: 4, Remember: true}
	video(t, r.Downloads, req.Source)
	plan := Preview([]models.LinkRequest{req}, r.Downloads, r.Shows, r.Movies)
	if m, _ := Mappings(); len(m) != 0 {
		t.Fatal("preview saved mapping")
	}
	if _, err := database.DB.Exec("CREATE TRIGGER simulate_error BEFORE INSERT ON linked_files BEGIN SELECT RAISE(FAIL,'blocked'); END"); err != nil {
		t.Fatal(err)
	}
	if _, err := Link(req, r.Downloads, r.Shows, r.Movies, nil); err == nil {
		t.Fatal("expected write error")
	}
	for _, path := range []string{plan.Results[0].Files[0], filepath.Join(r.Shows, "Other")} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatal("untracked path left behind", path)
		}
	}
	if _, err := database.DB.Exec("DROP TRIGGER simulate_error"); err != nil {
		t.Fatal(err)
	}
	runBatch(t, r, req)
	m, err := Mappings()
	if err != nil || len(m) != 1 || m[0].SourceKind != "series" || m[0].Title != "title" || m[0].SourceSeason != 2 || m[0].Name != "Other" || m[0].Season != 4 {
		t.Fatal(m, err)
	}
	if err := ForgetMapping("title", 2, "series"); err != nil {
		t.Fatal(err)
	}
	if m, _ := Mappings(); len(m) != 0 {
		t.Fatal(m)
	}
}

func TestUndoPreservesExistingAndNonemptyFolders(t *testing.T) {
	r := testLibrary(t)
	existing := filepath.Join(r.Shows, "Existing/Season 01")
	if err := os.MkdirAll(existing, 0755); err != nil {
		t.Fatal(err)
	}
	video(t, r.Downloads, "Episode.mkv")
	var items []models.LinkRequest
	for _, name := range []string{"New", "Existing", "Kept"} {
		items = append(items, models.LinkRequest{Source: "Episode.mkv", Type: "series", Name: name, Season: 1})
	}
	batch, files := runBatch(t, r, items...)
	sibling := video(t, r.Shows, "Kept/Season 1/another.mkv")
	result, err := r.Undo(batch, []int64{files[0].ID, files[1].ID, files[2].ID})
	if err != nil || result.Linked != 3 {
		t.Fatal(result, err)
	}
	if _, err := os.Stat(filepath.Join(r.Shows, "New")); !os.IsNotExist(err) {
		t.Fatal("empty app-created folder left behind", err)
	}
	for _, path := range []string{existing, sibling, r.Shows, filepath.Join(r.Downloads, "Episode.mkv")} {
		if _, err := os.Stat(path); err != nil {
			t.Fatal(err)
		}
	}
}

func TestMappingKindsAreIndependent(t *testing.T) {
	r := testLibrary(t)
	video(t, r.Downloads, "Example.mkv")
	video(t, r.Downloads, "Example - 01.mkv")
	video(t, r.Downloads, "Example/S01/01.mkv")
	runBatch(t, r,
		models.LinkRequest{Source: "Example.mkv", Type: "movie", Name: "Film", Remember: true},
		models.LinkRequest{Source: "Example - 01.mkv", Type: "series", Name: "Show", Season: 2, Remember: true},
		models.LinkRequest{Source: "Example", Type: "series", Name: "Pack", SeasonMap: map[int]int{1: 5}, Remember: true},
	)
	mappings, err := Mappings()
	if err != nil || len(mappings) != 3 {
		t.Fatal(mappings, err)
	}
	byKind := map[string]Mapping{}
	for _, m := range mappings {
		if m.Title != "example" || m.SourceSeason != -1 {
			t.Fatal(m)
		}
		byKind[m.SourceKind] = m
	}
	if byKind["movie"].Name != "Film" || byKind["series"].Season != 2 || byKind["pack"].SeasonMap[1] != 5 {
		t.Fatal(mappings)
	}
	if err := ForgetMapping("example", -1, "pack"); err != nil {
		t.Fatal(err)
	}
	if m, err := Mappings(); err != nil || len(m) != 2 {
		t.Fatal(m, err)
	}
}

func TestLegacyMigration(t *testing.T) {
	dir := t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(dir, "link-anime.db"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`CREATE TABLE history(id INTEGER PRIMARY KEY, timestamp DATETIME DEFAULT CURRENT_TIMESTAMP, media_type TEXT, show_name TEXT,season INTEGER,file_count INTEGER,total_size INTEGER,dest_path TEXT,source TEXT);
 CREATE TABLE linked_files(id INTEGER PRIMARY KEY,history_id INTEGER,file_path TEXT,source_path TEXT);
 INSERT INTO history(id,media_type,show_name,file_count,total_size,dest_path,source) VALUES(1,'series','A',1,5,'/dest','a'),(2,'series','B',1,6,'/dest','b');
 INSERT INTO linked_files VALUES(1,1,'/dest/a.mkv','');`)
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	for i := 0; i < 2; i++ {
		if err := database.Init(dir); err != nil {
			t.Fatal(err)
		}
		entries, err := HistoryBatches(2)
		if err != nil || len(entries) != 2 || entries[0].BatchID != "legacy-2" || entries[1].BatchID != "legacy-1" {
			t.Fatal(entries, err)
		}
		files, err := (Roots{}).BatchFiles("legacy-1")
		if err != nil || len(files) != 1 || files[0].Status != "unverified" {
			t.Fatal(files, err)
		}
		database.Close()
	}
}

func TestPreviewAndSafetyCopyCannotCrossMounts(t *testing.T) {
	r := testLibrary(t)
	video(t, r.Downloads, "Rain/01.mkv")
	video(t, r.Downloads, "Rain/02.mkv")
	items := []models.LinkRequest{{Name: "Rain", Source: "Rain", Type: "series", Season: 1}}
	old := Preview(items, r.Downloads, r.Shows, r.Movies)
	if err := os.Rename(r.Shows, r.Shows+"-first"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(r.Shows, 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := Execute(items, old.Revision, r.Downloads, r.Shows, r.Movies, nil); !errors.Is(err, ErrChanged) {
		t.Fatal("approved a different destination volume", err)
	}
	fresh := Preview(items, r.Downloads, r.Shows, r.Movies)
	_, err := ExecuteProtected(items, fresh.Revision, r.Downloads, r.Shows, r.Movies, nil, func() error {
		return os.Rename(r.Shows, r.Shows+"-disconnected")
	})
	if !errors.Is(err, ErrChanged) {
		t.Fatal("did not abort after lost mount", err)
	}
	if _, err := os.Stat(r.Shows); !os.IsNotExist(err) {
		t.Fatal("recreated mount root", err)
	}
	if err := (createdDirs{}).ensure(r.Shows, filepath.Join(r.Shows, "Rain")); err == nil {
		t.Fatal("created path above library")
	}
	if _, err := os.Stat(r.Shows); !os.IsNotExist(err) {
		t.Fatal("recreated after missing root", err)
	}
}
