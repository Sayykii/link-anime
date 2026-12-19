package api

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"

	"link-anime/internal/database"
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
	if err != nil || id < 1 {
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
	if err != nil || id < 1 {
		jsonError(w, "invalid series ID", http.StatusBadRequest)
		return
	}

	includeMissing := r.URL.Query().Get("includeMissing") == "true"

	episodes, err := client.SeriesEpisodes(id, includeMissing, r.URL.Query().Get("allTypes") == "true")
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

func (s *Server) handleShokoCatalog(w http.ResponseWriter, r *http.Request) {
	client := s.Shoko.Load()
	if client == nil {
		jsonError(w, "Shoko not configured", 400)
		return
	}
	catalog, err := client.Catalog(r.URL.Query().Get("refresh") == "true")
	if err != nil {
		jsonError(w, err.Error(), 502)
		return
	}
	jsonOK(w, catalog)
}

func (s *Server) libraryFolders() []string {
	var paths []string
	shows := s.getMediaDir()
	for _, root := range []string{shows, s.getMoviesDir()} {
		entries, _ := os.ReadDir(root)
		for _, entry := range entries {
			if entry.IsDir() {
				path := filepath.Join(root, entry.Name())
				paths = append(paths, path)
				if root == shows {
					seasons, _ := os.ReadDir(path)
					for _, season := range seasons {
						if season.IsDir() && scanner.LibrarySeasonNumber(season.Name()) >= 0 {
							paths = append(paths, filepath.Join(path, season.Name()))
						}
					}
				}
			}
		}
	}
	return paths
}

func (s *Server) handleShokoFolderMap(w http.ResponseWriter, r *http.Request) {
	client := s.Shoko.Load()
	if client == nil {
		jsonError(w, "Shoko not configured", 400)
		return
	}
	paths := s.libraryFolders()
	if len(paths) == 0 {
		if r.URL.Query().Get("byPath") == "true" {
			jsonOK(w, map[string]any{"matches": map[string]shoko.FolderMapping{}, "fileLookupFailed": false})
			return
		}
		jsonOK(w, map[string]shoko.FolderMapping{})
		return
	}
	catalog, err := client.Catalog(false)
	if err != nil {
		jsonError(w, err.Error(), 502)
		return
	}
	overrides, err := database.FolderMatches(client.ServerURL())
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	files, err := client.BuildFolderMap(r.URL.Query().Get("refresh") == "true")
	matches := shoko.MatchFolders(paths, catalog, files, overrides)
	if r.URL.Query().Get("byPath") == "true" {
		jsonOK(w, map[string]any{"matches": matches, "fileLookupFailed": err != nil})
		return
	}
	// Preserve the name-keyed response for existing clients.
	byName := map[string]shoko.FolderMapping{}
	shows, movies := s.getMediaDir(), s.getMoviesDir()
	for _, path := range paths {
		if filepath.Dir(path) != shows && filepath.Dir(path) != movies {
			continue
		}
		if m, ok := matches[path]; ok && m.ShokoID > 0 {
			byName[filepath.Base(path)] = m
		}
	}
	jsonOK(w, byName)
}

func (s *Server) handleSaveFolderMatch(w http.ResponseWriter, r *http.Request) {
	client := s.Shoko.Load()
	if client == nil {
		jsonError(w, "Shoko not configured", 400)
		return
	}
	var input struct {
		Path    string
		ShokoID *int
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil || !slices.Contains(s.libraryFolders(), input.Path) {
		jsonError(w, "Choose an existing library folder", 400)
		return
	}
	if input.ShokoID != nil && *input.ShokoID != 0 {
		catalog, err := client.Catalog(false)
		if err != nil {
			jsonError(w, err.Error(), 502)
			return
		}
		if !slices.ContainsFunc(catalog, func(series shoko.SeriesSummary) bool { return series.ID == *input.ShokoID }) {
			jsonError(w, "Series not found in Shoko", 400)
			return
		}
	}
	if err := database.SaveFolderMatch(client.ServerURL(), input.Path, input.ShokoID); err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	jsonOK(w, map[string]bool{"ok": true})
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
		if err := s.validateServerChange(req); err != nil {
			jsonError(w, err.Error(), http.StatusBadRequest)
			return
		}
		if req.ShokoAPIKey == maskedSecret {
			req.ShokoAPIKey = settingOr("shoko_apikey", s.Config.ShokoAPIKey)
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
