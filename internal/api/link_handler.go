package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"path/filepath"
	"time"

	"link-anime/internal/database"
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

	if !req.DryRun {
		if err := s.canLink([]models.LinkRequest{req}); err != nil {
			jsonError(w, err.Error(), 503)
			return
		}
	}
	downloadDir := s.getDownloadDir()
	mediaDir := s.getMediaDir()
	moviesDir := s.getMoviesDir()

	result, err := linker.LinkProtected(req, downloadDir, mediaDir, moviesDir, s.Hub, s.BeforeBatch)
	if err != nil {
		jsonError(w, err.Error(), http.StatusInternalServerError)
		return
	}

	if !req.DryRun {
		s.notifyLinked([]models.LinkRequest{req}, []models.LinkResult{*result})
	}
	jsonOK(w, result)
}

// Send one notification and schedule one import for the entire batch.
func (s *Server) notifyLinked(items []models.LinkRequest, results []models.LinkResult) {
	var sources, linked, last int
	var size int64
	for i, result := range results {
		if result.Linked > 0 {
			s.Linked(items[i])
			sources++
			last = i
			linked += result.Linked
			size += result.Size
		}
	}
	if linked == 0 {
		return
	}
	s.ScheduleShokoImport()

	if notifier := s.Notifier.Load(); notifier != nil {
		title := fmt.Sprintf("Linked %d files", linked)
		msg := fmt.Sprintf("From %d downloads", sources)
		if sources == 1 {
			req := items[last]
			title = "Linked: " + req.Name
			msg = "Linked movie"
			if req.Type == "series" {
				seasons := map[int]bool{}
				for _, file := range results[last].Details {
					if file.Status == "linked" {
						seasons[file.Season] = true
						msg = fmt.Sprintf("Linked to Season %d", file.Season)
					}
				}
				if len(seasons) > 1 {
					msg = fmt.Sprintf("Linked across %d seasons", len(seasons))
				}
			}
		}
		notifier.Send(title, msg, []notify.Field{
			{Name: "Files", Value: fmt.Sprint(linked)},
			{Name: "Size", Value: notify.FormatSize(size)},
		}, "green")
	}
}

// ScheduleShokoImport combines closely spaced links. Shoko refuses a second
// invocation while the same scheduled action is queued or running.
func (s *Server) ScheduleShokoImport() {
	client := s.Shoko.Load()
	if client == nil || !client.IsConfigured() {
		return
	}
	s.importMu.Lock()
	defer s.importMu.Unlock()
	if s.importTimer != nil {
		s.importTimer.Stop()
	}
	s.importTimer = time.AfterFunc(time.Second, func() {
		s.Maintenance.RLock()
		defer s.Maintenance.RUnlock()
		current := s.Shoko.Load()
		if current != client {
			return
		}
		err := s.queueImport(current)
		if err != nil {
			log.Printf("[shoko] Import new files failed: %v", err)
		}
		if s.Hub != nil {
			s.Hub.Broadcast(models.WSMessage{Type: "shoko_import", Data: map[string]bool{"queued": err == nil}})
		}
	})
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
	if !s.linkRoots().LibraryPath(path) {
		jsonError(w, "choose a library folder", http.StatusBadRequest)
		return
	}

	if !s.canChangeLibrary(w, path) {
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
		Path     string `json:"path"`
		Force    bool   `json:"force"`
		Revision string `json:"revision"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, "invalid request", http.StatusBadRequest)
		return
	}

	if !s.linkRoots().LibraryPath(req.Path) {
		jsonError(w, "choose a library folder", http.StatusBadRequest)
		return
	}

	if !s.protectChange(w, "Before folder unlink", req.Path) {
		return
	}
	if !s.linkRoots().LibraryPath(req.Path) {
		jsonError(w, "Folder changed. Review the files again.", http.StatusConflict)
		return
	}
	result, err := linker.UnlinkReviewed(req.Path, req.Force, req.Revision)
	if result != nil && result.Linked > 0 {
		s.changedPaths(append(result.Files, req.Path)...)
		s.notifyRemoval("Unlinked: "+filepath.Base(req.Path), result.Linked)
	}
	if errors.Is(err, linker.ErrChanged) {
		jsonError(w, "Folder or file copies changed. Review the files again.", http.StatusConflict)
		return
	}
	if err != nil {
		jsonError(w, err.Error(), http.StatusInternalServerError)
		return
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

func (s *Server) linkRoots() linker.Roots {
	return linker.Roots{Downloads: s.getDownloadDir(), Shows: s.getMediaDir(), Movies: s.getMoviesDir()}
}

func (s *Server) handleUndoPreview(w http.ResponseWriter, r *http.Request) {
	entry, preview, _, err := s.linkRoots().Latest()
	if err != nil {
		jsonError(w, err.Error(), 400)
		return
	}
	jsonOK(w, map[string]any{"entry": entry, "preview": preview})
}

func (s *Server) handleUndo(w http.ResponseWriter, r *http.Request) {
	roots := s.linkRoots()
	entry, _, ids, err := roots.Latest()
	if err != nil {
		jsonError(w, err.Error(), 400)
		return
	}
	result := s.undoSelected(w, entry.BatchID, ids, "Before undoing links")
	if result == nil {
		return
	}
	if result.Linked > 0 {
		s.notifyRemoval("Undone: "+entry.ShowName, result.Linked)
	}
	jsonOK(w, map[string]any{"entry": entry, "result": result})
}

func (s *Server) notifyRemoval(title string, removed int) {
	database.Record("link", "", title, fmt.Sprintf("Removed %d library links", removed), "/history", false)
	if notifier := s.Notifier.Load(); notifier != nil {
		notifier.Send(title, "Removed hardlinks from library", []notify.Field{{Name: "Files", Value: fmt.Sprint(removed)}}, "red")
	}
	if client := s.Shoko.Load(); client != nil && client.IsConfigured() {
		go func() {
			s.Maintenance.RLock()
			defer s.Maintenance.RUnlock()
			if client != s.Shoko.Load() {
				return
			}
			if err := client.ScanAllManagedFolders(); err != nil {
				log.Printf("[shoko] Rescan after removal failed: %v", err)
			}
		}()
	}
}
