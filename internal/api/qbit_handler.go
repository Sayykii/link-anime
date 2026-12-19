package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"link-anime/internal/database"
	"link-anime/internal/models"
	"link-anime/internal/qbit"
	"link-anime/internal/rss"
)

func (s *Server) handleQbitTorrents(w http.ResponseWriter, r *http.Request) {
	client := s.Qbit.Load()
	if client == nil || !client.IsConfigured() {
		jsonError(w, "qBittorrent not configured", http.StatusBadRequest)
		return
	}

	category := r.URL.Query().Get("category")
	if category == "" {
		category = settingOr("qbit_category", s.Config.QbitCategory)
	}

	torrents, err := client.ListTorrents(category)
	if err != nil {
		jsonError(w, err.Error(), http.StatusInternalServerError)
		return
	}

	if torrents == nil {
		jsonOK(w, []interface{}{})
		return
	}

	rss.AttachTitles(torrents)
	jsonOK(w, torrents)
}

func (s *Server) handleQbitAdd(w http.ResponseWriter, r *http.Request) {
	client := s.Qbit.Load()
	if client == nil || !client.IsConfigured() {
		jsonError(w, "qBittorrent not configured", http.StatusBadRequest)
		return
	}

	var req struct {
		InfoHash string
		Title    string
		Magnet   string `json:"magnet"`
		Category string `json:"category"`
		SavePath string `json:"savePath"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, "invalid request", http.StatusBadRequest)
		return
	}

	if req.Magnet == "" {
		jsonError(w, "magnet is required", http.StatusBadRequest)
		return
	}

	if req.Category == "" {
		req.Category = settingOr("qbit_category", s.Config.QbitCategory)
	}

	hash, err := client.Add(req.Magnet, req.Category, req.SavePath, req.InfoHash, "")
	if errors.Is(err, qbit.ErrDuplicate) {
		jsonError(w, err.Error(), 409)
		return
	}
	if req.Title == "" {
		req.Title = "Manual download"
	}
	if err != nil {
		database.Record("downloads", req.InfoHash, req.Title, "Could not add download", "/downloads?tab=torrents", true)
		jsonError(w, err.Error(), 502)
		return
	}
	database.Record("downloads", hash, req.Title, "Submitted to qBittorrent", "/downloads?tab=torrents", false)

	jsonOK(w, map[string]bool{"ok": true})
}

func (s *Server) handleQbitDelete(w http.ResponseWriter, r *http.Request) {
	client := s.Qbit.Load()
	if client == nil || !client.IsConfigured() {
		jsonError(w, "qBittorrent not configured", http.StatusBadRequest)
		return
	}

	var req struct {
		Hash        string `json:"hash"`
		DeleteFiles bool   `json:"deleteFiles"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, "invalid request", http.StatusBadRequest)
		return
	}

	if req.Hash == "" {
		jsonError(w, "hash is required", http.StatusBadRequest)
		return
	}

	if err := client.DeleteTorrent(req.Hash, req.DeleteFiles); err != nil {
		jsonError(w, err.Error(), http.StatusInternalServerError)
		return
	}

	if req.DeleteFiles {
		s.wakeIndex()
	}
	jsonOK(w, map[string]bool{"ok": true})
}

func (s *Server) handleQbitTest(w http.ResponseWriter, r *http.Request) {
	client := s.Qbit.Load()
	if r.Method == http.MethodPost {
		var req models.Settings
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			jsonError(w, "invalid request", 400)
			return
		}
		if err := s.validateServerChange(req); err != nil {
			jsonError(w, err.Error(), http.StatusBadRequest)
			return
		}
		if req.QbitPass == maskedSecret {
			req.QbitPass = settingOr("qbit_pass", s.Config.QbitPass)
		}
		client = newQbitClient(req.QbitURL, req.QbitUser, req.QbitPass)
	}
	if client == nil || !client.IsConfigured() {
		jsonError(w, "qBittorrent not configured", http.StatusBadRequest)
		return
	}

	if err := client.Login(); err != nil {
		jsonError(w, err.Error(), http.StatusInternalServerError)
		return
	}

	jsonOK(w, map[string]bool{"ok": true})
}
