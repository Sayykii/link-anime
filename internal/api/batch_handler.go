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
	if !s.protect(w, "Before batch undo") {
		return
	}
	result, err := s.linkRoots().Undo(chi.URLParam(r, "id"), req.FileIDs)
	if err != nil {
		jsonError(w, err.Error(), 400)
		return
	}
	if result.Linked > 0 {
		s.notifyRemoval("Batch undo", result.Linked)
	}
	jsonOK(w, result)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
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
			if !s.protect(w, "Before library repair") {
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
			title := "Library repair applied"
			if plan.Undo {
				title = "Library repair undone"
			}
			database.Record("link", "repair/"+strconv.FormatInt(input.FileID, 10), title, plan.Action+" · "+plan.NewPath, "/repairs", false)
		}
		jsonOK(w, plan)
	}
}
