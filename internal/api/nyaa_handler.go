package api

import (
	"net/http"

	"link-anime/internal/nyaa"
)

func (s *Server) handleNyaaSearch(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query().Get("q")
	if query == "" {
		jsonError(w, "q parameter required", http.StatusBadRequest)
		return
	}

	filter := r.URL.Query().Get("filter")
	category := r.URL.Query().Get("category")

	results, err := nyaa.Search(query, filter, category)
	if err != nil {
		jsonError(w, err.Error(), http.StatusInternalServerError)
		return
	}

	if results == nil {
		jsonOK(w, []interface{}{})
		return
	}

	jsonOK(w, results)
}

func (s *Server) handleShokoScan(w http.ResponseWriter, r *http.Request) {
	client := s.Shoko.Load()
	if client == nil || !client.IsConfigured() {
		jsonError(w, "Shoko not configured", http.StatusBadRequest)
		return
	}

	if err := client.ScanAllManagedFolders(); err != nil {
		jsonError(w, err.Error(), http.StatusInternalServerError)
		return
	}

	jsonOK(w, map[string]bool{"ok": true})
}
