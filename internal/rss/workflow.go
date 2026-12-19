package rss

import (
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"strings"
	"time"

	"link-anime/internal/database"
	"link-anime/internal/models"
	"link-anime/internal/qbit"
)

const matchPage = "/rss?tab=matches"

func (p *Poller) process(rule models.RSSRule, results []models.NyaaResult) error {
	current, err := GetRule(rule.ID)
	if err != nil || current == nil || !current.Enabled || rule.Query != current.Query || rule.Category != current.Category || rule.Filter != current.Filter {
		return err
	}
	rule = *current
	decisions, err := p.Preview(rule, results)
	if err != nil {
		return err
	}
	for _, d := range decisions {
		if d.Action == "skip" {
			continue
		}
		// An edited or disabled rule must not keep submitting the old selection.
		latest, err := GetRule(rule.ID)
		if err != nil || latest == nil {
			return err
		}
		latest.LastCheck = rule.LastCheck
		latest.MatchCount = rule.MatchCount
		if *latest != rule {
			return nil
		}
		hash := d.InfoHash
		if !qbit.ValidHash(hash) {
			hash = qbit.MagnetHash(d.Magnet)
		}
		key := hashTitle(d.Title)
		if hash != "" {
			key = hash
		}
		result, err := database.DB.Exec(`INSERT OR IGNORE INTO rss_matches(rule_id,title,hash,torrent_name,status,info_hash,download_url,episode_key,reason)
  VALUES(?,?,?,?,'pending',?,?,?,?)`, rule.ID, d.Title, key, d.Title, hash, d.Magnet, d.key, d.Reason)
		if err != nil {
			return err
		}
		if n, _ := result.RowsAffected(); n == 0 {
			continue
		}
		id, err := result.LastInsertId()
		if err != nil {
			return err
		}
		m := models.RSSMatch{ID: id, RuleID: rule.ID, Title: d.Title, RuleName: rule.Name, TorrentName: d.Title, Status: "pending", Reason: d.Reason, InfoHash: hash, URL: d.Magnet, EpisodeKey: d.key}
		if d.Action == "review" {
			p.announce(m)
			continue
		}
		if err := p.submit(m, rule); err != nil {
			return err
		}
	}
	return nil
}

func (p *Poller) submit(m models.RSSMatch, rule models.RSSRule) error {
	exists, err := p.localEpisodes(rule)
	if err != nil {
		return err
	}
	n := EpisodeNumber(m.Title)
	if rule.MediaType == "movie" && len(exists) > 0 || n > 0 && exists[n] {
		return p.change(m, "skipped", "Already in the library")
	}

	c := p.getQbit()
	if c == nil || !c.IsConfigured() {
		return p.change(m, "pending", "Configure qBittorrent, then approve this download")
	}
	category := ""
	if p.Category != nil {
		category = p.Category()
	}
	tag := ""
	if m.InfoHash == "" {
		tag = matchTag(m)
	}
	id, err := c.Add(m.URL, category, "", m.InfoHash, tag)
	if errors.Is(err, qbit.ErrDuplicate) {
		return p.change(m, "skipped", "Already in qBittorrent")
	}
	if err != nil {
		return p.change(m, "failed", err.Error())
	}
	m.InfoHash = id
	return p.change(m, "queued", "Submitted to qBittorrent")
}
func matchTag(m models.RSSMatch) string { return fmt.Sprintf("link-anime-%d", m.ID) }
func matchRef(id int64) string          { return fmt.Sprintf("match/%d", id) }

func (p *Poller) change(m models.RSSMatch, status, reason string) error {
	result, err := database.DB.Exec(`UPDATE rss_matches SET changed=unixepoch(),status=?,reason=?,info_hash=?,torrent_name=? WHERE id=? AND status=?`, status, reason, m.InfoHash, m.TorrentName, m.ID, m.Status)
	if err != nil {
		return err
	}
	if count, _ := result.RowsAffected(); count == 0 {
		return fmt.Errorf("match has changed, refresh and try again")
	}
	m.Status = status
	m.Reason = reason
	p.announce(m)
	return nil
}
func (p *Poller) announce(m models.RSSMatch) {
	attention := m.Status == "failed" || m.Status == "link_failed" || m.Status == "pending" || m.Status == "transfer_failed"
	database.Record("rss", matchRef(m.ID), m.Title, m.RuleName+" · "+m.Reason, matchPage, attention)
	if p.hub != nil {
		p.hub.Broadcast(models.WSMessage{Type: "rss_match", Data: m})
	}
}

// Act only on an explicit match in the state seen by the reviewer.
func (p *Poller) Act(id int64, status, action string) error {
	p.runMu.Lock()
	defer p.runMu.Unlock()
	list, err := matches(0, 1, "m.id=?", id)
	if err != nil {
		return err
	}
	if len(list) != 1 || list[0].Status != status {
		return fmt.Errorf("match changed or no longer exists")
	}
	m := list[0]
	if action == "dismiss" && (status == "pending" || status == "failed" || status == "link_failed" || status == "transfer_failed") {
		return p.change(m, "dismissed", "Dismissed manually")
	}
	rule, err := GetRule(m.RuleID)
	if err != nil || rule == nil {
		return fmt.Errorf("rule unavailable")
	}
	if action == "approve" && status == "pending" || action == "retry" && status == "failed" {
		if m.URL == "" {
			return fmt.Errorf("older match has no saved URL, search for it in Downloads")
		}
		if key := transferKey(m.Title); key != "" {
			if c := p.getQbit(); c != nil && c.IsConfigured() {
				items, err := c.ListTorrents("")
				if err != nil {
					return err
				}
				for _, item := range items {
					if transferKey(item.Name) == key {
						return p.change(m, "skipped", "Already in qBittorrent")
					}
				}
			}
		}
		return p.submit(m, *rule)
	}
	if action == "retry" && (status == "transfer_failed" || status == "link_failed") {
		c := p.getQbit()
		if c == nil {
			return fmt.Errorf("qBittorrent unavailable")
		}
		items, err := c.ListTorrents("")
		if err != nil {
			return err
		}
		t, found := findTorrent(m, items)
		if !found {
			if status == "transfer_failed" && m.URL != "" {
				return p.submit(m, *rule)
			}
			return fmt.Errorf("torrent not found, review the download manually")
		}
		if status == "transfer_failed" && !Complete(t) {
			if err := c.Control(t.Hash, "resume"); err != nil {
				return err
			}
			return p.change(m, "queued", "Resume requested")
		}
		if !Complete(t) {
			return fmt.Errorf("download is not complete")
		}
		return p.finish(m, *rule, t, status == "link_failed")
	}
	return fmt.Errorf("action unavailable for this match")
}

func findTorrent(m models.RSSMatch, torrents []models.TorrentStatus) (models.TorrentStatus, bool) {
	for _, t := range torrents {
		if m.InfoHash != "" {
			if strings.EqualFold(t.Hash, m.InfoHash) {
				return t, true
			}
			continue
		}
		for _, tag := range strings.Split(t.Tags, ",") {
			if strings.TrimSpace(tag) == matchTag(m) {
				return t, true
			}
		}
	}
	return models.TorrentStatus{}, false
}

func Complete(t models.TorrentStatus) bool {
	if t.Progress < 1 {
		return false
	}
	switch t.State {
	case "uploading", "stalledUP", "forcedUP", "pausedUP", "stoppedUP", "queuedUP":
		return true
	}
	return false
}

// Reconcile unfinished rows on every snapshot, even the first after restart.
func (p *Poller) Reconcile(torrents []models.TorrentStatus) {
	if Paused() {
		return
	}
	if !p.runMu.TryLock() {
		return
	}
	defer p.runMu.Unlock()
	list, err := matches(0, 0, "m.status IN ('queued','downloading')", nil)
	if err != nil {
		log.Printf("RSS reconciliation: %v", err)
		return
	}
	for _, m := range list {
		t, ok := findTorrent(m, torrents)
		if !ok {
			if m.Status == "downloading" || time.Since(time.Unix(m.Changed, 0)) > 15*time.Minute {
				err = p.change(m, "transfer_failed", "Torrent not found in the monitored category")
			}
		} else {
			m.InfoHash = t.Hash
			m.TorrentName = t.Name
			switch {
			case t.State == "error" || t.State == "missingFiles":
				err = p.change(m, "transfer_failed", "qBittorrent reported "+t.State)
			case Complete(t):
				var rule *models.RSSRule
				rule, err = GetRule(m.RuleID)
				if err == nil && rule != nil {
					err = p.finish(m, *rule, t, false)
				}
			case m.Status != "downloading":
				err = p.change(m, "downloading", "Tracking in qBittorrent")
			}
		}
		if err != nil {
			log.Printf("RSS match %d: %v", m.ID, err)
			err = nil
		}
	}
}

func (p *Poller) finish(m models.RSSMatch, rule models.RSSRule, t models.TorrentStatus, manual bool) error {
	if t.ContentPath != "" {
		m.TorrentName = filepath.Base(strings.ReplaceAll(t.ContentPath, "\\", "/"))
	}
	if !manual && (episodeKey(rule, m.Title, EpisodeNumber(m.Title)) != m.EpisodeKey || m.EpisodeKey == "") {
		return p.change(m, "complete", "Review the destination before linking this release")
	}
	if !manual && (!rule.AutoLink || !rule.Enabled) {
		return p.change(m, "complete", "Complete, ready for manual linking")
	}
	if p.Link == nil {
		return fmt.Errorf("linking unavailable")
	}
	if err := p.Link(rule, m.TorrentName); err != nil {
		return p.change(m, "link_failed", err.Error())
	}
	return p.change(m, "linked", "Library link verified")
}

// AttachTitles keeps episode hints accurate when the torrent's display name
// differs from its feed title. Chunk the lookup for large transfer lists.
func AttachTitles(items []models.TorrentStatus) {
	if database.DB == nil {
		return
	}
	for len(items) > 0 {
		n := min(len(items), 500)
		batch := items[:n]
		items = items[n:]
		args := make([]any, n)
		byHash := make(map[string]int, n)
		for i, t := range batch {
			hash := strings.ToLower(t.Hash)
			byHash[hash] = i
			args[i] = hash
		}
		rows, err := database.DB.Query("SELECT info_hash,title FROM rss_matches WHERE info_hash<>'' AND status IN ('queued','downloading','linked','complete','link_failed','transfer_failed') AND info_hash IN (?"+strings.Repeat(",?", n-1)+")", args...)
		if err != nil {
			return
		}
		for rows.Next() {
			var hash, title string
			if rows.Scan(&hash, &title) == nil {
				batch[byHash[hash]].ReleaseTitle = title
			}
		}
		rows.Close()
	}
}
