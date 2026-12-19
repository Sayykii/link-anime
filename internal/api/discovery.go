package api

import (
	"encoding/json"
	"net/http"

	"link-anime/internal/qbit"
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
