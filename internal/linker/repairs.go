package linker

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"link-anime/internal/database"
	"link-anime/internal/models"
	"link-anime/internal/scanner"
)

type RepairRequest struct {
	FileID   int64  `json:"fileId"`
	Action   string `json:"action"`
	Source   string `json:"source,omitempty"`
	Name     string `json:"name,omitempty"`
	Season   *int   `json:"season,omitempty"`
	RepairID int64  `json:"repairId,omitempty"`
	Revision string `json:"revision,omitempty"`
}

type RepairRecord struct {
	ID        int64     `json:"id"`
	FileID    int64     `json:"fileId"`
	Action    string    `json:"action"`
	OldPath   string    `json:"oldPath"`
	OldSource string    `json:"oldSource"`
	NewPath   string    `json:"newPath"`
	NewSource string    `json:"newSource"`
	Created   time.Time `json:"created"`
}

// Expose the top of each file's undo stack. A later batch undo or reuse
// of the destination invalidates earlier repairs, even after archival.
func latestRepairs() ([]RepairRecord, error) {
	rows, err := database.DB.Query(`SELECT a.id,a.file_id,a.action,a.old_path,a.old_source,a.new_path,a.new_source,a.created
    FROM link_repairs a JOIN linked_files f ON f.id=a.file_id
    WHERE a.undone=0 AND f.undone=(a.action='archive') AND f.file_path=a.new_path
    AND NOT EXISTS(SELECT 1 FROM linked_files b WHERE b.file_path=f.file_path AND b.id>f.id)
    AND NOT EXISTS(SELECT 1 FROM link_repairs b WHERE b.file_id=f.id AND b.undone=0 AND b.id>a.id)
    ORDER BY a.id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	records := []RepairRecord{}
	for rows.Next() {
		var a RepairRecord
		if err := rows.Scan(&a.ID, &a.FileID, &a.Action, &a.OldPath, &a.OldSource, &a.NewPath, &a.NewSource, &a.Created); err != nil {
			return nil, err
		}
		records = append(records, a)
	}
	return records, rows.Err()
}

type RepairPlan struct {
	FileID    int64  `json:"fileId"`
	Action    string `json:"action"`
	Undo      bool   `json:"undo"`
	OldPath   string `json:"oldPath"`
	OldSource string `json:"oldSource"`
	NewPath   string `json:"newPath"`
	NewSource string `json:"newSource"`
	Warning   string `json:"warning,omitempty"`
	Revision  string `json:"revision"`

	root, oldIdentity, newIdentity, key string
}

func (r Roots) rootFor(kind string) string {
	if kind == "movie" {
		return r.Movies
	}
	return r.Shows
}

func safeVideoPath(root, path string) bool {
	return filepath.IsAbs(path) && filepath.Clean(path) == path && scanner.IsVideo(path) && within(root, path)
}

func videoIdentity(root, path string) string {
	if safeVideoPath(root, path) {
		if info, err := os.Lstat(path); err == nil && info.Mode().IsRegular() {
			return identity(info)
		}
	}
	return ""
}

func (r Roots) libraryTarget(root, path string) bool {
	rel, err := filepath.Rel(r.Downloads, path)
	return safeVideoPath(root, path) && err == nil && !filepath.IsLocal(rel)
}

// A stale history path often points to an episode already present under
// another show. Don't propose a second link when the existing one survives.
func (r Roots) checkRestore(key string) error {
	for _, root := range []string{r.Shows, r.Movies} {
		if root == "" {
			continue
		}
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return fmt.Errorf("cannot check for existing library links: %w", err)
			}
			if entryIdentity(d) == key {
				return fmt.Errorf("already linked at %s. Review the existing link before archiving this record", path)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

var errRepairChanged = errors.New("this file or its history changed. Refresh and preview the repair again")

func (r Roots) PreviewRepair(req RepairRequest) (*RepairPlan, error) {
	var f HistoryFile
	var kind string
	var count int
	var size, latest, sequence int64
	err := database.DB.QueryRow(`SELECT f.id,f.file_path,f.source_path,f.identity,f.undone,h.media_type,h.file_count,h.total_size,
        COALESCE((SELECT max(id) FROM link_repairs WHERE file_id=f.id AND undone=0),0),
        COALESCE((SELECT max(id) FROM link_repairs WHERE file_id=f.id),0)
        FROM linked_files f JOIN history h ON h.id=f.history_id WHERE f.id=?
        AND NOT EXISTS(SELECT 1 FROM linked_files b WHERE b.file_path=f.file_path AND b.id>f.id)`, req.FileID).
		Scan(&f.ID, &f.FilePath, &f.SourcePath, &f.identity, &f.undone, &kind, &count, &size, &latest, &sequence)
	if err != nil {
		return nil, errRepairChanged
	}
	p := &RepairPlan{FileID: f.ID, Action: req.Action, Undo: req.Action == "undo", root: r.rootFor(kind),
		OldPath: f.FilePath, NewPath: f.FilePath, OldSource: f.SourcePath, NewSource: f.SourcePath, oldIdentity: f.identity, newIdentity: f.identity}
	for _, root := range []string{p.root, r.Downloads} {
		if info, err := os.Stat(root); err != nil || !info.IsDir() || !filepath.IsAbs(root) {
			return nil, errors.New("check library and download mounts before making repairs")
		}
	}
	if !r.libraryTarget(p.root, f.FilePath) {
		return nil, errors.New("check configured folders and file paths before repairing")
	}
	status := r.status(f)
	if p.Undo {
		if latest == 0 || req.RepairID != latest {
			return nil, errRepairChanged
		}
		err = database.DB.QueryRow(`SELECT action,old_path,old_source,old_identity FROM link_repairs
            WHERE id=? AND file_id=? AND undone=0 AND new_path=? AND new_source=? AND new_identity=?`,
			latest, f.ID, f.FilePath, f.SourcePath, f.identity).Scan(&p.Action, &p.NewPath, &p.NewSource, &p.newIdentity)
		if err != nil || f.undone != (p.Action == "archive") {
			return nil, errRepairChanged
		}
		if p.Action != "archive" && status != "linked" {
			return nil, errRepairChanged
		}
	} else if f.undone {
		return nil, errRepairChanged
	}

	// Legacy records can have no saved source. Only archive can safely
	// proceed without one, and it never touches either path.
	if p.Action != "archive" && (!safeVideoPath(r.Downloads, p.OldSource) || !safeVideoPath(r.Downloads, p.NewSource)) {
		return nil, errors.New("check the recorded download path before repairing")
	}
	switch p.Action {
	case "archive":
		if _, err := os.Lstat(f.FilePath); !os.IsNotExist(err) {
			return nil, errors.New("only missing library paths can be archived or reopened")
		}
	case "restore":
		if !p.Undo {
			if status != "missing-link" {
				return nil, errRepairChanged
			}
			p.key = videoIdentity(r.Downloads, f.SourcePath)
			if p.key == "" || f.identity != "" && p.key != f.identity {
				return nil, errors.New("the original download is unavailable or has been replaced")
			}
			if f.identity == "" {
				info, err := os.Lstat(f.SourcePath)
				if err != nil || filepath.Base(f.FilePath) != filepath.Base(f.SourcePath) || count == 1 && size > 0 && info.Size() != size {
					return nil, errors.New("this legacy download differs from history")
				}
				p.Warning = "This older record has no saved file identity. Confirm the original download before restoring."
			}
			if err := r.checkRestore(p.key); err != nil {
				return nil, err
			}
			p.newIdentity = p.key
		}
	case "reconnect":
		if !p.Undo {
			if status != "missing-source" && status != "mismatch" {
				return nil, errRepairChanged
			}
			p.NewSource = req.Source
			p.key = videoIdentity(p.root, f.FilePath)
			if p.key == "" || f.FilePath == req.Source || videoIdentity(r.Downloads, req.Source) != p.key {
				return nil, errors.New("choose a download that is the same physical file as the library video")
			}
			p.newIdentity = p.key
		}
	case "move":
		if status != "linked" {
			return nil, errors.New("only verified hardlinks can be moved")
		}
		if !p.Undo {
			name := strings.TrimSpace(req.Name)
			if !validName(name) || strings.ContainsAny(name, "\\\n\r") {
				return nil, errors.New("choose a single library folder name")
			}
			dir := filepath.Join(p.root, name)
			if !within(p.root, dir) {
				return nil, errors.New("unsafe destination folder")
			}
			if kind == "series" {
				if req.Season == nil || *req.Season < 0 {
					return nil, errors.New("choose a season of zero or higher")
				}
				dir = scanner.SeasonDestination(dir, *req.Season)
			}
			p.NewPath = filepath.Join(dir, filepath.Base(f.FilePath))
		}
		if p.NewPath == p.OldPath {
			return nil, errors.New("choose a different library folder or season")
		}
		if !r.libraryTarget(p.root, p.NewPath) {
			return nil, errors.New("unsafe destination")
		}
		if _, err := os.Lstat(p.NewPath); !os.IsNotExist(err) {
			return nil, errors.New("the destination already exists or is inaccessible")
		}
		var occupied bool
		if err := database.DB.QueryRow("SELECT EXISTS(SELECT 1 FROM linked_files WHERE file_path=? AND (undone=0 OR id>?))", p.NewPath, f.ID).Scan(&occupied); err != nil || occupied {
			return nil, errors.New("another history record owns this destination")
		}
	default:
		return nil, errors.New("unknown repair action")
	}

	if status == "linked" {
		p.key = videoIdentity(r.Downloads, p.OldSource)
		if p.key == "" || p.key != videoIdentity(p.root, p.OldPath) || f.identity != "" && p.key != f.identity {
			return nil, errRepairChanged
		}
		if !p.Undo {
			p.newIdentity = p.key
		}
	}
	hash := sha256.New()
	enc := json.NewEncoder(hash)
	enc.Encode(p)
	enc.Encode([]any{r, latest, sequence, p.oldIdentity, p.newIdentity, p.key})
	paths := []string{p.OldPath, p.NewPath}
	if p.Action != "archive" || safeVideoPath(r.Downloads, p.OldSource) {
		paths = append(paths, p.OldSource, p.NewSource)
	}
	for _, path := range paths {
		info, err := os.Lstat(path)
		if os.IsNotExist(err) {
			enc.Encode(nil)
			continue
		}
		if err != nil || !info.Mode().IsRegular() {
			return nil, errRepairChanged
		}
		enc.Encode([]any{identity(info), info.Size(), info.ModTime().UnixNano()})
	}
	p.Revision = fmt.Sprintf("%x", hash.Sum(nil))
	return p, nil
}

// ApplyRepair holds the same lock as normal linking and batch undo. Stage
// database changes first and compensate filesystem changes on commit failure.
func (r Roots) ApplyRepair(req RepairRequest) (*RepairPlan, error) {
	if req.Revision == "" {
		return nil, errors.New("preview this repair first")
	}
	operations.Lock()
	defer operations.Unlock()
	p, err := r.PreviewRepair(req)
	if err != nil {
		return nil, err
	}
	if p.Revision != req.Revision {
		return nil, errRepairChanged
	}

	tx, err := database.DB.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if p.Undo {
		_, err = tx.Exec("UPDATE link_repairs SET undone=1 WHERE id=?", req.RepairID)
	} else {
		_, err = tx.Exec(`INSERT INTO link_repairs(file_id,action,old_path,old_source,old_identity,new_path,new_source,new_identity)
            VALUES(?,?,?,?,?,?,?,?)`, p.FileID, p.Action, p.OldPath, p.OldSource, p.oldIdentity, p.NewPath, p.NewSource, p.newIdentity)
	}
	if err != nil {
		return nil, err
	}
	if p.Action == "move" {
		// Older legacy records must not become current when the owner moves.
		if _, err = tx.Exec("UPDATE linked_files SET undone=1 WHERE file_path=? AND id<?", p.OldPath, p.FileID); err != nil {
			return nil, err
		}
	}
	result, err := tx.Exec(`UPDATE linked_files SET file_path=?,source_path=?,identity=?,undone=?
        WHERE id=? AND file_path=? AND source_path=? AND identity=? AND undone=?`,
		p.NewPath, p.NewSource, p.newIdentity, p.Action == "archive" && !p.Undo, p.FileID, p.OldPath, p.OldSource, p.oldIdentity, p.Action == "archive" && p.Undo)
	if err != nil {
		return nil, err
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return nil, errRepairChanged
	}

	dirs := createdDirs{}
	defer dirs.discardEmpty()
	add := p.Action == "move" || p.Action == "restore" && !p.Undo
	remove := p.Action == "move" || p.Action == "restore" && p.Undo
	create := func(path string) error {
		return createLink(models.FilePlan{Source: p.OldSource, Destination: path, Identity: p.key}, r.Downloads, p.root, dirs)
	}
	unlink := func(path string) error {
		file := HistoryFile{LinkedFile: models.LinkedFile{FilePath: path, SourcePath: p.OldSource}, identity: p.key}
		if p.key == "" || !r.libraryTarget(p.root, path) || r.status(file) != "linked" {
			return errRepairChanged
		}
		return os.Remove(path)
	}
	if add {
		if err = create(p.NewPath); err != nil {
			return nil, err
		}
		for path, key := range dirs {
			if _, err = tx.Exec("INSERT OR REPLACE INTO link_directories(path,identity) VALUES(?,?)", path, key); err != nil {
				return nil, errors.Join(err, unlink(p.NewPath))
			}
		}
	}
	if remove {
		if err = unlink(p.OldPath); err != nil {
			if add {
				err = errors.Join(err, unlink(p.NewPath))
			}
			return nil, err
		}
	}
	if err = tx.Commit(); err != nil {
		if remove {
			if rollbackErr := create(p.OldPath); rollbackErr != nil {
				return nil, errors.Join(err, rollbackErr)
			}
		}
		if add {
			err = errors.Join(err, unlink(p.NewPath))
		}
		return nil, err
	}
	if remove {
		r.prune(filepath.Dir(p.OldPath))
	}
	return p, nil
}
