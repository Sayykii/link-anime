package api

import (
	"encoding/json"
	"net/http"
	"strconv"

	"link-anime/internal/database"
	"link-anime/internal/qbit"
)

func (s *Server) handleActivity(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	before, _ := strconv.ParseInt(q.Get("before"), 10, 64)
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit < 1 || limit > 100 {
		limit = 50
	}
	events, err := database.Events(before, q.Get("attention") == "true", q.Get("kind"), limit)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	jsonOK(w, events)
}
func (s *Server) handleDismiss(w http.ResponseWriter, r *http.Request) {
	var input struct{ ID int64 }
	if json.NewDecoder(r.Body).Decode(&input) != nil || input.ID <= 0 {
		jsonError(w, "choose an event", 400)
		return
	}
	if _, err := database.DB.Exec("UPDATE activity SET attention=0 WHERE id=?", input.ID); err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	jsonOK(w, true)
}
func (s *Server) handleQbitControl(w http.ResponseWriter, r *http.Request) {
	var input struct{ Hash, Action string }
	if json.NewDecoder(r.Body).Decode(&input) != nil || !qbit.ValidHash(input.Hash) || (input.Action != "pause" && input.Action != "resume") {
		jsonError(w, "choose one torrent and action", 400)
		return
	}
	c := s.Qbit.Load()
	if c == nil {
		jsonError(w, "qBittorrent unavailable", 400)
		return
	}
	if err := c.Control(input.Hash, input.Action); err != nil {
		jsonError(w, err.Error(), 502)
		return
	}
	jsonOK(w, true)
}
func (s *Server) handleRSSAction(w http.ResponseWriter, r *http.Request) {
	var input struct {
		ID             int64
		Status, Action string
	}
	if s.Poller == nil || json.NewDecoder(r.Body).Decode(&input) != nil || input.ID <= 0 {
		jsonError(w, "choose an RSS match", 400)
		return
	}
	if err := s.Poller.Act(input.ID, input.Status, input.Action); err != nil {
		jsonError(w, err.Error(), 409)
		return
	}
	jsonOK(w, true)
}
