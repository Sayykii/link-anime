package linker

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"

	"github.com/google/uuid"

	"link-anime/internal/database"
	"link-anime/internal/models"
	"link-anime/internal/scanner"
	"link-anime/internal/ws"
)

// Serialize app-initiated writes (including RSS) with the final preflight.
var operations sync.Mutex
var ErrChanged = errors.New("files or destinations changed since preview. Review the updated batch")
var ErrBlocked = errors.New("resolve the conflicts or failed previews before linking")

func validName(s string) bool {
	return strings.TrimSpace(s) != "" && s != "." && s != ".." && filepath.Base(s) == s && !strings.ContainsRune(s, 0)
}

// Reject symlinks below a configured root, including an existing destination
// directory. A missing suffix is allowed for directories yet to be created.
func within(root, path string) bool {
	if root == "" {
		return false
	}
	rel, err := filepath.Rel(root, path)
	if err != nil || !filepath.IsLocal(rel) || rel == "." {
		return false
	}
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		root = filepath.Join(root, part)
		info, err := os.Lstat(root)
		if os.IsNotExist(err) {
			return true
		}
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			return false
		}
	}
	return true
}

func identity(info os.FileInfo) string {
	stat := info.Sys().(*syscall.Stat_t)
	return fmt.Sprintf("%d:%d", stat.Dev, stat.Ino)
}

func inspect(src, dest string, season int) models.FilePlan {
	file := models.FilePlan{Source: src, Destination: dest, Season: season, Status: "ready"}
	info, err := os.Lstat(src)
	if err != nil || !info.Mode().IsRegular() {
		file.Status, file.Reason = "failed", "Source must be a readable regular file"
		return file
	}
	file.Size = info.Size()
	file.Identity = identity(info)
	existing, err := os.Lstat(dest)
	switch {
	case os.IsNotExist(err):
	case err != nil:
		file.Status, file.Reason = "failed", err.Error()
	case os.SameFile(info, existing):
		file.Status = "same"
	default:
		file.Status, file.Reason = "conflict", "A different file already uses this path"
	}
	return file
}

func planSource(req models.LinkRequest, downloads, shows, movies string) (models.LinkResult, error) {
	row := models.LinkResult{Files: []string{}}
	if !validName(req.Source) || !validName(req.Name) || req.Season < 0 || (req.Type != "movie" && req.Type != "series") {
		return row, fmt.Errorf("choose a valid source, folder name, media type and season")
	}
	source, err := resolveSource(req.Source, downloads)
	if err != nil {
		return row, err
	}
	if !within(downloads, source) {
		return row, fmt.Errorf("invalid download path")
	}
	info, err := os.Stat(source)
	if err != nil {
		return row, err
	}
	root := shows
	if req.Type == "movie" {
		root = movies
	}
	row.DestDir = filepath.Join(root, req.Name)
	add := func(src, dest string, season int) error {
		if !within(root, dest) {
			return fmt.Errorf("invalid library directory %s", dest)
		}
		if stat, err := os.Stat(dest); err == nil && !stat.IsDir() {
			return fmt.Errorf("%s is not a directory", dest)
		}
		files := []string{src}
		if info.IsDir() {
			entries, err := os.ReadDir(src)
			if err != nil {
				return err
			}
			files = nil
			for _, entry := range entries {
				if !entry.IsDir() && scanner.IsVideo(entry.Name()) {
					files = append(files, filepath.Join(src, entry.Name()))
				}
			}
		}
		for _, path := range files {
			if !scanner.IsVideo(path) {
				return fmt.Errorf("unsupported video format")
			}
			row.Details = append(row.Details, inspect(path, filepath.Join(dest, filepath.Base(path)), season))
		}
		return nil
	}
	var dirs map[int]string
	if req.Type == "series" && info.IsDir() {
		dirs = scanner.FindSeasonDirs(source)
	}
	if len(dirs) > 0 {
		seasons := make([]int, 0, len(dirs))
		for season := range dirs {
			seasons = append(seasons, season)
		}
		sort.Ints(seasons)
		for _, season := range seasons {
			target := season
			if n, ok := req.SeasonMap[season]; ok {
				target = n
			}
			if target < 0 {
				return row, fmt.Errorf("season must be zero or higher")
			}
			dest := scanner.SeasonDestination(row.DestDir, target)
			if err := add(dirs[season], dest, target); err != nil {
				return row, err
			}
		}
	} else {
		if req.Type == "series" {
			row.DestDir = scanner.SeasonDestination(row.DestDir, req.Season)
		}
		if err := add(source, row.DestDir, req.Season); err != nil {
			return row, err
		}
	}
	if len(row.Details) == 0 {
		return row, fmt.Errorf("no videos found for this destination type")
	}
	return row, nil
}

func summarize(row *models.LinkResult) {
	row.Linked, row.Failed, row.Skipped, row.Conflicts, row.Size = 0, 0, 0, 0, 0
	row.Files = []string{}
	if row.Error != "" {
		row.Failed++
		return
	}
	for _, f := range row.Details {
		switch f.Status {
		case "ready", "linked":
			row.Linked++
			row.Files = append(row.Files, f.Destination)
			row.Size += f.Size
		case "same":
			row.Skipped++
		case "conflict", "collision":
			row.Conflicts++
		default:
			row.Failed++
		}
	}
}

// Preview retains the source and every proposed target even for skips.
// The revision detects changes between review and execution, including a
// download being replaced in place by another release of the same size.
func Preview(items []models.LinkRequest, downloads, shows, movies string) *models.LinkBatch {
	batch, _ := preview(items, downloads, shows, movies)
	return batch
}

func preview(items []models.LinkRequest, downloads, shows, movies string) (*models.LinkBatch, map[string]os.FileInfo) {
	mounts := map[string]os.FileInfo{}
	batch := &models.LinkBatch{Results: make([]models.LinkResult, len(items))}
	targets := map[string]*models.FilePlan{}
	hash := fnv.New128a()
	enc := json.NewEncoder(hash)
	enc.Encode(items)
	for i, req := range items {
		row, err := planSource(req, downloads, shows, movies)
		// Include the live mount identities in the user's preview. A volume
		// replaced between preview and execution requires a fresh decision.
		target := shows
		if req.Type == "movie" {
			target = movies
		}
		for _, root := range []string{downloads, target} {
			if _, known := mounts[root]; known {
				continue
			}
			info, statErr := os.Stat(root)
			if statErr != nil || !info.IsDir() {
				if err == nil {
					err = errors.New("check library and download mounts before linking")
				}
				break
			}
			enc.Encode(identity(info))
			mounts[root] = info
		}
		if err != nil {
			row.Error = err.Error()
			row.Details = nil
		}
		batch.Results[i] = row
		for j := range row.Details {
			f := &row.Details[j]
			enc.Encode(f.Identity)
			if f.Status != "ready" {
				continue
			}
			if other, found := targets[f.Destination]; found {
				const reason = "Multiple files in this batch target the same path"
				other.Status, other.Reason = "collision", reason
				f.Status, f.Reason = "collision", reason
			} else {
				targets[f.Destination] = f
			}
		}
	}
	for i := range batch.Results {
		summarize(&batch.Results[i])
	}
	enc.Encode(batch.Results)
	batch.Revision = fmt.Sprintf("%x", hash.Sum(nil))
	return batch, mounts
}

// Link retains the single-source API for RSS, the userscript and older clients.
func Link(req models.LinkRequest, downloads, shows, movies string, hub *ws.Hub) (*models.LinkResult, error) {
	return LinkProtected(req, downloads, shows, movies, hub, nil)
}

func LinkProtected(req models.LinkRequest, downloads, shows, movies string, hub *ws.Hub, beforeBatch func() error) (*models.LinkResult, error) {
	items := []models.LinkRequest{req}
	if req.DryRun {
		result := Preview(items, downloads, shows, movies).Results[0]
		if result.Error != "" {
			return nil, errors.New(result.Error)
		}
		return &result, nil
	}
	batch, err := ExecuteProtected(items, "", downloads, shows, movies, hub, beforeBatch)
	if err != nil {
		return nil, err
	}
	return &batch.Results[0], nil
}

func Execute(items []models.LinkRequest, revision, downloads, shows, movies string, hub *ws.Hub) (*models.LinkBatch, error) {
	return ExecuteProtected(items, revision, downloads, shows, movies, hub, nil)
}

// Checkpoint inside the operation lock after the final preview, including
// single season packs received through the userscript or RSS.
func ExecuteProtected(items []models.LinkRequest, revision, downloads, shows, movies string, hub *ws.Hub, beforeBatch func() error) (*models.LinkBatch, error) {
	operations.Lock()
	defer operations.Unlock()
	batch, mounts := preview(items, downloads, shows, movies)
	if revision != "" && batch.Revision != revision {
		return nil, ErrChanged
	}
	total, ready := 0, 0
	for _, row := range batch.Results {
		if row.Error != "" {
			return nil, fmt.Errorf("%w: %s", ErrBlocked, row.Error)
		}
		if row.Failed+row.Conflicts > 0 {
			return nil, ErrBlocked
		}
		total += len(row.Details)
		for _, detail := range row.Details {
			if detail.Status == "ready" {
				ready++
			}
		}
	}
	if total == 0 {
		return nil, ErrBlocked
	}
	if beforeBatch != nil && ready > 0 && (ready > 1 || len(items) > 1) {
		if err := beforeBatch(); err != nil {
			return nil, err
		}
	}
	for path, before := range mounts {
		if current, err := os.Stat(path); err != nil || !os.SameFile(before, current) {
			return nil, ErrChanged
		}
	}
	batch.ID = uuid.NewString()
	var created []models.FilePlan
	dirs := createdDirs{}
	current := 0
	for i := range batch.Results {
		row := &batch.Results[i]
		for j := range row.Details {
			f := &row.Details[j]
			if f.Status == "ready" {
				root := shows
				if items[i].Type == "movie" {
					root = movies
				}
				if err := createLink(*f, downloads, root, dirs); err != nil {
					f.Status, f.Reason = "failed", err.Error()
				} else {
					f.Status = "linked"
					created = append(created, *f)
				}
			}
			current++
			if hub != nil {
				status := f.Status
				if status == "same" {
					status = "skipped"
				}
				hub.Broadcast(models.WSMessage{Type: "link:progress", Data: models.LinkProgress{File: filepath.Base(f.Source), Status: status, Current: current, Total: total, Revision: batch.Revision}})
			}
		}
		summarize(row)
		if row.Linked > 0 {
			row.BatchID = batch.ID
		}
	}
	dirs.discardEmpty()
	if len(created) == 0 {
		batch.ID = ""
	} else if err := recordBatch(batch, items, dirs); err != nil {
		// Never silently leave untracked links when SQLite rejects a write.
		for _, f := range created {
			if info, e := os.Lstat(f.Destination); e == nil && identity(info) == f.Identity && inspect(f.Source, f.Destination, f.Season).Status == "same" {
				if e = os.Remove(f.Destination); e != nil {
					err = errors.Join(err, e)
				}
			}
		}
		dirs.discardEmpty()
		return nil, fmt.Errorf("record link history: %w", err)
	}
	if len(created) > 0 {
		title := items[0].Name
		if len(items) > 1 {
			title = fmt.Sprintf("Linked a batch of %d downloads", len(items))
		}
		detail := fmt.Sprintf("%d new library links", len(created))
		if len(created) == 1 {
			detail = "1 new library link"
		}
		database.Record("link", batch.ID, title, detail, "/history", false)
	}
	for i, r := range batch.Results {
		if r.Failed > 0 {
			database.Record("link", "", items[i].Source, fmt.Sprintf("Files that could not be linked · %d", r.Failed), "/link", true)
		}
	}
	if hub != nil {
		for _, row := range batch.Results {
			hub.Broadcast(models.WSMessage{Type: "link:complete", Data: row})
		}
	}
	return batch, nil
}

func createLink(f models.FilePlan, downloads, root string, dirs createdDirs) error {
	if !within(downloads, f.Source) {
		return ErrChanged
	}
	info, err := os.Lstat(f.Source)
	if err != nil || identity(info) != f.Identity || !info.Mode().IsRegular() {
		return ErrChanged
	}
	if err = dirs.ensure(root, filepath.Dir(f.Destination)); err != nil {
		return err
	}
	// Link is exclusive. Never remove an existing destination to resolve a conflict.
	return os.Link(f.Source, f.Destination)
}

func recordBatch(batch *models.LinkBatch, items []models.LinkRequest, dirs createdDirs) error {
	tx, err := database.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for path, key := range dirs {
		if _, err := tx.Exec("INSERT OR REPLACE INTO link_directories(path,identity) VALUES(?,?)", path, key); err != nil {
			return err
		}
	}
	for i, row := range batch.Results {
		if row.Linked == 0 {
			continue
		}
		req := items[i]
		groups := map[int][]models.FilePlan{}
		var seasons []int
		for _, f := range row.Details {
			if f.Status != "linked" {
				continue
			}
			if len(groups[f.Season]) == 0 {
				seasons = append(seasons, f.Season)
			}
			groups[f.Season] = append(groups[f.Season], f)
		}
		for _, season := range seasons {
			files := groups[season]
			var size int64
			for _, file := range files {
				size += file.Size
			}
			result, err := tx.Exec(`INSERT INTO history(batch_id,media_type,show_name,season,file_count,total_size,dest_path,source)
				VALUES(?,?,?,?,?,?,?,?)`, batch.ID, req.Type, req.Name, sql.NullInt64{Int64: int64(season), Valid: req.Type == "series"}, len(files), size, filepath.Dir(files[0].Destination), req.Source)
			if err != nil {
				return err
			}
			id, err := result.LastInsertId()
			if err != nil {
				return err
			}
			for _, file := range files {
				// A previous file at this path was removed outside the app.
				if _, err = tx.Exec("UPDATE linked_files SET undone=1 WHERE file_path=? AND undone=0", file.Destination); err != nil {
					return err
				}
				if _, err = tx.Exec("INSERT INTO linked_files(history_id,file_path,source_path,identity) VALUES(?,?,?,?)", id, file.Destination, file.Source, file.Identity); err != nil {
					return err
				}
			}
		}
		if req.Remember && row.Failed == 0 {
			if err := remember(tx, req, row); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}
