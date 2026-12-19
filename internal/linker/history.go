package linker

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"link-anime/internal/database"
	"link-anime/internal/models"
	"link-anime/internal/scanner"
)

type Roots struct {
	Downloads, Shows, Movies string
}

type HistoryFile struct {
	models.LinkedFile
	BatchID    string `json:"batchId"`
	Status     string `json:"status"`
	identity   string
	undone     bool
	superseded bool
}

func (r Roots) LibraryPath(path string) bool {
	return within(r.Shows, path) || within(r.Movies, path)
}

func (r Roots) status(f HistoryFile) string {
	status, _ := r.VerifyLink(f)
	return status
}

// VerifyLink checks both sides and the recorded inode and returns the
// library file's live size, or -1 if it cannot be identified safely.
func (r Roots) VerifyLink(f HistoryFile) (string, int64) {
	if f.undone {
		return "undone", -1
	}
	if f.superseded {
		return "replaced", -1
	}
	if !r.LibraryPath(f.FilePath) {
		return "unverified", -1
	}
	dest, err := os.Lstat(f.FilePath)
	if os.IsNotExist(err) {
		return "missing-link", -1
	}
	if err != nil || !dest.Mode().IsRegular() {
		return "unverified", -1
	}
	if f.identity != "" && f.identity != identity(dest) {
		return "replaced", dest.Size()
	}
	if f.SourcePath == "" || f.SourcePath == f.FilePath || !within(r.Downloads, f.SourcePath) {
		return "unverified", dest.Size()
	}
	src, err := os.Lstat(f.SourcePath)
	if os.IsNotExist(err) {
		return "missing-source", dest.Size()
	}
	if err != nil || !src.Mode().IsRegular() {
		return "unverified", dest.Size()
	}
	if !os.SameFile(src, dest) {
		return "mismatch", dest.Size()
	}
	if dest.Sys().(*syscall.Stat_t).Nlink < 2 {
		return "unverified", dest.Size()
	}
	return "linked", dest.Size()
}

func historyFiles(batch string) ([]HistoryFile, error) {
	rows, err := database.DB.Query(`SELECT f.id,f.history_id,f.file_path,f.source_path,f.identity,f.undone,h.batch_id,
  EXISTS(SELECT 1 FROM linked_files later WHERE later.file_path=f.file_path AND later.id>f.id)
  FROM linked_files f JOIN history h ON h.id=f.history_id
  WHERE h.batch_id=? ORDER BY f.id`, batch)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	files := []HistoryFile{}
	for rows.Next() {
		var f HistoryFile
		if err := rows.Scan(&f.ID, &f.HistoryID, &f.FilePath, &f.SourcePath, &f.identity, &f.undone, &f.BatchID, &f.superseded); err != nil {
			return nil, err
		}
		files = append(files, f)
	}
	return files, rows.Err()
}

func (r Roots) BatchFiles(batch string) ([]HistoryFile, error) {
	files, err := historyFiles(batch)
	if err != nil {
		return nil, err
	}
	for i := range files {
		files[i].Status = r.status(files[i])
	}
	return files, nil
}

// Undo removes only the reviewed IDs. There is deliberately no wildcard
// when the selection is empty or the client sends a stale batch ID.
func (r Roots) Undo(batch string, ids []int64) (*models.LinkResult, error) {
	if batch == "" || len(ids) == 0 {
		return nil, errors.New("select at least one linked file")
	}
	operations.Lock()
	defer operations.Unlock()
	return r.undoLocked(batch, ids)
}

// ReviewedLink describes one physical link observed during an inspection.
type ReviewedLink struct {
	ID                  int64
	Batch, Path, Source string
	Size                int64
}

// UndoAlternate rechecks both versions under the same lock used by link,
// repair and undo. Never remove a link on the strength of Shoko IDs alone.
func (r Roots) UndoAlternate(keep, remove ReviewedLink) error {
	operations.Lock()
	defer operations.Unlock()
	check := func(want ReviewedLink) (os.FileInfo, error) {
		files, err := historyFiles(want.Batch)
		if err != nil {
			return nil, err
		}
		for _, f := range files {
			if f.ID == want.ID && f.FilePath == want.Path && f.SourcePath == want.Source && r.status(f) == "linked" {
				info, err := os.Lstat(f.FilePath)
				if err == nil && info.Mode().IsRegular() && info.Size() == want.Size {
					return info, nil
				}
			}
		}
		return nil, errors.New("a hardlink changed, refresh before comparing releases again")
	}
	first, err := check(keep)
	if err != nil {
		return err
	}
	second, err := check(remove)
	if err != nil {
		return err
	}
	if os.SameFile(first, second) {
		return errors.New("both paths lead to the same file")
	}
	result, err := r.undoLocked(remove.Batch, []int64{remove.ID})
	if err != nil {
		return err
	}
	if result.Linked != 1 {
		return errors.New("could not safely undo this link")
	}
	return nil
}

func (r Roots) undoLocked(batch string, ids []int64) (*models.LinkResult, error) {
	files, err := historyFiles(batch)
	if err != nil {
		return nil, err
	}
	selected := make(map[int64]HistoryFile)
	for _, file := range files {
		selected[file.ID] = file
	}
	seen := map[int64]bool{}
	for _, id := range ids {
		if _, ok := selected[id]; !ok || seen[id] {
			return nil, errors.New("invalid selection for this batch")
		}
		seen[id] = true
	}
	dirs := map[string]bool{}
	result := &models.LinkResult{BatchID: batch, Files: []string{}}
	for _, id := range ids {
		file := selected[id]
		// Recheck immediately before each removal, even after a successful preview.
		if r.status(file) != "linked" {
			result.Skipped++
			continue
		}
		if err := os.Remove(file.FilePath); err != nil {
			result.Failed++
			continue
		}
		result.Linked++
		result.Files = append(result.Files, file.FilePath)
		if _, err := database.DB.Exec("UPDATE linked_files SET undone=1 WHERE id=?", id); err != nil {
			return nil, err
		}
		dirs[filepath.Dir(file.FilePath)] = true
	}
	for dir := range dirs {
		r.prune(dir)
	}
	return result, nil
}

// Latest supports clients using the original undo-last endpoint.
func (r Roots) Latest() (*models.HistoryEntry, *models.UnlinkPreview, []int64, error) {
	entries, err := GetHistory(1)
	if err != nil {
		return nil, nil, nil, err
	}
	if len(entries) == 0 {
		return nil, nil, nil, errors.New("no history entries to undo")
	}
	entry := entries[0]
	files, err := r.BatchFiles(entry.BatchID)
	if err != nil {
		return nil, nil, nil, err
	}
	preview := &models.UnlinkPreview{}
	var ids []int64
	for _, f := range files {
		if f.Status == "undone" {
			continue
		}
		ids = append(ids, f.ID)
		preview.TotalFiles++
		info := getFileSafety(f.FilePath)
		info.Safe = f.Status == "linked"
		if info.Safe {
			preview.SafeFiles = append(preview.SafeFiles, info)
		} else {
			preview.UnsafeFiles = append(preview.UnsafeFiles, info)
		}
	}
	return &entry, preview, ids, nil
}

type HealthIssue struct {
	Kind    string `json:"kind"`
	Path    string `json:"path"`
	Related string `json:"related,omitempty"`
	BatchID string `json:"batchId,omitempty"`
}
type CheckedFile struct {
	Recent bool `json:"-"`
	HistoryFile
	MediaType      string   `json:"mediaType"`
	Name           string   `json:"name"`
	Season         int      `json:"season"`
	FilenameSeason *int     `json:"filenameSeason,omitempty"`
	Candidates     []string `json:"candidates,omitempty"`
	OtherLinks     []string `json:"otherLinks,omitempty"`
}

type Health struct {
	Files   []CheckedFile  `json:"files"`
	Repairs []RepairRecord `json:"repairs"`
	Checked int            `json:"checked"`
	Issues  []HealthIssue  `json:"issues"`
}

// A file may have moved independently of its original history batch.
func linkDestination(path, kind string) (string, int) {
	dir := filepath.Dir(path)
	if kind == "series" {
		if n := scanner.LibrarySeasonNumber(filepath.Base(dir)); n >= 0 {
			return filepath.Base(filepath.Dir(dir)), n
		}
	}
	return filepath.Base(dir), -1
}

// RecordedFiles returns history only. Close the SQLite reader before
// verifying any paths on mounted storage. Scoped callers use VerifyLink
// after finding the subset that can belong to their series.
func RecordedFiles(ctx context.Context) ([]CheckedFile, error) {
	files := []CheckedFile{}
	rows, err := database.DB.QueryContext(ctx, `SELECT f.id,f.history_id,f.file_path,f.source_path,f.identity,h.batch_id,h.media_type,
    h.timestamp>=datetime('now','-15 minutes')
 FROM current_links f JOIN history h ON h.id=f.history_id ORDER BY f.id DESC`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var f CheckedFile
		if err := rows.Scan(&f.ID, &f.HistoryID, &f.FilePath, &f.SourcePath, &f.identity, &f.BatchID, &f.MediaType, &f.Recent); err != nil {
			rows.Close()
			return nil, err
		}
		files = append(files, f)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range files {
		f := &files[i]
		f.Name, f.Season = linkDestination(f.FilePath, f.MediaType)
		if f.Season >= 0 {
			if n, ok := scanner.FilenameSeason(filepath.Base(f.FilePath)); ok && n != f.Season {
				f.FilenameSeason = &n
			}
		}
	}
	return files, nil
}

// TrackedFiles verifies both paths of every current link without walking
// the download directories. Use it for full library health checks.
func (r Roots) TrackedFiles() ([]CheckedFile, error) {
	files, err := RecordedFiles(context.Background())
	if err != nil {
		return nil, err
	}
	for i := range files {
		files[i].Status = r.status(files[i].HistoryFile)
	}
	return files, nil
}

// CheckHealth is read-only. Report untracked videos separately because these
// may be intentional library imports rather than failed link operations.
func (r Roots) CheckHealth() (Health, error) {
	report := Health{Issues: []HealthIssue{}, Files: []CheckedFile{}}
	tracked := map[string]bool{}
	var err error
	report.Files, err = r.TrackedFiles()
	if err != nil {
		return report, err
	}
	report.Repairs, err = latestRepairs()
	if err != nil {
		return report, err
	}
	// Index only the files that need help. A matching name or size alone
	// must never qualify a replacement download.
	downloads, library := map[string][]int{}, map[string][]int{}
	for i := range report.Files {
		f := &report.Files[i]
		report.Checked++
		tracked[f.FilePath] = true
		switch f.Status {
		case "missing-source", "mismatch":
			if key := videoIdentity(r.rootFor(f.MediaType), f.FilePath); key != "" {
				downloads[key] = append(downloads[key], i)
			}
		case "missing-link":
			if key := videoIdentity(r.Downloads, f.SourcePath); key != "" {
				library[key] = append(library[key], i)
			} else if within(r.Downloads, f.SourcePath) {
				if _, err := os.Lstat(f.SourcePath); os.IsNotExist(err) {
					f.Status = "missing-both"
				}
			}
		}
		if f.Status != "linked" {
			report.Issues = append(report.Issues, HealthIssue{f.Status, f.FilePath, f.SourcePath, f.BatchID})
		}
	}
	if len(downloads) > 0 && r.Downloads != "" {
		filepath.WalkDir(r.Downloads, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				report.Issues = append(report.Issues, HealthIssue{Kind: "unreadable", Path: path})
				return nil
			}
			for _, i := range downloads[entryIdentity(d)] {
				f := &report.Files[i]
				if f.FilePath != path {
					f.Candidates = append(f.Candidates, path)
				}
			}
			return nil
		})
	}
	seasons := map[string]string{}
	for _, root := range []string{r.Shows, r.Movies} {
		if root == "" {
			continue
		}
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				report.Issues = append(report.Issues, HealthIssue{Kind: "unreadable", Path: path})
				return nil
			}
			if len(library) > 0 {
				for _, i := range library[entryIdentity(d)] {
					f := &report.Files[i]
					if f.SourcePath != path {
						f.OtherLinks = append(f.OtherLinks, path)
					}
				}
			}
			if d.IsDir() {
				if root == r.Shows && filepath.Dir(filepath.Dir(path)) == filepath.Clean(root) {
					if n := scanner.LibrarySeasonNumber(d.Name()); n >= 0 {
						key := fmt.Sprintf("%s/%d", filepath.Dir(path), n)
						if first, ok := seasons[key]; ok {
							report.Issues = append(report.Issues, HealthIssue{Kind: "duplicate-season", Path: path, Related: first})
						} else {
							seasons[key] = path
						}
					}
				}
			} else if scanner.IsVideo(d.Name()) && !tracked[path] && !strings.HasPrefix(d.Name(), ".") {
				report.Issues = append(report.Issues, HealthIssue{Kind: "untracked", Path: path})
			}
			return nil
		})
		if err != nil {
			return report, err
		}
	}
	return report, nil
}

func entryIdentity(d fs.DirEntry) string {
	if d.Type().IsRegular() && scanner.IsVideo(d.Name()) {
		if info, err := d.Info(); err == nil && info.Mode().IsRegular() {
			return identity(info)
		}
	}
	return ""
}
