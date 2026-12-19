package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"link-anime/internal/database"
	"link-anime/internal/linker"
	"link-anime/internal/shoko"
)

func (s *Server) handleQualityProfiles(w http.ResponseWriter, _ *http.Request) {
	server := ""
	if c := s.Shoko.Load(); c != nil {
		server = c.ServerURL()
	}
	profiles, err := database.QualityProfiles(server)
	if err != nil {
		jsonError(w, "Could not read quality preferences", 500)
		return
	}
	jsonOK(w, profiles)
}

func validProfile(p *database.QualityProfile) bool {
	if !slices.Contains([]int{0, 480, 576, 720, 1080, 1440, 2160}, p.Minimum) {
		return false
	}
	for _, list := range []*[]string{&p.Groups, &p.Codecs, &p.Sources, &p.Audio} {
		if len(*list) > 32 {
			return false
		}
		if *list == nil {
			*list = []string{}
		}
		seen := map[string]bool{}
		for i, raw := range *list {
			value := strings.TrimSpace(raw)
			key := strings.ToLower(value)
			if value == "" || len(value) > 96 || strings.ContainsAny(value, ",\r\n\x00") || seen[key] {
				return false
			}
			seen[key] = true
			(*list)[i] = value
		}
	}
	return true
}

func (s *Server) handleQualityProfile(w http.ResponseWriter, r *http.Request) {
	series, err := strconv.Atoi(chi.URLParam(r, "id"))
	var profile *database.QualityProfile
	if err != nil || series < 0 || json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&profile) != nil || profile != nil && !validProfile(profile) {
		jsonError(w, "Choose a valid minimum resolution and distinct preferences.", 400)
		return
	}
	server := ""
	if series > 0 {
		c := s.shokoClient(w)
		if c == nil {
			return
		}
		server = c.ServerURL()
		if profile != nil {
			titles, err := c.Catalog(false)
			if err != nil {
				jsonError(w, err.Error(), 502)
				return
			}
			if !slices.ContainsFunc(titles, func(t shoko.SeriesSummary) bool { return t.ID == series }) {
				jsonError(w, "Series no longer exists in Shoko", 409)
				return
			}
		}
	}
	if err := database.SaveQualityProfile(server, series, profile); err != nil {
		jsonError(w, "Could not save quality preferences", 500)
		return
	}
	jsonOK(w, profile)
}

func episodeKey(ref shoko.Reference) database.EpisodeKey {
	return database.EpisodeKey{Series: ref.Series, Episode: ref.Episode}
}

// Count versions, not paths. An ignored, mismatched or unverified Shoko
// assignment cannot be used as evidence for keeping or removing a file.
func releaseSets(rows []shoko.FileReview) map[database.EpisodeKey][]int {
	sets := map[database.EpisodeKey][]int{}
	for _, row := range rows {
		if row.Status != "recognized" || row.ID <= 0 {
			continue
		}
		for _, ref := range row.Matches {
			key := episodeKey(ref)
			sets[key] = append(sets[key], row.ID)
		}
	}
	for key, ids := range sets {
		slices.Sort(ids)
		sets[key] = slices.Compact(ids)
	}
	return sets
}

func applyChoices(rows []shoko.FileReview, choices map[database.EpisodeKey]database.ReleaseChoice) {
	if len(choices) == 0 {
		return
	}
	sets := releaseSets(rows)
	for i := range rows {
		row := &rows[i]
		if row.Status != "recognized" {
			continue
		}
		any, all := false, true
		for j := range row.Matches {
			ref := &row.Matches[j]
			key := episodeKey(*ref)
			ids := sets[key]
			if len(ids) < 2 {
				continue
			}
			any = true
			choice, ok := choices[key]
			if !ok || !slices.Equal(ids, choice.Files) {
				all = false
				continue
			}
			ref.Keep = choice.Keep
		}
		row.Reviewed = any && all
	}
}

func (s *Server) handleReleaseChoice(w http.ResponseWriter, r *http.Request) {
	c := s.shokoClient(w)
	if c == nil {
		return
	}
	var choice database.ReleaseChoice
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&choice) != nil || choice.Series <= 0 || choice.Episode <= 0 || len(choice.Files) < 2 ||
		choice.Keep != nil && *choice.Keep != 0 && !slices.Contains(choice.Files, *choice.Keep) {
		jsonError(w, "Choose the releases to review.", 400)
		return
	}
	s.qualityMu.Lock()
	defer s.qualityMu.Unlock()
	rows, err := s.fileReviews(c, false, true)
	if err != nil {
		jsonError(w, err.Error(), 502)
		return
	}
	slices.Sort(choice.Files)
	if !slices.Equal(choice.Files, releaseSets(rows)[choice.EpisodeKey]) || c != s.Shoko.Load() {
		jsonError(w, "The releases changed. Refresh and compare them again.", 409)
		return
	}
	if err := database.SaveReleaseChoice(c.ServerURL(), choice); err != nil {
		jsonError(w, "Could not save this decision.", 500)
		return
	}
	jsonOK(w, true)
}

type releasePreview struct {
	ID       int    `json:"id"`
	LinkID   int64  `json:"linkId"`
	Path     string `json:"path"`
	Source   string `json:"source"`
	Revision string `json:"revision"`
}

func (target releasePreview) verified(rows []shoko.FileReview, key database.EpisodeKey, preferred int) (linker.ReviewedLink, bool) {
	for _, row := range rows {
		if row.ID != target.ID || row.Revision != target.Revision || row.Path != target.Path || target.LinkID <= 0 || row.LinkID != target.LinkID || row.Source != target.Source ||
			row.Status != "recognized" || row.LinkStatus != "linked" || row.Locations != 1 || len(row.Matches) != 1 {
			continue
		}
		ref := row.Matches[0]
		if episodeKey(ref) == key && ref.Keep != nil && *ref.Keep == preferred {
			return linker.ReviewedLink{ID: row.LinkID, Batch: row.Batch, Path: row.Path, Source: row.Source, Size: row.Size}, true
		}
	}
	return linker.ReviewedLink{}, false
}

// A preference never unlinks anything. This separate, explicit action can
// only undo the reviewed alternate's own hardlink after checking both files.
func (s *Server) handleReleaseUnlink(w http.ResponseWriter, r *http.Request) {
	c := s.shokoClient(w)
	if c == nil {
		return
	}
	var input struct {
		database.EpisodeKey
		Keep, Remove releasePreview
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 32768)).Decode(&input) != nil || input.Keep.ID <= 0 || input.Remove.ID <= 0 || input.Keep.ID == input.Remove.ID {
		jsonError(w, "Review two different releases first.", 400)
		return
	}
	s.qualityMu.Lock()
	defer s.qualityMu.Unlock()
	rows, err := s.fileReviews(c, true, true)
	if err != nil {
		jsonError(w, err.Error(), 502)
		return
	}
	keep, ok := input.Keep.verified(rows, input.EpisodeKey, input.Keep.ID)
	remove, otherOK := input.Remove.verified(rows, input.EpisodeKey, input.Keep.ID)
	if !ok || !otherOK || c != s.Shoko.Load() || r.Context().Err() != nil {
		jsonError(w, "The choice, assignment or link changed. Refresh before removing a link.", 409)
		return
	}
	if err := s.linkRoots().UndoAlternate(keep, remove); err != nil {
		jsonError(w, err.Error(), 409)
		return
	}
	database.Record("link", fmt.Sprintf("alternate/%d", remove.ID), "Alternate release unlinked", remove.Path, "/history", false)
	jsonOK(w, true)
}
