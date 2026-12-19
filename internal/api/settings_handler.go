package api

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strconv"

	"link-anime/internal/auth"
	"link-anime/internal/database"
	"link-anime/internal/models"
)

const maskedSecret = "********"

// A masked field means "keep the current value" only for the same server.
// Check this before saving and before testing an unsaved draft.
func (s *Server) validateServerChange(req models.Settings) error {
	if req.QbitURL != "" && req.QbitURL != settingOr("qbit_url", s.Config.QbitURL) &&
		(req.QbitPass == maskedSecret || req.QbitPass == "" && settingOr("qbit_pass", s.Config.QbitPass) != "") {
		return fmt.Errorf("enter the password for the new qBittorrent URL")
	}
	if req.ShokoURL != "" && req.ShokoURL != settingOr("shoko_url", s.Config.ShokoURL) &&
		(req.ShokoAPIKey == maskedSecret || req.ShokoAPIKey == "" && settingOr("shoko_apikey", s.Config.ShokoAPIKey) != "") {
		return fmt.Errorf("enter the API key for the new Shoko URL")
	}
	return nil
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	settings := models.Settings{
		QbitURL:      settingOr("qbit_url", s.Config.QbitURL),
		QbitUser:     settingOr("qbit_user", s.Config.QbitUser),
		QbitPass:     settingOr("qbit_pass", s.Config.QbitPass),
		QbitCategory: settingOr("qbit_category", s.Config.QbitCategory),
		ShokoURL:     settingOr("shoko_url", s.Config.ShokoURL),
		ShokoWebURL:  settingOr("shoko_web_url", ""),
		ShokoAPIKey:  settingOr("shoko_apikey", s.Config.ShokoAPIKey),
		NotifyURL:    settingOr("notify_url", s.Config.NotifyURL),
		DownloadDir:  s.getDownloadDir(),
		MediaDir:     s.getMediaDir(),
		MoviesDir:    s.getMoviesDir(),
	}

	if settings.QbitPass != "" {
		settings.QbitPass = maskedSecret
	}
	if settings.ShokoAPIKey != "" {
		settings.ShokoAPIKey = maskedSecret
	}

	jsonOK(w, settings)
}

func (s *Server) handleUpdateSettings(w http.ResponseWriter, r *http.Request) {
	var req models.Settings
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, "invalid request", http.StatusBadRequest)
		return
	}

	if err := s.validateServerChange(req); err != nil {
		jsonError(w, err.Error(), http.StatusBadRequest)
		return
	}
	if req.ShokoWebURL != "" && webUIBase(req.ShokoWebURL) == "" {
		jsonError(w, "Use an HTTP or HTTPS browser URL without credentials, query or fragment.", 400)
		return
	}
	pairs := map[string]string{
		"shoko_web_url": req.ShokoWebURL,
		"qbit_url":      req.QbitURL,
		"qbit_user":     req.QbitUser,
		"qbit_category": req.QbitCategory,
		"shoko_url":     req.ShokoURL,
		"notify_url":    req.NotifyURL,
		"download_dir":  req.DownloadDir,
		"media_dir":     req.MediaDir,
		"movies_dir":    req.MoviesDir,
	}

	if req.ShokoAPIKey != maskedSecret {
		pairs["shoko_apikey"] = req.ShokoAPIKey
	}
	if req.QbitPass != "" && req.QbitPass != maskedSecret {
		pairs["qbit_pass"] = req.QbitPass
	}

	for key, value := range pairs {
		if err := database.SetSetting(key, value); err != nil {
			jsonError(w, fmt.Sprintf("failed to save %s: %v", key, err), http.StatusInternalServerError)
			return
		}
	}

	// Reinitialize clients with new settings
	s.ReinitClients()
	s.wakeIndex()

	jsonOK(w, map[string]bool{"ok": true})
}

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Current string `json:"current"`
		New     string `json:"new"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, "invalid request", http.StatusBadRequest)
		return
	}

	if !auth.CheckPassword(req.Current) {
		jsonError(w, "current password is incorrect", http.StatusUnauthorized)
		return
	}

	if len(req.New) < 4 {
		jsonError(w, "new password must be at least 4 characters", http.StatusBadRequest)
		return
	}

	if err := auth.ChangePassword(req.New); err != nil {
		jsonError(w, "failed to change password", http.StatusInternalServerError)
		return
	}

	jsonOK(w, map[string]bool{"ok": true})
}

func (s *Server) handleGenerateAPIKey(w http.ResponseWriter, r *http.Request) {
	key, err := auth.GenerateAPIKey()
	if err != nil {
		jsonError(w, "failed to generate API key", http.StatusInternalServerError)
		return
	}
	jsonOK(w, map[string]string{"apiKey": key})
}

func (s *Server) handleGetAPIKey(w http.ResponseWriter, r *http.Request) {
	key := auth.GetAPIKey()
	jsonOK(w, map[string]string{"apiKey": key})
}

func (s *Server) handleDeleteAPIKey(w http.ResponseWriter, r *http.Request) {
	if err := auth.DeleteAPIKey(); err != nil {
		jsonError(w, "failed to delete API key", http.StatusInternalServerError)
		return
	}
	jsonOK(w, map[string]bool{"ok": true})
}

// ReinitClients updates qbit, shoko, and notifier with current DB settings.
// Exported so main.go can call it on startup to pick up DB-saved credentials.
func (s *Server) ReinitClients() {
	qbitURL := settingOr("qbit_url", s.Config.QbitURL)
	qbitUser := settingOr("qbit_user", s.Config.QbitUser)
	qbitPass := settingOr("qbit_pass", s.Config.QbitPass)

	if qbitURL != "" {
		s.Qbit.Store(newQbitClient(qbitURL, qbitUser, qbitPass))
		log.Printf("[settings] qBit client re-initialized: %s", qbitURL)
	} else {
		s.Qbit.Store(nil)
	}

	shokoURL := settingOr("shoko_url", s.Config.ShokoURL)
	shokoKey := settingOr("shoko_apikey", s.Config.ShokoAPIKey)
	if shokoURL != "" {
		s.Shoko.Store(newShokoClient(shokoURL, shokoKey))
		log.Printf("[settings] Shoko client re-initialized: url=%s apikey=%v", shokoURL, shokoKey != "")
	} else {
		s.Shoko.Store(nil)
		log.Printf("[settings] Shoko not configured (no URL)")
	}

	notifyURL := settingOr("notify_url", s.Config.NotifyURL)
	s.Notifier.Store(newNotifier(notifyURL))
}

func settingOr(key, fallback string) string {
	if v, err := database.GetSetting(key); err == nil && v != "" {
		return v
	}
	return fallback
}

// Port returns the server port.
func (s *Server) Port() string {
	return ":" + strconv.Itoa(s.Config.Port)
}
