package api

import (
	"fmt"
	"net/http"
	"path/filepath"
	"slices"

	"link-anime/internal/models"
	"link-anime/internal/scanner"
)

func (s *Server) libraryIndex() *scanner.Index {
	s.indexOnce.Do(func() { s.index = scanner.NewIndex(s.Config.DataDir) })
	return s.index
}

func (s *Server) storageRoot(k scanner.Kind) string {
	switch k {
	case scanner.Shows:
		return s.getMediaDir()
	case scanner.Movies:
		return s.getMoviesDir()
	default:
		return s.getDownloadDir()
	}
}

func (s *Server) readIndex(w http.ResponseWriter, r *http.Request, k scanner.Kind) *scanner.Snapshot {
	idx, root := s.libraryIndex(), s.storageRoot(k)
	var v *scanner.Snapshot
	var err error
	if r.URL.Query().Get("refresh") == "true" {
		v, _, err = idx.Refresh(r.Context(), k, root, false, nil)
	} else {
		v, err = idx.View(r.Context(), k, root)
	}
	w.Header().Set("Cache-Control", "private, no-store")
	if err != nil {
		if v == nil {
			jsonError(w, fmt.Sprintf("Couldn’t read %s. Check the storage mount in System health.", k), http.StatusServiceUnavailable)
			return nil
		}
		w.Header().Add("X-Library-Stale", string(k))
	}
	return v
}

func (s *Server) handleGetShows(w http.ResponseWriter, r *http.Request) {
	v := s.readIndex(w, r, scanner.Shows)
	if v == nil {
		return
	}
	if r.URL.Query().Get("summary") == "true" {
		jsonOK(w, v.ShowList)
		return
	}
	jsonOK(w, v.Shows)
}
func (s *Server) handleGetMovies(w http.ResponseWriter, r *http.Request) {
	v := s.readIndex(w, r, scanner.Movies)
	if v == nil {
		return
	}
	if r.URL.Query().Get("summary") == "true" {
		jsonOK(w, v.MovieList)
		return
	}
	jsonOK(w, v.Movies)
}

// Only return an existing top-level folder from the selected root. The
// request path is a lookup key and never used to open a file.
func (s *Server) handleFolder(w http.ResponseWriter, r *http.Request) {
	k := scanner.Kind(r.URL.Query().Get("kind"))
	if k != scanner.Shows && k != scanner.Movies {
		jsonError(w, "Choose a library.", 400)
		return
	}
	v := s.readIndex(w, r, k)
	if v == nil {
		return
	}
	path := r.URL.Query().Get("path")
	for _, f := range v.Shows {
		if f.Path == path {
			jsonOK(w, f)
			return
		}
	}
	for _, f := range v.Movies {
		if f.Path == path {
			jsonOK(w, f)
			return
		}
	}
	jsonError(w, "Folder no longer in the library. Refresh to check again.", 404)
}

func (s *Server) handleGetStats(w http.ResponseWriter, r *http.Request) {
	shows := s.readIndex(w, r, scanner.Shows)
	if shows == nil {
		return
	}
	movies := s.readIndex(w, r, scanner.Movies)
	if movies == nil {
		return
	}
	jsonOK(w, map[string]any{"shows": len(shows.Shows), "seasons": shows.Seasons, "episodes": shows.Episodes, "movies": len(movies.Movies), "size": shows.Size + movies.Size})
}

func (s *Server) rootsReady(kinds ...scanner.Kind) error {
	for _, k := range kinds {
		if err := s.libraryIndex().Check(k, s.storageRoot(k)); err != nil {
			return fmt.Errorf("check %s in System health before continuing: %w", k, err)
		}
	}
	return nil
}

func (s *Server) canLink(items []models.LinkRequest) error {
	required := []scanner.Kind{scanner.Downloads}
	shows, movies := false, false
	for _, req := range items {
		if req.Type == "series" {
			shows = true
		} else {
			movies = true
		}
	}
	if shows {
		required = append(required, scanner.Shows)
	}
	if movies {
		required = append(required, scanner.Movies)
	}
	return s.rootsReady(required...)
}

func (s *Server) BeforeAutoLink(req models.LinkRequest) error {
	return s.canLink([]models.LinkRequest{req})
}

func (s *Server) Linked(req models.LinkRequest) {
	kind := scanner.Shows
	if req.Type == "movie" {
		kind = scanner.Movies
	}
	root, dl := s.storageRoot(kind), s.getDownloadDir()
	idx := s.libraryIndex()
	idx.Changed(kind, root, filepath.Join(root, req.Name))
	idx.Changed(scanner.Downloads, dl, filepath.Join(dl, req.Source))
	s.wakeIndex()
}

func (s *Server) changedPaths(paths ...string) {
	for _, k := range []scanner.Kind{scanner.Shows, scanner.Movies, scanner.Downloads} {
		s.libraryIndex().Changed(k, s.storageRoot(k), paths...)
	}
	s.wakeIndex()
}

func (s *Server) Completed(torrents []models.TorrentStatus) {
	root := s.getDownloadDir()
	for _, t := range torrents {
		// qBittorrent and link-anime can see different mount prefixes.
		for _, p := range []string{t.ContentPath, t.Name} {
			name := filepath.Base(p)
			if name != "." && filepath.IsLocal(name) {
				s.libraryIndex().Changed(scanner.Downloads, root, filepath.Join(root, name))
			}
		}
	}
	s.wakeIndex()
}

func (s *Server) wakeIndex() {
	select {
	case s.scanWake <- struct{}{}:
	default:
	}
}

// Limit mount checks to the affected libraries. Downloads are always
// required to check that the source of a hardlink is still available.
func (s *Server) canChangeLibrary(w http.ResponseWriter, paths ...string) bool {
	kinds := []scanner.Kind{scanner.Downloads}
	for _, k := range []scanner.Kind{scanner.Shows, scanner.Movies} {
		root := s.storageRoot(k)
		if len(paths) == 0 || slices.ContainsFunc(paths, func(path string) bool {
			rel, err := filepath.Rel(root, path)
			return err == nil && filepath.IsLocal(rel)
		}) {
			kinds = append(kinds, k)
		}
	}
	if err := s.rootsReady(kinds...); err != nil {
		jsonError(w, err.Error(), 503)
		return false
	}
	return true
}

func (s *Server) protectChange(w http.ResponseWriter, reason string, paths ...string) bool {
	return s.canChangeLibrary(w, paths...) && s.protect(w, reason) && s.canChangeLibrary(w, paths...)
}
