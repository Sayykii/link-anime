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

	series, err := client.DetailsContext(r.Context(), id, r.URL.Query().Get("refresh") == "true")
	browseResponse(w, r, series, err, func() (*shoko.ShokoSeries, bool) { return client.PreviousDetails(id) })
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

	all := r.URL.Query().Get("allTypes") == "true"
	episodes, err := client.SeriesEpisodesContext(r.Context(), id, includeMissing, all, r.URL.Query().Get("refresh") == "true")
	browseResponse(w, r, episodes, err, func() ([]shoko.ShokoEpisode, bool) { return client.PreviousSeriesEpisodes(id, includeMissing, all) })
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
	catalog, err := client.CatalogContext(r.Context(), r.URL.Query().Get("refresh") == "true")
	browseResponse(w, r, catalog, err, client.PreviousCatalog)
}

// Cached fallback is opt-in. Endpoints used to make decisions continue to
// fail closed, including older clients that don't understand the header.
func browseResponse[T any](w http.ResponseWriter, r *http.Request, value T, err error, previous func() (T, bool)) {
	w.Header().Set("Cache-Control", "private, no-store")
	if err != nil {
		if r.URL.Query().Get("cached") == "true" {
			if last, ok := previous(); ok {
				w.Header().Set("X-Shoko-Stale", "true")
				jsonOK(w, last)
				return
			}
		}
		jsonError(w, err.Error(), 502)
		return
	}
	jsonOK(w, value)
}

// Check the requested folder itself and its parent on disk for edits.
func (s *Server) isFolder(path string) bool {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return false
	}
	for _, k := range []scanner.Kind{scanner.Shows, scanner.Movies} {
		root := s.storageRoot(k)
		if s.libraryIndex().Check(k, root) != nil {
			continue
		}
		parent := filepath.Dir(path)
		if parent != root {
			if k != scanner.Shows || filepath.Dir(parent) != root || scanner.LibrarySeasonNumber(filepath.Base(path)) < 0 {
				continue
			}
			if f, err := os.Lstat(parent); err != nil || !f.IsDir() {
				continue
			}
		}
		f, err := os.Lstat(path)
		return err == nil && f.IsDir()
	}
	return false
}

func (s *Server) handleShokoFolderMap(w http.ResponseWriter, r *http.Request) {
	client := s.Shoko.Load()
	if client == nil {
		jsonError(w, "Shoko not configured", 400)
		return
	}
	var paths []string
	for _, k := range []scanner.Kind{scanner.Shows, scanner.Movies} {
		v, err := s.libraryIndex().View(r.Context(), k, s.storageRoot(k))
		if err != nil {
			w.Header().Add("X-Library-Stale", string(k))
		}
		if v != nil {
			paths = append(paths, v.Folders...)
		}
	}
	if len(paths) == 0 {
		if r.URL.Query().Get("byPath") == "true" {
			jsonOK(w, map[string]any{"matches": map[string]shoko.FolderMapping{}, "fileLookupFailed": false})
			return
		}
		jsonOK(w, map[string]shoko.FolderMapping{})
		return
	}
	catalog, err := client.CatalogContext(r.Context(), false)
	if err != nil {
		jsonError(w, err.Error(), 502)
		return
	}
	overrides, err := database.FolderMatches(client.ServerURL())
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	files, err := client.FoldersContext(r.Context(), r.URL.Query().Get("refresh") == "true")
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
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil || !s.isFolder(input.Path) {
		jsonError(w, "Choose an existing library folder", 400)
		return
	}
	if input.ShokoID != nil && *input.ShokoID != 0 {
		catalog, err := client.ForVerification().CatalogContext(r.Context(), true)
		if err != nil {
			jsonError(w, err.Error(), 502)
			return
		}
		if !slices.ContainsFunc(catalog, func(series shoko.SeriesSummary) bool { return series.ID == *input.ShokoID }) {
			jsonError(w, "Series not found in Shoko", 400)
			return
		}
	}
	if client != s.Shoko.Load() || !s.isFolder(input.Path) {
		jsonError(w, "Folder or server changed. Refresh first.", 409)
		return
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
