package linker

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"link-anime/internal/database"
	"link-anime/internal/models"
	"link-anime/internal/scanner"
)

// getFileSafety checks the hardlink count of a file and returns safety info.
func getFileSafety(path string) models.FileSafetyInfo {
	info := models.FileSafetyInfo{Path: path}
	var stat syscall.Stat_t
	if err := syscall.Stat(path, &stat); err != nil {
		// Can't stat — treat as unsafe
		info.Nlink = 1
		info.Safe = false
		return info
	}
	info.Nlink = stat.Nlink
	info.Safe = stat.Nlink > 1
	return info
}

type removal struct {
	name string
	info os.FileInfo
	safe bool
}

// Open one directory for the whole operation, including the final checks.
// WalkDir does not follow symlinks. A partial walk is never a valid preview.
func openUnlink(dir string) (*os.Root, error) {
	info, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, ErrChanged
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	if current, err := root.Lstat("."); err != nil || !os.SameFile(info, current) {
		root.Close()
		return nil, ErrChanged
	}
	return root, nil
}

func inspectUnlink(root *os.Root) (*models.UnlinkPreview, []removal, error) {
	preview := &models.UnlinkPreview{}
	var files []removal
	seen := make(map[string]uint64)
	hash := fnv.New128a()
	enc := json.NewEncoder(hash)
	err := fs.WalkDir(root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if name != "." && (d.IsDir() || !scanner.IsVideo(d.Name())) {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		key := identity(info)
		if name == "." {
			return enc.Encode([]string{root.Name(), key})
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		count := info.Sys().(*syscall.Stat_t).Nlink
		// Two paths in this selection can be the only names for one inode.
		// Reserve the last one for explicit last-copy confirmation.
		seen[key]++
		safety := models.FileSafetyInfo{Path: filepath.Join(root.Name(), name), Nlink: count, Safe: count > seen[key]}
		if safety.Safe {
			preview.SafeFiles = append(preview.SafeFiles, safety)
		} else {
			preview.UnsafeFiles = append(preview.UnsafeFiles, safety)
		}
		files = append(files, removal{name, info, safety.Safe})
		return enc.Encode([]any{name, key, info.Size(), info.ModTime().UnixNano(), count})
	})
	if err != nil {
		return nil, nil, err
	}
	preview.TotalFiles = len(files)
	preview.Revision = fmt.Sprintf("%x", hash.Sum(nil))
	return preview, files, nil
}

func UnlinkPreview(dir string) (*models.UnlinkPreview, error) {
	root, err := openUnlink(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	preview, _, err := inspectUnlink(root)
	return preview, err
}

// UnlinkReviewed binds last-copy approval to the exact live selection.
// Older safe-only clients may omit the revision and still get all live checks.
func UnlinkReviewed(dir string, force bool, revision string) (*models.LinkResult, error) {
	operations.Lock()
	defer operations.Unlock()

	root, err := openUnlink(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	preview, files, err := inspectUnlink(root)
	if err != nil {
		return nil, err
	}
	if (force || revision != "") && preview.Revision != revision {
		return nil, ErrChanged
	}
	result := &models.LinkResult{DestDir: dir}
	for _, file := range files {
		if !file.safe && !force {
			result.Skipped++
			continue
		}
		current, err := root.Lstat(file.name)
		if err != nil || !current.Mode().IsRegular() || !os.SameFile(file.info, current) ||
			current.Size() != file.info.Size() || !current.ModTime().Equal(file.info.ModTime()) ||
			file.safe && current.Sys().(*syscall.Stat_t).Nlink < 2 {
			result.Skipped++
			continue
		}
		if err := root.Remove(file.name); err != nil {
			result.Failed++
			continue
		}
		path := filepath.Join(dir, file.name)
		result.Linked++
		result.Files = append(result.Files, path)
		if database.DB != nil {
			if _, err := database.DB.Exec("UPDATE linked_files SET undone=1 WHERE file_path=? AND undone=0", path); err != nil {
				return result, err
			}
		}
	}
	if result.Linked > 0 {
		if info, err := root.Lstat("."); err == nil {
			if live, err := os.Lstat(dir); err == nil && os.SameFile(info, live) {
				cleanEmptyDirs(dir)
			}
		}
	}
	return result, nil
}

// GetHistory returns recent history entries.
func GetHistory(limit int) ([]models.HistoryEntry, error) {
	return history(` WHERE reverted < file_count ORDER BY id DESC LIMIT ?`, limit)
}

// HistoryBatches limits complete groups, never rows within a group.
func HistoryBatches(limit int) ([]models.HistoryEntry, error) {
	return history(` WHERE batch_id IN (SELECT batch_id FROM history GROUP BY batch_id ORDER BY MAX(id) DESC LIMIT ?)
		ORDER BY id DESC`, limit)
}

func history(clause string, limit int) ([]models.HistoryEntry, error) {
	rows, err := database.DB.Query(`SELECT id, timestamp, media_type, show_name, season, file_count, total_size, dest_path, source, batch_id,
		 (SELECT COUNT(*) FROM linked_files WHERE history_id=history.id AND undone=1) AS reverted
		 FROM history`+clause, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	entries := []models.HistoryEntry{}
	for rows.Next() {
		var e models.HistoryEntry
		var seasonVal sql.NullInt64
		err := rows.Scan(&e.ID, &e.Timestamp, &e.MediaType, &e.ShowName, &seasonVal,
			&e.FileCount, &e.TotalSize, &e.DestPath, &e.Source, &e.BatchID, &e.Undone)
		if err != nil {
			return nil, err
		}
		if seasonVal.Valid {
			s := int(seasonVal.Int64)
			e.Season = &s
		}
		entries = append(entries, e)
	}

	return entries, rows.Err()
}

// GetLinkedSourceDirs returns a map of download item names that have been linked,
// along with the associated history entry info. Uses two strategies:
// 1. Extract download dir names from linked_files.source_path (most accurate)
// 2. Fall back to history.source name (for older entries with empty source_path)
func GetLinkedSourceDirs(downloadDir string) (map[string]LinkedSourceEntry, error) {
	result := make(map[string]LinkedSourceEntry)

	// Strategy 1: from linked_files source paths
	rows, err := database.DB.Query(`
		SELECT lf.source_path, lf.file_path, h.id, h.media_type
		FROM current_links lf
		JOIN history h ON h.id = lf.history_id
		WHERE lf.source_path != ''
		ORDER BY h.id DESC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var sourcePath, path string
		var entry LinkedSourceEntry
		if err := rows.Scan(&sourcePath, &path, &entry.ID, &entry.MediaType); err != nil {
			return nil, err
		}
		name, season := linkDestination(path, entry.MediaType)
		entry.ShowName = name
		if season >= 0 {
			entry.Season = &season
		}

		// Extract the top-level download item name from the source path
		// For folders: /downloads/Some.Anime.S01/ep01.mkv -> "Some.Anime.S01"
		// For files:   /downloads/ep01.mkv -> "ep01.mkv"
		rel, err := filepath.Rel(downloadDir, sourcePath)
		if err != nil || !filepath.IsLocal(rel) {
			continue
		}
		parts := strings.SplitN(rel, string(filepath.Separator), 2)
		dirName := parts[0]

		if previous, exists := result[dirName]; exists {
			if previous.ShowName != entry.ShowName {
				previous.ShowName = "Multiple destinations"
				previous.Season = nil
			} else if previous.Season != nil && (entry.Season == nil || *previous.Season != *entry.Season) {
				previous.Season = nil
			}
			result[dirName] = previous
		} else {
			result[dirName] = entry
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Strategy 2: fall back to history.source for entries not covered above
	rows2, err := database.DB.Query(`
		SELECT id, media_type, show_name, season, source
		FROM history
		WHERE source != '' AND (NOT EXISTS (SELECT 1 FROM linked_files WHERE history_id=history.id) OR EXISTS (SELECT 1 FROM current_links WHERE history_id=history.id AND source_path=''))
		ORDER BY id DESC
	`)
	if err != nil {
		return result, nil // non-fatal, we already have some results
	}
	defer rows2.Close()

	for rows2.Next() {
		var entry LinkedSourceEntry
		var seasonVal sql.NullInt64
		var source string
		if err := rows2.Scan(&entry.ID, &entry.MediaType, &entry.ShowName, &seasonVal, &source); err != nil {
			continue
		}
		if seasonVal.Valid {
			s := int(seasonVal.Int64)
			entry.Season = &s
		}

		// Add the history source name directly (this is the name passed to the link request)
		if _, exists := result[source]; !exists {
			result[source] = entry
		}
	}

	return result, nil
}

// LinkedSourceEntry is a lightweight struct for linked source lookups.
type LinkedSourceEntry struct {
	ID        int64  `json:"id"`
	MediaType string `json:"mediaType"`
	ShowName  string `json:"showName"`
	Season    *int   `json:"season,omitempty"`
}

// --- helpers ---

func resolveSource(source, downloadDir string) (string, error) {
	// Try exact match first
	path := filepath.Join(downloadDir, source)
	if _, err := os.Stat(path); err == nil {
		return path, nil
	}

	// Try dot-for-space replacement
	dotName := strings.ReplaceAll(source, " ", ".")
	path = filepath.Join(downloadDir, dotName)
	if _, err := os.Stat(path); err == nil {
		return path, nil
	}

	// Try space-for-dot replacement
	spaceName := strings.ReplaceAll(source, ".", " ")
	path = filepath.Join(downloadDir, spaceName)
	if _, err := os.Stat(path); err == nil {
		return path, nil
	}

	return "", fmt.Errorf("source not found: %s (searched in %s)", source, downloadDir)
}

func cleanEmptyDirs(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}

	// Remove empty subdirectories first
	for _, e := range entries {
		if e.IsDir() {
			subdir := filepath.Join(dir, e.Name())
			cleanEmptyDirs(subdir)
		}
	}

	// Re-read after cleaning subdirs
	entries, err = os.ReadDir(dir)
	if err != nil {
		return
	}

	if len(entries) == 0 {
		os.Remove(dir)
	}
}
