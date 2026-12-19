package api

import (
	"net/http"

	"link-anime/internal/parser"
	"link-anime/internal/scanner"
)

func (s *Server) handleGetDownloads(w http.ResponseWriter, r *http.Request) {
	v := s.readIndex(w, r, scanner.Downloads)
	if v != nil {
		jsonOK(w, v.Downloads)
	}
}

func (s *Server) handleParseRelease(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	if name == "" {
		jsonError(w, "name parameter required", http.StatusBadRequest)
		return
	}

	jsonOK(w, parser.ParseReleaseName(name))
}
