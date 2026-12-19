package rss

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"log"
	"sync"
	"time"

	"link-anime/internal/database"
	"link-anime/internal/models"
	"link-anime/internal/nyaa"
	"link-anime/internal/qbit"
	"link-anime/internal/scanner"
	"link-anime/internal/ws"
)

// QbitGetter is a function that returns the current qBittorrent client.
// This allows the poller to pick up client changes from reinitClients.
type QbitGetter func() *qbit.Client

// Poller periodically checks Nyaa RSS feeds for new matches.
type Poller struct {
	hub        *ws.Hub
	getQbit    QbitGetter
	interval   time.Duration
	stopCh     chan struct{}
	mu         sync.Mutex
	running    bool
	pollMu     sync.Mutex
	runMu      sync.Mutex
	Background sync.Locker
	Link       func(models.RSSRule, string) error
	Category   func() string
	Index      *scanner.Index
	MediaDir   func() string
	MoviesDir  func() string
}

// NewPoller creates a new RSS poller.
func NewPoller(hub *ws.Hub, getQbit QbitGetter, interval time.Duration) *Poller {
	if interval < 5*time.Minute {
		interval = 15 * time.Minute
	}
	return &Poller{
		Index:    scanner.NewIndex(""),
		hub:      hub,
		getQbit:  getQbit,
		interval: interval,
		stopCh:   make(chan struct{}),
	}
}

// Start begins the polling loop in a goroutine.
func (p *Poller) Start() {
	p.mu.Lock()
	if p.running {
		p.mu.Unlock()
		return
	}
	p.running = true
	p.mu.Unlock()

	log.Printf("RSS poller started (interval: %s)", p.interval)

	go func() {
		// Run immediately on start
		p.poll()

		ticker := time.NewTicker(p.interval)
		defer ticker.Stop()

		for {
			select {
			case <-ticker.C:
				p.poll()
			case <-p.stopCh:
				log.Println("RSS poller stopped")
				return
			}
		}
	}()
}

// Stop also waits for any in-flight database work before SQLite closes.
func (p *Poller) Stop() {
	p.mu.Lock()
	if p.running {
		close(p.stopCh)
		p.running = false
	}
	p.mu.Unlock()
	p.pollMu.Lock()
	p.pollMu.Unlock()
}

// PollNow triggers an immediate poll cycle (for manual refresh).
func (p *Poller) PollNow() {
	go p.poll()
}

// poll runs one cycle: fetch each enabled rule, check for new matches.
func (p *Poller) poll() {
	if !p.pollMu.TryLock() {
		return
	}
	defer p.pollMu.Unlock()
	select {
	case <-p.stopCh:
		return
	default:
	}
	if Paused() {
		return
	}
	rules, err := ListRules()
	if err != nil {
		log.Printf("RSS poll: failed to list rules: %v", err)
		return
	}

	for _, rule := range rules {
		if !rule.Enabled {
			continue
		}
		filter := rule.Filter
		if filter == "" {
			filter = "noremakes"
		}
		results, err := nyaa.Search(rule.Query, filter, rule.Category)
		if !p.applyFeed(rule, results, err) {
			return
		}
	}
}

// A feed request can take several seconds. Let a backup or restore run
// while it is in flight, then check the current rule before using results.
func (p *Poller) applyFeed(rule models.RSSRule, results []models.NyaaResult, searchErr error) bool {
	if p.Background != nil {
		p.Background.Lock()
		defer p.Background.Unlock()
	}
	select {
	case <-p.stopCh:
		return false
	default:
	}
	if Paused() {
		return false
	}
	p.runMu.Lock()
	defer p.runMu.Unlock()
	current, err := GetRule(rule.ID)
	if err != nil {
		log.Printf("RSS poll: failed to reload rule: %v", err)
		return false
	}
	if current == nil || !current.Enabled || current.Query != rule.Query || current.Filter != rule.Filter || current.Category != rule.Category {
		return true
	}
	if searchErr == nil {
		searchErr = p.process(*current, results)
	}
	if searchErr != nil {
		database.Record("rss", fmt.Sprintf("rule/%d", rule.ID), "Feed check failed", current.Name+" · "+searchErr.Error(), "/rss", true)
	} else {
		updateLastCheck(rule.ID)
		database.Resolve("rss", fmt.Sprintf("rule/%d", rule.ID))
	}
	return true
}

// A restored rule may no longer correspond to the same live transfer or
// library. Leave automatic processing paused until the user reviews it.
func Paused() bool {
	value, err := database.GetSetting("recovery_hold")
	return err != nil || value == "1"
}

// --- Database helpers ---

// ListRules returns all RSS rules.
func ListRules() ([]models.RSSRule, error) {
	rows, err := database.DB.Query(`
		SELECT r.id, r.name, r.query, r.show_name, r.season, r.media_type,
		       r.min_seeders, r.resolution, r.filter, r.category, r.groups,
		       r.auto_link, r.approval, r.enabled, r.last_check, r.created_at,
		       (SELECT COUNT(*) FROM rss_matches WHERE rule_id = r.id) as match_count
		FROM rss_rules r
		ORDER BY r.created_at DESC
	`)
	if err != nil {
		return nil, fmt.Errorf("list rules: %w", err)
	}
	defer rows.Close()

	var rules []models.RSSRule
	for rows.Next() {
		var r models.RSSRule
		var lastCheck sql.NullTime
		if err := rows.Scan(&r.ID, &r.Name, &r.Query, &r.ShowName, &r.Season,
			&r.MediaType, &r.MinSeeders, &r.Resolution, &r.Filter, &r.Category,
			&r.Groups, &r.AutoLink, &r.Approval, &r.Enabled,
			&lastCheck, &r.CreatedAt, &r.MatchCount); err != nil {
			return nil, fmt.Errorf("scan rule: %w", err)
		}
		if lastCheck.Valid {
			r.LastCheck = &lastCheck.Time
		}
		rules = append(rules, r)
	}

	return rules, nil
}

// GetRule returns a single RSS rule by ID.
func GetRule(id int64) (*models.RSSRule, error) {
	var r models.RSSRule
	var lastCheck sql.NullTime
	err := database.DB.QueryRow(`
		SELECT r.id, r.name, r.query, r.show_name, r.season, r.media_type,
		       r.min_seeders, r.resolution, r.filter, r.category, r.groups,
		       r.auto_link, r.approval, r.enabled, r.last_check, r.created_at,
		       (SELECT COUNT(*) FROM rss_matches WHERE rule_id = r.id) as match_count
		FROM rss_rules r WHERE r.id = ?
	`, id).Scan(&r.ID, &r.Name, &r.Query, &r.ShowName, &r.Season,
		&r.MediaType, &r.MinSeeders, &r.Resolution, &r.Filter, &r.Category,
		&r.Groups, &r.AutoLink, &r.Approval, &r.Enabled,
		&lastCheck, &r.CreatedAt, &r.MatchCount)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get rule: %w", err)
	}
	if lastCheck.Valid {
		r.LastCheck = &lastCheck.Time
	}
	return &r, nil
}

// CreateRule inserts a new RSS rule.
func CreateRule(r *models.RSSRule) error {
	result, err := database.DB.Exec(`
		INSERT INTO rss_rules (name, query, show_name, season, media_type, min_seeders, resolution, filter, category, groups, auto_link, approval, enabled)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, r.Name, r.Query, r.ShowName, r.Season, r.MediaType, r.MinSeeders, r.Resolution, r.Filter, r.Category, r.Groups, r.AutoLink, r.Approval, r.Enabled)
	if err != nil {
		return fmt.Errorf("create rule: %w", err)
	}
	r.ID, _ = result.LastInsertId()
	return nil
}

// UpdateRule updates an existing RSS rule.
func UpdateRule(r *models.RSSRule) error {
	_, err := database.DB.Exec(`
		UPDATE rss_rules SET name = ?, query = ?, show_name = ?, season = ?,
		       media_type = ?, min_seeders = ?, resolution = ?, filter = ?,
		       category = ?, groups = ?, auto_link = ?, approval = ?, enabled = ?
		WHERE id = ?
	`, r.Name, r.Query, r.ShowName, r.Season, r.MediaType, r.MinSeeders, r.Resolution,
		r.Filter, r.Category, r.Groups, r.AutoLink, r.Approval, r.Enabled, r.ID)
	if err != nil {
		return fmt.Errorf("update rule: %w", err)
	}
	return nil
}

// DeleteRule deletes an RSS rule and its matches.
func DeleteRule(id int64) error { return clear(id, true) }

// ToggleRule enables or disables an RSS rule.
func ToggleRule(id int64, enabled bool) error {
	_, err := database.DB.Exec("UPDATE rss_rules SET enabled = ? WHERE id = ?", enabled, id)
	if err != nil {
		return fmt.Errorf("toggle rule: %w", err)
	}
	return nil
}

// ListMatches returns matches, optionally filtered by rule ID.
func ListMatches(ruleID int64, limit int) ([]models.RSSMatch, error) {
	return matches(ruleID, limit, "", nil)
}

func matches(ruleID int64, limit int, where string, arg any) ([]models.RSSMatch, error) {
	query := `
		SELECT m.id, m.rule_id, m.title, m.hash, m.torrent_name, m.matched, m.status, r.name,m.info_hash,m.reason,m.download_url,m.episode_key,m.changed
		FROM rss_matches m
		JOIN rss_rules r ON r.id = m.rule_id
	`
	args := []interface{}{}

	if ruleID > 0 {
		query += " WHERE m.rule_id = ?"
		args = append(args, ruleID)
	}

	if where != "" {
		query += " WHERE " + where
		if arg != nil {
			args = append(args, arg)
		}
	}
	query += " ORDER BY m.id DESC"

	if limit > 0 {
		query += " LIMIT ?"
		args = append(args, limit)
	}

	rows, err := database.DB.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("list matches: %w", err)
	}
	defer rows.Close()

	var matches []models.RSSMatch
	for rows.Next() {
		var m models.RSSMatch
		if err := rows.Scan(&m.ID, &m.RuleID, &m.Title, &m.Hash, &m.TorrentName, &m.Matched, &m.Status, &m.RuleName, &m.InfoHash, &m.Reason, &m.URL, &m.EpisodeKey, &m.Changed); err != nil {
			return nil, fmt.Errorf("scan match: %w", err)
		}
		m.Ambiguous = m.Status == "pending" && m.EpisodeKey == ""
		matches = append(matches, m)
	}

	return matches, nil
}

// ClearMatches deletes all matches for a rule.
func ClearMatches(ruleID int64) error {
	return clear(ruleID, false)
}

func clear(id int64, removeRule bool) error {
	tx, err := database.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec(`UPDATE activity SET attention=0 WHERE kind='rss' AND ref IN (SELECT 'match/' || id FROM rss_matches WHERE rule_id=?)`, id); err != nil {
		return err
	}
	if _, err = tx.Exec("DELETE FROM rss_matches WHERE rule_id=?", id); err != nil {
		return err
	}
	if removeRule {
		if _, err = tx.Exec("UPDATE activity SET attention=0 WHERE kind='rss' AND ref=?", fmt.Sprintf("rule/%d", id)); err != nil {
			return err
		}
		if _, err = tx.Exec("DELETE FROM rss_rules WHERE id=?", id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func updateLastCheck(ruleID int64) {
	database.DB.Exec("UPDATE rss_rules SET last_check = CURRENT_TIMESTAMP WHERE id = ?", ruleID)
}

func hashTitle(title string) string {
	h := sha256.Sum256([]byte(title))
	return hex.EncodeToString(h[:16]) // 32-char hex string
}

// Pending returns all undecided matches, independent of the history page.
func Pending() ([]models.RSSMatch, error) {
	return matches(0, 0, "m.status=?", "pending")
}
