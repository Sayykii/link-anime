package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"link-anime/internal/database"
	"link-anime/internal/linker"
	"link-anime/internal/models"

	"github.com/go-chi/chi/v5"
)

type batchRequest struct {
	Items    []models.LinkRequest `json:"items"`
	Revision string               `json:"revision"`
}

func (s *Server) handleBatchPreview(w http.ResponseWriter, r *http.Request) {
	var req batchRequest
	if json.NewDecoder(r.Body).Decode(&req) != nil || len(req.Items) == 0 {
		jsonError(w, "choose at least one source", 400)
		return
	}
	roots := s.linkRoots()
	jsonOK(w, linker.Preview(req.Items, roots.Downloads, roots.Shows, roots.Movies))
}

func (s *Server) handleBatch(w http.ResponseWriter, r *http.Request) {
	var req batchRequest
	if json.NewDecoder(r.Body).Decode(&req) != nil || len(req.Items) == 0 || req.Revision == "" {
		jsonError(w, "preview this batch first", 400)
		return
	}
	for _, item := range req.Items {
		if item.DryRun {
			jsonError(w, "use the batch preview endpoint for dry runs", 400)
			return
		}
	}
	roots := s.linkRoots()
	if err := s.canLink(req.Items); err != nil {
		jsonError(w, err.Error(), 503)
		return
	}
	batch, err := linker.ExecuteProtected(req.Items, req.Revision, roots.Downloads, roots.Shows, roots.Movies, s.Hub, s.BeforeBatch)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, linker.ErrChanged) || errors.Is(err, linker.ErrBlocked) {
			status = http.StatusConflict
		}
		jsonError(w, err.Error(), status)
		return
	}
	s.notifyLinked(req.Items, batch.Results)
	jsonOK(w, batch)
}

func (s *Server) handleMappings(w http.ResponseWriter, r *http.Request) {
	mappings, err := linker.Mappings()
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	jsonOK(w, mappings)
}

func (s *Server) handleForgetMapping(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Title        string
		SourceKind   string
		SourceSeason *int
	}
	if json.NewDecoder(r.Body).Decode(&input) != nil || input.Title == "" || input.SourceKind == "" || input.SourceSeason == nil {
		jsonError(w, "select a saved destination", 400)
		return
	}
	if err := linker.ForgetMapping(input.Title, *input.SourceSeason, input.SourceKind); err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	jsonOK(w, map[string]bool{"ok": true})
}

func (s *Server) handleHistoryBatches(w http.ResponseWriter, r *http.Request) {
	limit, err := strconv.Atoi(r.URL.Query().Get("limit"))
	if err != nil || limit < 1 {
		limit = 50
	}
	entries, err := linker.HistoryBatches(limit)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	jsonOK(w, entries)
}

func (s *Server) handleBatchFiles(w http.ResponseWriter, r *http.Request) {
	files, err := s.linkRoots().BatchFiles(chi.URLParam(r, "id"))
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	jsonOK(w, files)
}

func (s *Server) handleBatchUndo(w http.ResponseWriter, r *http.Request) {
	var req struct {
		FileIDs []int64 `json:"fileIds"`
	}
	if json.NewDecoder(r.Body).Decode(&req) != nil || len(req.FileIDs) == 0 {
		jsonError(w, "invalid selection", 400)
		return
	}
	result := s.undoSelected(w, chi.URLParam(r, "id"), req.FileIDs, "Before batch undo")
	if result == nil {
		return
	}
	if result.Linked > 0 {
		s.notifyRemoval("Batch undo", result.Linked)
	}
	jsonOK(w, result)
}

func (s *Server) undoSelected(w http.ResponseWriter, batch string, ids []int64, reason string) *models.LinkResult {
	roots := s.linkRoots()
	files, err := roots.BatchFiles(batch)
	if err != nil {
		jsonError(w, "Could not verify this batch.", 400)
		return nil
	}
	selected := make(map[int64]bool, len(ids))
	for _, id := range ids {
		selected[id] = true
	}
	var paths, sources []string
	for _, f := range files {
		if selected[f.ID] {
			paths = append(paths, f.FilePath)
			sources = append(sources, f.SourcePath)
		}
	}
	if len(ids) == 0 || len(paths) != len(ids) {
		jsonError(w, "Choose files from this batch.", 400)
		return nil
	}
	if !s.protectChange(w, reason, paths...) {
		return nil
	}
	result, err := roots.Undo(batch, ids)
	if err != nil {
		jsonError(w, err.Error(), 400)
		return nil
	}
	if result.Linked > 0 {
		s.changedPaths(append(sources, result.Files...)...)
	}
	return result
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	if !s.canChangeLibrary(w) {
		return
	}
	report, err := s.linkRoots().CheckHealth()
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	jsonOK(w, report)
}

func (s *Server) repairHandler(apply bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var input linker.RepairRequest
		if json.NewDecoder(r.Body).Decode(&input) != nil || input.FileID <= 0 || apply && input.Revision == "" {
			jsonError(w, "choose a file and preview the repair first", 400)
			return
		}
		roots := s.linkRoots()
		run := roots.PreviewRepair
		if apply {
			// A repair stays within the library recorded for this file. ApplyRepair
			// repeats its preview under the filesystem lock after the safety copy.
			var path string
			if database.DB.QueryRowContext(r.Context(), "SELECT file_path FROM linked_files WHERE id=?", input.FileID).Scan(&path) != nil {
				jsonError(w, "This file changed. Preview the repair again.", 409)
				return
			}
			if !s.protectChange(w, "Before library repair", path) {
				return
			}
			run = roots.ApplyRepair
		}
		plan, err := run(input)
		if err != nil {
			jsonError(w, err.Error(), 409)
			return
		}
		if apply {
			s.changedPaths(plan.OldPath, plan.NewPath, plan.OldSource, plan.NewSource)
			title := "Library repair applied"
			if plan.Undo {
				title = "Library repair undone"
			}
			database.Record("link", "repair/"+strconv.FormatInt(input.FileID, 10), title, plan.Action+" · "+plan.NewPath, "/repairs", false)
		}
		jsonOK(w, plan)
	}
}
