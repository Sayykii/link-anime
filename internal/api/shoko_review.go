package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"link-anime/internal/database"
	"link-anime/internal/models"
	"link-anime/internal/shoko"
)

const reviewPage = "/activity?tab=shoko"

func (s *Server) shokoClient(w http.ResponseWriter) *shoko.Client {
	c := s.Shoko.Load()
	if c == nil || !c.IsConfigured() {
		jsonError(w, "Connect Shoko in Settings to use this view.", 400)
		return nil
	}
	return c
}

func (s *Server) handleGaps(w http.ResponseWriter, r *http.Request) {
	c := s.shokoClient(w)
	if c == nil {
		return
	}
	gaps, err := c.Gaps()
	if err != nil {
		jsonError(w, err.Error(), 502)
		return
	}
	jsonOK(w, gaps)
}

func (s *Server) review(c *shoko.Client, refresh bool) ([]shoko.FileReview, error) {
	roots := s.linkRoots()
	overrides, err := database.FolderMatches(c.ServerURL())
	if err != nil {
		return nil, err
	}
	rows, err := database.DB.Query(`SELECT f.file_path,h.batch_id,h.media_type,h.timestamp>=datetime('now','-15 minutes') FROM linked_files f
 JOIN history h ON f.history_id=h.id WHERE f.undone=0 ORDER BY f.id DESC`)
	if err != nil {
		return nil, err
	}
	var links []shoko.LocalLink
	seen := map[string]bool{}
	for rows.Next() {
		var path, batch, kind string
		var recent bool
		if err := rows.Scan(&path, &batch, &kind, &recent); err != nil {
			rows.Close()
			return nil, err
		}
		if seen[path] {
			continue
		}
		seen[path] = true
		root := roots.Shows
		if kind == "movie" {
			root = roots.Movies
		}
		relative, err := filepath.Rel(root, path)
		if err != nil || !filepath.IsLocal(relative) {
			continue
		}
		folder, _, _ := strings.Cut(relative, string(os.PathSeparator))
		links = append(links, shoko.LocalLink{Path: path, Relative: relative, Folder: filepath.Join(root, folder), Batch: batch, Size: -1, Recent: recent})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Release SQLite before touching mounted storage or Shoko.
	for i, l := range links {
		if info, err := os.Lstat(l.Path); err == nil && info.Mode().IsRegular() {
			links[i].Size = info.Size()
		}
	}
	return c.Review(links, overrides, refresh)
}

func (s *Server) handleReview(w http.ResponseWriter, r *http.Request) {
	c := s.shokoClient(w)
	if c == nil {
		return
	}
	list, err := s.review(c, r.URL.Query().Get("refresh") == "true")
	if err != nil {
		jsonError(w, err.Error(), 502)
		return
	}
	if _, problems := reviewCounts(list); problems == 0 {
		database.Resolve("shoko", "verification")
	}
	jsonOK(w, list)
}

func (s *Server) handleCorrect(w http.ResponseWriter, r *http.Request) {
	c := s.shokoClient(w)
	if c == nil {
		return
	}
	var input shoko.Correction
	if json.NewDecoder(r.Body).Decode(&input) != nil {
		jsonError(w, "invalid action", 400)
		return
	}
	ref := fmt.Sprintf("file/%d", input.ID)
	if err := c.Correct(input); err != nil {
		database.Record("shoko", ref, "File update failed", err.Error(), reviewPage, true)
		jsonError(w, err.Error(), 409)
		return
	}
	title := fmt.Sprintf("Requested a rescan of file %d", input.ID)
	if input.Action == "assign" {
		title = fmt.Sprintf("Assigned file %d to episode %d", input.ID, input.Episode)
	}
	database.Record("shoko", ref, title, "Review the result in Shoko", reviewPage, false)
	jsonOK(w, true)
}
func (s *Server) handleImportStatus(w http.ResponseWriter, r *http.Request) {
	c := s.shokoClient(w)
	if c == nil {
		return
	}
	status, err := c.ImportStatus()
	if err != nil {
		jsonError(w, err.Error(), 502)
		return
	}
	jsonOK(w, status)
}

func (s *Server) handleImport(w http.ResponseWriter, r *http.Request) {
	c := s.shokoClient(w)
	if c == nil {
		return
	}
	if err := s.queueImport(c); err != nil {
		jsonError(w, err.Error(), 502)
		return
	}
	jsonOK(w, true)
}
func (s *Server) queueImport(c *shoko.Client) error {
	if err := c.ImportNewFiles(); err != nil {
		database.Record("shoko", "queue", "Import could not be queued", err.Error(), reviewPage, true)
		return err
	}
	database.Record("shoko", "queue", "Shoko import queued", "Waiting for file recognition", reviewPage, false)
	s.importMu.Lock()
	defer s.importMu.Unlock()
	s.importGeneration++
	s.scheduleVerification(c, s.importGeneration, 0)
	return nil
}

func reviewCounts(list []shoko.FileReview) (int, int) {
	verified, issues := 0, 0
	for _, row := range list {
		if row.Batch == "" || row.Status == "ignored" {
			continue
		}
		if row.Status == "recognized" {
			verified++
		} else {
			issues++
		}
	}
	return verified, issues
}

// Wait for the scheduled scan before checking episode associations. Hashing
// and identification can continue after the import job returns to Idle.
func (s *Server) scheduleVerification(c *shoko.Client, generation int64, attempt int) {
	if s.verification != nil {
		s.verification.Stop()
	}
	delay := []time.Duration{8, 20, 45, 90, 180}
	s.verification = time.AfterFunc(delay[attempt]*time.Second, func() {
		if s.Shoko.Load() != c {
			return
		}
		state, err := c.ImportStatus()
		last := attempt == len(delay)-1
		waiting := state.State != "Idle"
		var verified, issues int
		var pending bool
		if !waiting || last {
			var list []shoko.FileReview
			list, err = s.review(c, true)
			verified, issues = reviewCounts(list)
			for _, row := range list {
				if row.Recent && (row.Status == "not-found" || row.Status == "unrecognized") {
					pending = true
					break
				}
			}
			if err == nil && s.Hub != nil && s.Shoko.Load() == c {
				s.Hub.Broadcast(models.WSMessage{Type: "shoko_verified"})
			}
		}
		s.importMu.Lock()
		defer s.importMu.Unlock()
		if s.Shoko.Load() != c || generation != s.importGeneration {
			return
		}
		if !last && (waiting || err != nil || pending) {
			s.scheduleVerification(c, generation, attempt+1)
			return
		}
		if err != nil {
			database.Record("shoko", "verification", "Could not verify Shoko matches", err.Error(), reviewPage, true)
			return
		}
		database.Record("shoko", "verification", "Library recognition checked", fmt.Sprintf("%d recognized · %d to review", verified, issues), reviewPage, issues > 0)
	})
}
