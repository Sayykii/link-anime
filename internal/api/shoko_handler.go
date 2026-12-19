package api

import (
	"encoding/json"
	"net/http"
	"strconv"

	"link-anime/internal/models"
	"link-anime/internal/scanner"
	"link-anime/internal/shoko"

	"github.com/go-chi/chi/v5"
)

func (s *Server) handleShokoSeries(w http.ResponseWriter, r *http.Request) {
	client := s.Shoko.Load()
	if client == nil || !client.IsConfigured() {
		jsonError(w, "Shoko not configured", http.StatusBadRequest)
		return
	}

	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	pageSize, _ := strconv.Atoi(r.URL.Query().Get("pageSize"))
	if pageSize < 1 || pageSize > 100 {
		pageSize = 50
	}

	series, total, err := client.GetSeries(page, pageSize)
	if err != nil {
		jsonError(w, err.Error(), http.StatusInternalServerError)
		return
	}

	jsonOK(w, map[string]interface{}{
		"series": series,
		"total":  total,
	})
}

func (s *Server) handleShokoSeriesSearch(w http.ResponseWriter, r *http.Request) {
	client := s.Shoko.Load()
	if client == nil || !client.IsConfigured() {
		jsonError(w, "Shoko not configured", http.StatusBadRequest)
		return
	}

	query := r.URL.Query().Get("q")
	if query == "" {
		jsonError(w, "q parameter required", http.StatusBadRequest)
		return
	}

	results, err := client.SearchSeries(query)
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

func (s *Server) handleShokoSeriesDetail(w http.ResponseWriter, r *http.Request) {
	client := s.Shoko.Load()
	if client == nil || !client.IsConfigured() {
		jsonError(w, "Shoko not configured", http.StatusBadRequest)
		return
	}

	id, err := strconv.Atoi(chi.URLParam(r, "id"))
	if err != nil {
		jsonError(w, "invalid series ID", http.StatusBadRequest)
		return
	}

	series, err := client.GetSeriesDetails(id)
	if err != nil {
		jsonError(w, err.Error(), http.StatusInternalServerError)
		return
	}

	jsonOK(w, series)
}

func (s *Server) handleShokoSeriesEpisodes(w http.ResponseWriter, r *http.Request) {
	client := s.Shoko.Load()
	if client == nil || !client.IsConfigured() {
		jsonError(w, "Shoko not configured", http.StatusBadRequest)
		return
	}

	id, err := strconv.Atoi(chi.URLParam(r, "id"))
	if err != nil {
		jsonError(w, "invalid series ID", http.StatusBadRequest)
		return
	}

	includeMissing := r.URL.Query().Get("includeMissing") == "true"

	episodes, err := client.GetSeriesEpisodes(id, includeMissing)
	if err != nil {
		jsonError(w, err.Error(), http.StatusInternalServerError)
		return
	}

	if episodes == nil {
		jsonOK(w, []interface{}{})
		return
	}

	jsonOK(w, episodes)
}

func (s *Server) handleShokoDashboard(w http.ResponseWriter, r *http.Request) {
	client := s.Shoko.Load()
	if client == nil || !client.IsConfigured() {
		jsonError(w, "Shoko not configured", http.StatusBadRequest)
		return
	}

	// Fetch all dashboard data concurrently
	type result struct {
		key string
		val interface{}
		err error
	}

	ch := make(chan result, 4)

	go func() {
		stats, err := client.GetDashboardStats()
		ch <- result{"stats", stats, err}
	}()
	go func() {
		recent, err := client.GetRecentlyAddedEpisodes(10)
		ch <- result{"recentlyAdded", recent, err}
	}()
	go func() {
		cw, err := client.GetContinueWatching(10)
		ch <- result{"continueWatching", cw, err}
	}()
	go func() {
		cal, err := client.GetCalendar(7)
		ch <- result{"calendar", cal, err}
	}()

	data := map[string]interface{}{}
	unavailable := []string{}
	for i := 0; i < 4; i++ {
		r := <-ch
		if r.err != nil {
			// Don't fail the whole response if one section errors
			data[r.key] = nil
			unavailable = append(unavailable, r.key)
		} else {
			data[r.key] = r.val
		}
	}

	data["unavailable"] = unavailable
	jsonOK(w, data)
}

func (s *Server) handleShokoFolderMap(w http.ResponseWriter, r *http.Request) {
	client := s.Shoko.Load()
	if client == nil || !client.IsConfigured() {
		jsonError(w, "Shoko not configured", http.StatusBadRequest)
		return
	}

	// Collect folder names from both series and movies dirs
	var folderNames []string

	mediaDir := s.getMediaDir()
	shows, err := scanner.ScanLibrary(mediaDir)
	if err == nil {
		for _, show := range shows {
			folderNames = append(folderNames, show.Name)
		}
	}

	moviesDir := s.getMoviesDir()
	movies, err := scanner.ScanMovies(moviesDir)
	if err == nil {
		for _, movie := range movies {
			folderNames = append(folderNames, movie.Name)
		}
	}

	seriesMap, err := client.GetFolderSeriesMap(folderNames)
	if err != nil {
		jsonError(w, err.Error(), http.StatusInternalServerError)
		return
	}

	jsonOK(w, shoko.BuildFolderMappingResponse(seriesMap))
}

func (s *Server) handleShokoImage(w http.ResponseWriter, r *http.Request) {
	client := s.Shoko.Load()
	if client == nil || !client.IsConfigured() {
		http.Error(w, "Shoko not configured", http.StatusBadRequest)
		return
	}

	// Shoko 6 addresses every image by its GUID.
	uid := chi.URLParam(r, "id")

	data, contentType, err := client.GetImage(uid)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}

	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "public, max-age=86400") // cache 24h
	w.Write(data)
}

// POST tests a draft in isolation. GET checks the running configuration.
func (s *Server) handleShokoTest(w http.ResponseWriter, r *http.Request) {
	client := s.Shoko.Load()
	if r.Method == http.MethodPost {
		var req models.Settings
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			jsonError(w, "invalid request", 400)
			return
		}
		client = newShokoClient(req.ShokoURL, req.ShokoAPIKey)
	}
	if client == nil || !client.IsConfigured() {
		jsonError(w, "Enter the Shoko server URL", 400)
		return
	}
	version, err := client.TestConnection()
	if err != nil {
		message := err.Error()
		if version != "" {
			message = "Shoko " + version + " · " + message
		}
		jsonError(w, message, http.StatusBadGateway)
		return
	}
	jsonOK(w, map[string]any{"ok": true, "version": version})
}
