package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"link-anime/internal/database"
	"link-anime/internal/models"
	"link-anime/internal/scanner"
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
	gaps, err := c.GapsContext(r.Context(), r.URL.Query().Get("refresh") == "true")
	if err != nil {
		jsonError(w, err.Error(), 502)
		return
	}
	jsonOK(w, gaps)
}

func (s *Server) review(c *shoko.Client, refresh bool) ([]shoko.FileReview, error) {
	return s.matchFiles(context.Background(), c, refresh, false, 0)
}

func (s *Server) handleInspection(w http.ResponseWriter, r *http.Request) {
	c := s.shokoClient(w)
	if c == nil {
		return
	}
	var series int
	if raw := r.URL.Query().Get("series"); raw != "" {
		id, err := strconv.Atoi(raw)
		if err != nil || id < 1 {
			jsonError(w, "Choose a series.", 400)
			return
		}
		series = id
	}
	list, err := s.matchFiles(r.Context(), c, r.URL.Query().Get("refresh") == "true", true, series)
	if err != nil {
		jsonError(w, err.Error(), 502)
		return
	}
	jsonOK(w, list)
}

func (s *Server) matchFiles(ctx context.Context, c *shoko.Client, refresh, inspect bool, series int) ([]shoko.FileReview, error) {
	var scope *shoko.SeriesScope
	if series > 0 {
		scope = &shoko.SeriesScope{ID: series}
	}
	roots := s.linkRoots()
	overrides, err := database.FolderMatches(c.ServerURL())
	if err != nil {
		return nil, err
	}
	tracked, err := roots.TrackedFiles()
	if err != nil {
		return nil, err
	}
	links := make([]shoko.LocalLink, 0, len(tracked))
	seen := map[string]bool{}
	add := func(root string, l shoko.LocalLink) {
		relative, err := filepath.Rel(root, l.Path)
		if err != nil || !filepath.IsLocal(relative) || seen[l.Path] {
			return
		}
		folder, _, _ := strings.Cut(relative, string(os.PathSeparator))
		l.Relative, l.Folder = relative, filepath.Join(root, folder)
		links = append(links, l)
		seen[l.Path] = true
	}
	for _, f := range tracked {
		root := roots.Shows
		if f.MediaType == "movie" {
			root = roots.Movies
		}
		add(root, shoko.LocalLink{
			Path: f.FilePath, Size: -1, Batch: f.BatchID, Recent: f.Recent, LinkID: f.ID,
			Source: f.SourcePath, LinkStatus: f.Status, FilenameSeason: f.FilenameSeason,
		})
	}
	// Tracked links are always checked on disk. A manual verification or
	// release decision rebuilds the unmanaged inventory from live files too.
	for i, l := range links {
		if !roots.LibraryPath(l.Path) {
			continue
		}
		if info, err := os.Lstat(l.Path); err == nil && info.Mode().IsRegular() {
			links[i].Size = info.Size()
		}
	}
	if inspect {
		for _, k := range []scanner.Kind{scanner.Shows, scanner.Movies} {
			root := s.storageRoot(k)
			if root == "" {
				continue
			}
			idx := s.libraryIndex()
			if err := idx.Check(k, root); err != nil {
				return nil, fmt.Errorf("cannot verify %s storage: %w", k, err)
			}
			var v *scanner.Snapshot
			if refresh {
				v, err = idx.Verify(ctx, k, root)
			} else {
				v, err = idx.View(ctx, k, root)
			}
			if err != nil {
				return nil, fmt.Errorf("cannot verify %s storage", k)
			}
			if scope != nil {
				scope.Paths = append(scope.Paths, v.Folders...)
			}
			paths := make([]string, 0, len(v.Files))
			for path := range v.Files {
				if !seen[path] && !strings.HasPrefix(filepath.Base(path), ".") {
					paths = append(paths, path)
				}
			}
			slices.Sort(paths)
			for _, path := range paths {
				add(root, shoko.LocalLink{Path: path, Size: v.Files[path], LinkStatus: "untracked"})
			}
		}
	}
	rows, err := c.MatchContext(ctx, links, overrides, refresh, inspect, scope)
	if err != nil {
		return nil, err
	}
	choices, err := database.ReleaseChoices(c.ServerURL())
	if err != nil {
		return nil, err
	}
	applyChoices(rows, choices)
	if scope != nil {
		rows = slices.DeleteFunc(rows, func(row shoko.FileReview) bool { return !scope.Includes(row) })
	}
	return rows, nil
}

func (s *Server) handleReview(w http.ResponseWriter, r *http.Request) {
	c := s.shokoClient(w)
	if c == nil {
		return
	}
	list, err := s.matchFiles(r.Context(), c, r.URL.Query().Get("refresh") == "true", false, 0)
	if err != nil {
		jsonError(w, err.Error(), 502)
		return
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
	s.importMu.Lock()
	verification := s.importCheck
	s.importMu.Unlock()
	if verification.client != c {
		verification = importCheck{}
	}
	jsonOK(w, struct {
		shoko.ImportState
		Verification importCheck `json:"verification"`
	}{status, verification})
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
	s.importCheck = importCheck{client: c, Pending: true, Message: "Import queued. Waiting for Shoko to identify files."}
	s.scheduleVerification(c, s.importGeneration, 0)
	return nil
}

func reviewCounts(list []shoko.FileReview) (int, int) {
	verified, issues := 0, 0
	for _, row := range list {
		if row.Batch == "" || row.Status == "ignored" {
			continue
		}
		if !row.NeedsReview() {
			verified++
		} else {
			issues++
		}
	}
	return verified, issues
}

type importCheck struct {
	client  *shoko.Client
	Pending bool   `json:"pending"`
	Failed  bool   `json:"failed"`
	Message string `json:"message"`
}

// The scheduled job can finish before hashing does. Retry recent unmatched
// files without waiting on old gaps that predate this linking session.
func (s *Server) checkImport(c *shoko.Client, last bool) importCheck {
	result := importCheck{client: c}
	retry := func(message string) importCheck {
		result.Message = message
		result.Pending = !last
		result.Failed = last
		return result
	}
	state, err := c.ImportStatus()
	if err != nil {
		return retry(err.Error())
	}
	switch strings.ToLower(state.State) {
	case "failed", "cancelled", "canceled", "error":
		result.Failed = true
		result.Message = "Shoko reported import state " + state.State + ". Check Shoko before retrying."
		return result
	case "idle":
	default:
		return retry("Shoko is still processing files (" + state.State + "). Check again after the scan finishes.")
	}
	c.Invalidate()
	list, err := s.review(c, true)
	if err != nil {
		return retry(err.Error())
	}
	verified, issues := reviewCounts(list)
	recent, matched, pending := 0, 0, 0
	for _, row := range list {
		if !row.Recent || row.Status == "ignored" {
			continue
		}
		recent++
		if !row.NeedsReview() {
			matched++
		}
		switch row.Status {
		case "not-found", "unrecognized", "unverified", "size-mismatch":
			pending++
		}
	}
	if pending > 0 {
		return retry(fmt.Sprintf("%d of %d recent links verified. Still waiting for identification on %d.", matched, recent, pending))
	}
	result.Message = fmt.Sprintf("%d verified · %d to review across the library", verified, issues)
	if recent > 0 {
		result.Message = fmt.Sprintf("%d of %d recent links verified. ", matched, recent) + result.Message
	}
	result.Failed = issues > 0
	return result
}

func (s *Server) scheduleVerification(c *shoko.Client, generation int64, attempt int) {
	if s.verification != nil {
		s.verification.Stop()
	}
	delay := []time.Duration{8, 20, 45, 90, 180}
	s.verification = time.AfterFunc(delay[attempt]*time.Second, func() {
		s.Maintenance.RLock()
		defer s.Maintenance.RUnlock()
		if s.Shoko.Load() != c {
			return
		}
		result := s.checkImport(c, attempt == len(delay)-1)
		s.importMu.Lock()
		defer s.importMu.Unlock()
		if s.Shoko.Load() != c || generation != s.importGeneration {
			return
		}
		s.importCheck = result
		if result.Pending {
			s.scheduleVerification(c, generation, attempt+1)
			return
		}
		title := "Shoko matches verified"
		if result.Failed {
			title = "Shoko verification needs attention"
		}
		database.Record("shoko", "verification", title, result.Message, reviewPage, result.Failed)
		if s.Hub != nil {
			s.Hub.Broadcast(models.WSMessage{Type: "shoko_verified", Data: result})
		}
	})
}
