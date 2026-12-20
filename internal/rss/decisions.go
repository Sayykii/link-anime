package rss

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"link-anime/internal/database"
	"link-anime/internal/models"
	"link-anime/internal/parser"
	"link-anime/internal/qbit"
	"link-anime/internal/scanner"
)

type Decision struct {
	models.NyaaResult
	Action         string `json:"action"`
	Reason         string `json:"reason"`
	key            string
	group, quality int
}

var episodePattern = regexp.MustCompile(`(?i)(?:\b(?:s\d+\s*)?(?:e|ep|episode)\s*|(?:^|\s)[-–—]\s*|^)(\d{1,4})(?:v\d+)?(?:$|[\s.\[(])`)
var episodeRange = regexp.MustCompile(`(?i)\b(?:batch|complete)\b|(?:\b|E)\d+(?:v\d+)?\s*[-~–—+&]\s*(?:s\d+)?(?:e|ep)?\d+\b`)
var bonusVideo = regexp.MustCompile(`(?i)\b(?:ncop|nced|op|ed|pv|trailer|creditless|credits|preview)(?:\s*\d+)?\b`)
var seasonMarkers = regexp.MustCompile(`(?i)\b(?:season\s*|s)(\d{1,2})(?:\b|e\d)`)
var resolutionSuffix = regexp.MustCompile(`(?i)^\.\d{3,4}[pi]\b`)

func EpisodeNumber(title string) int {
	if episodeRange.MatchString(title) || bonusVideo.MatchString(title) {
		return 0
	}
	season := -1
	for _, marker := range seasonMarkers.FindAllStringSubmatch(title, -1) {
		current, _ := strconv.Atoi(marker[1])
		if season != -1 && season != current {
			return 0
		}
		season = current
	}
	matches := episodePattern.FindAllStringSubmatchIndex(title, 2)
	if len(matches) != 1 {
		return 0
	}
	m := matches[0]
	end := m[3]
	if len(title) > end+1 && title[end] == '.' && title[end+1] >= '0' && title[end+1] <= '9' && !resolutionSuffix.MatchString(title[end:]) {
		return 0
	}
	n, _ := strconv.Atoi(title[m[2]:end])
	if n >= 1900 && n <= 2099 {
		return 0
	}
	return n
}

// Preserve the existing allowlists. Earlier entries have higher priority.
func priority(title, choices string, group bool) int {
	if strings.TrimSpace(choices) == "" {
		return 0
	}
	lower := strings.ToLower(title)
	for i, raw := range strings.Split(strings.ToLower(choices), ",") {
		option := strings.TrimSpace(raw)
		if option == "" {
			continue
		}
		if group {
			option = strings.Trim(option, "[]")
			if strings.HasPrefix(lower, "["+option+"]") || strings.HasPrefix(lower, option+" ") || strings.HasSuffix(strings.TrimSuffix(lower, filepath.Ext(lower)), "-"+option) {
				return i
			}
		} else if strings.Contains(lower, option) {
			return i
		}
	}
	return -1
}

// A new title or season may legitimately be missing. Its library root must
// still be accessible and be the same mount used by the library index.
func (p *Poller) localEpisodes(rule models.RSSRule) (map[int]bool, error) {
	if !filepath.IsLocal(rule.ShowName) || filepath.Base(rule.ShowName) != rule.ShowName || rule.ShowName == "." {
		return nil, fmt.Errorf("choose a single library folder name")
	}
	kind, getRoot := scanner.Shows, p.MediaDir
	if rule.MediaType == "movie" {
		kind, getRoot = scanner.Movies, p.MoviesDir
	}
	if getRoot == nil {
		return nil, scanner.ErrUnavailable
	}
	root := getRoot()
	if err := p.Index.Check(kind, root); err != nil {
		return nil, fmt.Errorf("check %s library in System health: %w", kind, err)
	}
	dir := filepath.Join(root, rule.ShowName)
	if kind == scanner.Shows {
		dir = scanner.SeasonDestination(dir, rule.Season)
	}
	entries, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	if err := p.Index.Check(kind, root); err != nil {
		return nil, err
	}
	episodes := map[int]bool{}
	for _, entry := range entries {
		if !entry.IsDir() && scanner.IsVideo(entry.Name()) {
			episodes[EpisodeNumber(entry.Name())] = true
		}
	}
	return episodes, nil
}

func episodeKey(rule models.RSSRule, title string, n int) string {
	if rule.MediaType == "movie" {
		if episodeRange.MatchString(title) || bonusVideo.MatchString(title) || seasonMarkers.MatchString(title) || episodePattern.MatchString(title) {
			return ""
		}
		return "movie/" + strings.ToLower(rule.ShowName)
	}
	if n == 0 {
		return ""
	}
	return fmt.Sprintf("series/%s/%d/%d", strings.ToLower(rule.ShowName), rule.Season, n)
}

// Transfers started outside RSS have no match row. Compare only exact
// normalized titles with a single matching episode and season.
func transferKey(title string) string {
	return TransferKeys(title)[0]
}

// TransferKeys keeps an unqualified episode number distinct from an explicit
// S01 label. Only the former is evidence for a later season's absolute number.
func TransferKeys(title string) [2]string {
	n := EpisodeNumber(title)
	if n == 0 {
		return [2]string{}
	}
	parsed := parser.ParseReleaseName(title)
	if parsed.Season != nil {
		return [2]string{transferPosition(parsed.Name, *parsed.Season, n)}
	}
	return [2]string{transferPosition(parsed.Name, 1, n), transferPosition(parsed.Name, -1, n)}
}

// VerifiedTransferKeys uses both positions supplied by Shoko. If a later
// season restarts numbering, a bare number alone is too ambiguous.
func VerifiedTransferKeys(title string, season, number, absolute int) [2]string {
	name := parser.ParseReleaseName(title).Name
	keys := [2]string{transferPosition(name, season, number)}
	if absolute != number {
		keys[1] = transferPosition(name, -1, absolute)
	}
	return keys
}

func transferPosition(name string, season, number int) string {
	if name == "" || number < 1 {
		return ""
	}
	return fmt.Sprintf("%s/%d/%d", strings.ToLower(name), season, number)
}

func (p *Poller) Preview(rule models.RSSRule, results []models.NyaaResult) ([]Decision, error) {
	existing, err := p.localEpisodes(rule)
	if err != nil {
		return nil, err
	}
	rows, err := database.DB.Query(`SELECT hash,info_hash,episode_key,status FROM rss_matches`)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	episodes := map[string]bool{}
	defer rows.Close()
	for rows.Next() {
		var hash, info, key, state string
		if err := rows.Scan(&hash, &info, &key, &state); err != nil {
			return nil, err
		}
		seen[hash] = true
		if info != "" {
			seen[info] = true
		}
		if key != "" && state != "dismissed" {
			episodes[key] = true
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	transfers := map[string]bool{}
	if p.getQbit != nil {
		if c := p.getQbit(); c != nil && c.IsConfigured() {
			torrents, err := c.ListTorrents("")
			if err != nil {
				return nil, fmt.Errorf("cannot check existing downloads: %w", err)
			}
			for _, torrent := range torrents {
				if torrent.Hash != "" {
					transfers[strings.ToLower(torrent.Hash)] = true
				}
				if key := transferKey(torrent.Name); key != "" {
					transfers[key] = true
				}
			}
		}
	}
	decisions := make([]Decision, 0, len(results))
	for _, result := range results {
		title := result.Title
		n := EpisodeNumber(title)
		d := Decision{NyaaResult: result, key: episodeKey(rule, title, n), group: priority(title, rule.Groups, true), quality: priority(title, rule.Resolution, false)}
		parsed := parser.ParseReleaseName(title)
		switch {
		case result.Seeders < rule.MinSeeders:
			d.Reason = "Below minimum seeders"
		case d.group < 0:
			d.Reason = "Release group outside preferences"
		case d.quality < 0:
			d.Reason = "Resolution outside preferences"
		case result.Magnet == "":
			d.Reason = "No download URL"
		case transfers[result.InfoHash] || transfers[transferKey(title)]:
			d.Reason = "Already in qBittorrent"
		case seen[hashTitle(title)] || seen[result.InfoHash]:
			d.Reason = "Already in match history"
		case rule.MediaType == "movie" && len(existing) > 0 || n > 0 && existing[n]:
			d.Reason = "Already in the library"
		case d.key != "" && episodes[d.key]:
			d.Reason = "Another release already selected"
		case parsed.Season != nil && *parsed.Season != rule.Season && rule.MediaType != "movie":
			d.Reason = "Different season"
		}
		decisions = append(decisions, d)
	}
	sort.SliceStable(decisions, func(i, j int) bool {
		a, b := decisions[i], decisions[j]
		if (a.Reason == "") != (b.Reason == "") {
			return a.Reason == ""
		}
		if a.group != b.group {
			return a.group < b.group
		}
		if a.quality != b.quality {
			return a.quality < b.quality
		}
		return a.Seeders > b.Seeders
	})
	for i := range decisions {
		d := &decisions[i]
		d.Action = "skip"
		if d.Reason != "" {
			continue
		}
		if d.key != "" && episodes[d.key] || d.InfoHash != "" && seen[d.InfoHash] {
			d.Reason = "Higher priority release selected"
			continue
		}
		if d.InfoHash != "" {
			seen[d.InfoHash] = true
		}
		if d.key != "" {
			episodes[d.key] = true
		}
		d.Action = "queue"
		d.Reason = "Best match by group, quality and seeders"
		if rule.Approval {
			d.Action = "review"
			d.Reason = "Requires your approval"
		}
		if d.key == "" {
			d.Action = "review"
			d.Reason = "Check episode number or batch"
		}
		if d.InfoHash != "" && !qbit.ValidHash(d.InfoHash) {
			d.Action = "review"
			d.Reason = "Check release identity"
		}
	}
	return decisions, nil
}
