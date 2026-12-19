package api

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"link-anime/internal/database"
	"link-anime/internal/models"
	"link-anime/internal/qbit"
	"link-anime/internal/rss"
)

// Resolve only the requested public torrent identities. Neither this lookup
// nor refreshing the guides makes a call to Shoko or the download client.
func (s *Server) handleGuides(w http.ResponseWriter, r *http.Request) {
	var input struct {
		AniDB   int      `json:"anidb"`
		Hashes  []string `json:"hashes"`
		Refresh bool     `json:"refresh"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&input) != nil || input.AniDB < 0 || len(input.Hashes) > 500 {
		jsonError(w, "invalid release lookup", http.StatusBadRequest)
		return
	}
	for _, hash := range input.Hashes {
		if !qbit.ValidHash(hash) {
			jsonError(w, "invalid release identity", http.StatusBadRequest)
			return
		}
	}
	if s.Guides == nil {
		jsonError(w, "guides unavailable", http.StatusServiceUnavailable)
		return
	}
	if input.Refresh && !s.Guides.RequestRefresh() {
		jsonError(w, "A guide refresh is running or just finished. Try again in a minute.", http.StatusTooManyRequests)
		return
	}
	jsonOK(w, s.Guides.Lookup(input.AniDB, input.Hashes))
}

// The live stream already covers the configured category. Return only
// the state of exact matches elsewhere, without unrelated names or paths.
func (s *Server) handleDiscoveryTransfers(w http.ResponseWriter, r *http.Request) {
	var hashes []string
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&hashes) != nil || len(hashes) > 100 {
		jsonError(w, "invalid transfer lookup", http.StatusBadRequest)
		return
	}
	for _, hash := range hashes {
		if !qbit.ValidHash(hash) {
			jsonError(w, "invalid release identity", http.StatusBadRequest)
			return
		}
	}
	type progress struct {
		State    string  `json:"state"`
		Progress float64 `json:"progress"`
	}
	result := map[string]progress{}
	client := s.Qbit.Load()
	category := settingOr("qbit_category", s.Config.QbitCategory)
	if client != nil && client.IsConfigured() && category != "" && len(hashes) > 0 {
		list, err := client.FindTorrents(hashes)
		if err != nil {
			jsonError(w, "Could not verify transfers in other categories.", http.StatusBadGateway)
			return
		}
		for _, t := range list {
			if t.Category != category {
				result[t.Hash] = progress{t.State, t.Progress}
			}
		}
	}
	jsonOK(w, result)
}

// Inbox visibility is a preference. It never approves or rejects the RSS
// match and never dismisses a separate operational alert.
func (s *Server) handleInbox(w http.ResponseWriter, _ *http.Request) {
	pending, err := rss.Pending()
	if err != nil {
		jsonError(w, "could not load pending matches", 500)
		return
	}
	if pending == nil {
		pending = []models.RSSMatch{}
	}
	rows, err := database.DB.Query(`SELECT substr(key,7),value FROM settings WHERE key GLOB 'inbox/*' AND (value='-1' OR CAST(value AS INTEGER)>unixepoch())`)
	if err != nil {
		jsonError(w, "could not load review preferences", 500)
		return
	}
	defer rows.Close()
	marks := map[string]int64{}
	for rows.Next() {
		var key string
		var until int64
		if err := rows.Scan(&key, &until); err != nil {
			jsonError(w, "could not load review preference", 500)
			return
		}
		marks[key] = until
	}
	if rows.Err() != nil {
		jsonError(w, "could not load all review preferences", 500)
		return
	}
	jsonOK(w, map[string]any{"pending": pending, "marks": marks})
}

func (s *Server) handleInboxMark(w http.ResponseWriter, r *http.Request) {
	var input struct{ ID, Action string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&input) != nil || len(input.ID) > 2048 {
		jsonError(w, "invalid review", 400)
		return
	}
	kind, ref, _ := strings.Cut(input.ID, "/")
	if (kind != "rss" && kind != "link" && kind != "upgrade" && kind != "ambiguous") || ref == "" || strings.ContainsRune(ref, 0) {
		jsonError(w, "invalid review item", 400)
		return
	}
	key := "inbox/" + input.ID
	var err error
	var until int64
	switch input.Action {
	case "restore":
		_, err = database.DB.Exec("DELETE FROM settings WHERE key=?", key)
	case "snooze", "dismiss":
		until = -1
		if input.Action == "snooze" {
			until = time.Now().Add(24 * time.Hour).Unix()
		}
		err = database.SetSetting(key, strconv.FormatInt(until, 10))
	default:
		jsonError(w, "choose snooze, dismiss or restore", 400)
		return
	}
	if err != nil {
		jsonError(w, "could not save review preference", 500)
		return
	}
	jsonOK(w, until)
}
