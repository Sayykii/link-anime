package api

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"path/filepath"

	"link-anime/internal/linker"
	"link-anime/internal/models"
	"link-anime/internal/notify"
)

func (s *Server) handleLink(w http.ResponseWriter, r *http.Request) {
	var req models.LinkRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, "invalid request", http.StatusBadRequest)
		return
	}

	if req.Source == "" || req.Name == "" || req.Type == "" {
		jsonError(w, "source, name, and type are required", http.StatusBadRequest)
		return
	}

	if req.Type != "series" && req.Type != "movie" {
		jsonError(w, "type must be 'series' or 'movie'", http.StatusBadRequest)
		return
	}

	downloadDir := s.getDownloadDir()
	mediaDir := s.getMediaDir()
	moviesDir := s.getMoviesDir()

	result, err := linker.Link(req, downloadDir, mediaDir, moviesDir, s.Hub)
	if err != nil {
		jsonError(w, err.Error(), http.StatusInternalServerError)
		return
	}

	// Send notification
	if s.Notifier != nil && result.Linked > 0 && !req.DryRun {
		title := "Linked: " + req.Name
		msg := ""
		if req.Type == "series" {
			msg = fmt.Sprintf("Linked to Season %d", req.Season)
		} else {
			msg = "Linked movie"
		}
		s.Notifier.Send(title, msg, []notify.Field{
			{Name: "Files", Value: fmt.Sprintf("%d", result.Linked)},
			{Name: "Size", Value: notify.FormatSize(result.Size)},
		}, "green")
	}

	// Trigger Shoko to import new files (only processes files it hasn't seen yet)
	log.Printf("[link] result: linked=%d skipped=%d failed=%d dryRun=%v shoko=%v shokoConfigured=%v",
		result.Linked, result.Skipped, result.Failed, req.DryRun,
		s.Shoko != nil, s.Shoko != nil && s.Shoko.IsConfigured())
	if s.Shoko != nil && s.Shoko.IsConfigured() && result.Linked > 0 && !req.DryRun {
		go func() {
			log.Printf("[shoko] Triggering import of new files for: %s", req.Name)
			if err := s.Shoko.ImportNewFiles(); err != nil {
				log.Printf("[shoko] Import new files failed: %v", err)
			} else {
				log.Printf("[shoko] Import new files triggered successfully")
			}
		}()
	}

	jsonOK(w, result)
}

func (s *Server) handleLinkPreview(w http.ResponseWriter, r *http.Request) {
	var req models.LinkRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, "invalid request", http.StatusBadRequest)
		return
	}

	req.DryRun = true

	downloadDir := s.getDownloadDir()
	mediaDir := s.getMediaDir()
	moviesDir := s.getMoviesDir()

	result, err := linker.Link(req, downloadDir, mediaDir, moviesDir, nil)
	if err != nil {
		jsonError(w, err.Error(), http.StatusInternalServerError)
		return
	}

	jsonOK(w, result)
}

func (s *Server) handleUnlinkPreview(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Query().Get("path")
	if path == "" {
		jsonError(w, "path query parameter is required", http.StatusBadRequest)
		return
	}

	preview, err := linker.UnlinkPreview(path)
	if err != nil {
		jsonError(w, err.Error(), http.StatusInternalServerError)
		return
	}

	jsonOK(w, preview)
}

func (s *Server) handleUnlink(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path  string `json:"path"`
		Force bool   `json:"force"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, "invalid request", http.StatusBadRequest)
		return
	}

	if req.Path == "" {
		jsonError(w, "path is required", http.StatusBadRequest)
		return
	}

	result, err := linker.Unlink(req.Path, req.Force)
	if err != nil {
		jsonError(w, err.Error(), http.StatusInternalServerError)
		return
	}

	// Send notification
	if s.Notifier != nil && result.Linked > 0 {
		name := filepath.Base(req.Path)
		title := "Unlinked: " + name
		s.Notifier.Send(title, "Removed hardlinks from library", []notify.Field{
			{Name: "Files", Value: fmt.Sprintf("%d", result.Linked)},
		}, "red")
	}

	// Trigger Shoko to rescan import folders (detect removed files)
	if s.Shoko != nil && s.Shoko.IsConfigured() && result.Linked > 0 {
		go func() {
			log.Printf("[shoko] Triggering rescan after unlink: %s", filepath.Base(req.Path))
			if err := s.Shoko.ScanAllManagedFolders(); err != nil {
				log.Printf("[shoko] Scan all import folders failed: %v", err)
			} else {
				log.Printf("[shoko] Scan all import folders triggered successfully")
			}
		}()
	}

	jsonOK(w, result)
}

func (s *Server) handleLinkedSources(w http.ResponseWriter, r *http.Request) {
	downloadDir := s.getDownloadDir()
	result, err := linker.GetLinkedSourceDirs(downloadDir)
	if err != nil {
		jsonError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	jsonOK(w, result)
}

// handleLinkDirs exposes the configured link roots so the UI can render
// destination paths without reading credentials from /settings.
func (s *Server) handleLinkDirs(w http.ResponseWriter, r *http.Request) {
	jsonOK(w, map[string]string{
		"downloadDir": s.getDownloadDir(),
		"mediaDir":    s.getMediaDir(),
		"moviesDir":   s.getMoviesDir(),
	})
}

func (s *Server) handleUndoPreview(w http.ResponseWriter, r *http.Request) {
	preview, entry, err := linker.UndoPreview()
	if err != nil {
		jsonError(w, err.Error(), http.StatusBadRequest)
		return
	}

	jsonOK(w, map[string]interface{}{
		"preview": preview,
		"entry":   entry,
	})
}

func (s *Server) handleUndo(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Force bool `json:"force"`
	}
	// Body is optional — if empty or invalid, force defaults to false
	json.NewDecoder(r.Body).Decode(&req)

	result, entry, err := linker.Undo(req.Force)
	if err != nil {
		jsonError(w, err.Error(), http.StatusBadRequest)
		return
	}

	// Send notification
	if s.Notifier != nil && result.Linked > 0 {
		title := "Undone: " + entry.ShowName
		s.Notifier.Send(title, "Reverted linked files from library", []notify.Field{
			{Name: "Files", Value: fmt.Sprintf("%d", result.Linked)},
		}, "red")
	}

	// Trigger Shoko to rescan import folders (detect removed files)
	if s.Shoko != nil && s.Shoko.IsConfigured() && result.Linked > 0 {
		go func() {
			log.Printf("[shoko] Triggering rescan after undo: %s", entry.ShowName)
			if err := s.Shoko.ScanAllManagedFolders(); err != nil {
				log.Printf("[shoko] Scan all import folders failed: %v", err)
			} else {
				log.Printf("[shoko] Scan all import folders triggered successfully")
			}
		}()
	}

	jsonOK(w, map[string]interface{}{
		"result": result,
		"entry":  entry,
	})
}
