package api

import (
	"context"
	"errors"
	"strings"
	"time"

	"link-anime/internal/database"
	"link-anime/internal/qbit"
	"link-anime/internal/rss"
	"link-anime/internal/shoko"
)

type downloadConnection struct {
	client   *qbit.Client
	shoko    *shoko.Client
	category string
}

func (s *Server) downloadConnection() downloadConnection {
	return downloadConnection{s.Qbit.Load(), s.Shoko.Load(), settingOr("qbit_category", s.Config.QbitCategory)}
}

const connectionChanged = "Connection settings changed. Check them before retrying."

type downloadChecks struct {
	downloadConnection
	series    int
	episodes  map[int]shoko.ShokoEpisode
	transfers map[string]bool
	problem   string
}

// Refresh Shoko and check other encodes in the configured category once per
// attempt. Add also checks the exact hash across categories under its mutex.
func (s *Server) checkDownloads(req downloadRequest, connection downloadConnection) downloadChecks {
	s.Maintenance.RLock()
	defer s.Maintenance.RUnlock()
	c := downloadChecks{downloadConnection: connection, series: req.Series}
	if connection != s.downloadConnection() {
		c.problem = connectionChanged
		return c
	}
	if req.Series > 0 {
		c.problem = "Could not verify the current Shoko episode list."
		if c.shoko == nil || !c.shoko.IsConfigured() {
			return c
		}
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		episodes, err := c.shoko.SeriesEpisodesContext(ctx, req.Series, true, true, true)
		if err != nil {
			return c
		}
		c.episodes = make(map[int]shoko.ShokoEpisode, len(episodes))
		for _, e := range episodes {
			c.episodes[e.IDs.ID] = e
		}
	}
	c.problem = "Could not check qBittorrent."
	if c.client == nil || !c.client.IsConfigured() {
		return c
	}
	list, err := c.client.ListTorrents(c.category)
	if err != nil {
		return c
	}
	rss.AttachTitles(list)
	c.transfers = map[string]bool{}
	for _, t := range list {
		c.transfers[strings.ToLower(t.Hash)] = true
		for _, title := range []string{t.Name, t.ReleaseTitle} {
			if title != "" {
				for _, key := range rss.TransferKeys(title) {
					c.transfers[key] = true
				}
			}
		}
	}
	delete(c.transfers, "")
	c.problem = ""
	return c
}

func (c downloadChecks) episodeSkip(item downloadInput) string {
	if c.series == 0 {
		return ""
	}
	ep := c.episodes[item.Episode]
	const changed = "Episode changed in Shoko. Check its numbering."
	if ep.IDs.ParentSeries != c.series || ep.IsHidden || ep.AniDB == nil || ep.AniDB.Type != "Episode" {
		return changed
	}
	if ep.Size > 0 {
		return "Already in the library."
	}
	if ep.AniDB.AirDate == nil {
		return "Air date unavailable."
	}
	date, err := time.ParseInLocation(time.DateOnly, *ep.AniDB.AirDate, time.Local)
	if err != nil || date.After(time.Now()) {
		return "Not yet aired or missing an air date."
	}
	var position *shoko.SeasonEpisode
	if ep.TMDB != nil {
		for _, p := range ep.TMDB.Episodes {
			if p.IsHidden || p.SeasonNumber < 0 || p.EpisodeNumber < 1 {
				continue
			}
			if position != nil && *position != p {
				return changed
			}
			position = &p
		}
	}
	if position != nil {
		if position.SeasonNumber == item.Season && position.EpisodeNumber == item.Number && item.Season > 0 {
			return ""
		}
	} else if item.Season == 0 && ep.AniDB.Number == item.Number {
		return ""
	}
	return changed
}

func (s *Server) sendDownload(c downloadChecks, item downloadInput, recent bool) (state, message string) {
	s.Maintenance.RLock()
	defer s.Maintenance.RUnlock()
	defer func() {
		database.Record("downloads", item.InfoHash, item.Title, message, "/downloads?tab=torrents", state == "failed" || state == "unknown")
	}()
	if recent {
		return "skipped", "This episode was just submitted. Check Torrents."
	}
	if c.problem != "" {
		return "failed", c.problem
	}
	if c.downloadConnection != s.downloadConnection() {
		return "failed", connectionChanged
	}
	if msg := c.episodeSkip(item); msg != "" {
		return "skipped", msg
	}
	keys := rss.TransferKeys(item.Title)
	if ep := c.episodes[item.Episode]; ep.AniDB != nil && item.Season > 0 {
		keys = rss.VerifiedTransferKeys(item.Title, item.Season, item.Number, ep.AniDB.Number)
	}
	if c.transfers[item.InfoHash] || c.transfers[keys[0]] || c.transfers[keys[1]] {
		return "skipped", "Already in qBittorrent."
	}
	pending, err := rss.Pending()
	if err != nil {
		return "failed", "Could not check RSS approvals."
	}
	for _, m := range pending {
		if strings.EqualFold(m.InfoHash, item.InfoHash) || item.Title == m.Title {
			return "skipped", "Awaiting RSS approval."
		}
		for _, key := range rss.TransferKeys(m.Title) {
			if key != "" && (key == keys[0] || key == keys[1]) {
				return "skipped", "Awaiting RSS approval."
			}
		}
	}
	_, err = c.client.Add(item.Magnet, c.category, "", item.InfoHash, "")
	switch {
	case errors.Is(err, qbit.ErrDuplicate):
		return "skipped", "Already in qBittorrent."
	case errors.Is(err, qbit.ErrAddUnknown):
		return "unknown", "No confirmation from qBittorrent. Check Torrents before adding again."
	case err != nil:
		return "failed", "Could not add to qBittorrent."
	default:
		return "added", "Submitted to qBittorrent."
	}
}
