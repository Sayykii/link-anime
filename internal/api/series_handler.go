package api

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
)

// A Docker gateway may be reachable only from the backend. The optional
// browser origin is used only to build links, never for API requests.
func webUIBase(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return ""
	}
	return strings.TrimSuffix(strings.TrimRight(u.String(), "/"), "/webui") + "/webui"
}

func (s *Server) handleSeriesExtras(w http.ResponseWriter, r *http.Request) {
	c := s.shokoClient(w)
	if c == nil {
		return
	}
	id, err := strconv.Atoi(chi.URLParam(r, "id"))
	if err != nil || id < 1 {
		jsonError(w, "invalid series ID", 400)
		return
	}
	extras := c.ExtrasContext(r.Context(), id, r.URL.Query().Get("refresh") == "true")
	browser := settingOr("shoko_web_url", "")
	if browser == "" {
		if u, err := url.Parse(c.ServerURL()); err == nil && !strings.EqualFold(u.Hostname(), "host.docker.internal") {
			browser = c.ServerURL()
		}
	}
	if base := webUIBase(browser); base != "" {
		extras.WebURL = base + "/collection/series/" + strconv.Itoa(id)
	}
	jsonOK(w, extras)
}
