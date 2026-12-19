package recovery

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"link-anime/internal/database"
	"link-anime/internal/linker"
)

const ConfigFormat = "link-anime-config-v1"
const MaxConfig = 16 << 20

// This is an allowlist, not a dump of settings with a few keys removed.
// Service logins and endpoints, webhooks, auth, match URLs and history
// belong only in the private SQLite archive.
type Settings struct {
	Downloads string `json:"downloadDir"`
	Shows     string `json:"mediaDir"`
	Movies    string `json:"moviesDir"`
	Category  string `json:"qbitCategory"`
	WebUI     string `json:"shokoWebUrl"`
}

func (s *Settings) fields() map[string]*string {
	return map[string]*string{
		"download_dir": &s.Downloads, "media_dir": &s.Shows, "movies_dir": &s.Movies,
		"qbit_category": &s.Category, "shoko_web_url": &s.WebUI,
	}
}

// Exclude local rule IDs, timestamps, matches and download URLs.
type rule struct {
	Name       string `json:"name"`
	Query      string `json:"query"`
	ShowName   string `json:"showName"`
	MediaType  string `json:"mediaType"`
	Season     int    `json:"season"`
	MinSeeders int    `json:"minSeeders"`
	Resolution string `json:"resolution"`
	Filter     string `json:"filter"`
	Category   string `json:"category"`
	Groups     string `json:"groups"`
	AutoLink   bool   `json:"autoLink"`
	Approval   bool   `json:"approval"`
	Enabled    bool   `json:"enabled"`
}
type folder struct {
	Server string `json:"server"`
	Path   string `json:"path"`
	Series int    `json:"series"`
}
type profile struct {
	Server string                  `json:"server"`
	Series int                     `json:"series"`
	Value  database.QualityProfile `json:"value"`
}
type choice struct {
	Server string `json:"server"`
	database.ReleaseChoice
}
type Configuration struct {
	Format   string           `json:"format"`
	Created  time.Time        `json:"created"`
	Version  string           `json:"version"`
	Settings Settings         `json:"settings"`
	Rules    []rule           `json:"rules"`
	Folders  []folder         `json:"folders"`
	Mappings []linker.Mapping `json:"mappings"`
	Profiles []profile        `json:"profiles"`
	Choices  []choice         `json:"choices"`
}

func (c *Configuration) counts() Counts {
	return Counts{Rules: len(c.Rules), Folders: len(c.Folders), Mappings: len(c.Mappings), Profiles: len(c.Profiles), Choices: len(c.Choices)}
}

func publicURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && u.User == nil && u.RawQuery == "" && !u.ForceQuery && u.Fragment == ""
}

func cleanPath(p string) bool {
	return filepath.IsAbs(p) && filepath.Clean(p) != "/" && !strings.ContainsRune(p, 0)
}

func destination(name string) bool {
	return name != "" && name != "." && name != ".." && filepath.Base(name) == name && !strings.ContainsRune(name, 0)
}

func (c *Configuration) validate() error {
	if c.Format != ConfigFormat || c.Created.IsZero() || c.Version == "" || len(c.Version) > 96 {
		return errors.New("choose a link-anime configuration export")
	}
	for _, p := range []string{c.Settings.Shows, c.Settings.Movies, c.Settings.Downloads} {
		if !cleanPath(p) {
			return errors.New("configuration requires absolute media paths")
		}
	}
	if c.Settings.WebUI != "" && !publicURL(c.Settings.WebUI) {
		return errors.New("invalid Shoko web address")
	}
	for _, rule := range c.Rules {
		if rule.Name == "" || rule.Query == "" || !destination(rule.ShowName) || !slices.Contains([]string{"movie", "series"}, rule.MediaType) || rule.MinSeeders < 0 {
			return errors.New("invalid RSS rule")
		}
	}
	for _, f := range c.Folders {
		if !publicURL(f.Server) || !cleanPath(f.Path) || f.Series < 0 {
			return errors.New("invalid folder match or private server URL")
		}
	}
	for _, m := range c.Mappings {
		if m.Title == "" || !destination(m.Name) || !slices.Contains([]string{"movie", "series", "pack"}, m.SourceKind) || !slices.Contains([]string{"movie", "series"}, m.Type) {
			return errors.New("invalid release mapping")
		}
	}
	for i := range c.Profiles {
		p := &c.Profiles[i]
		if p.Series < 0 || p.Series == 0 && p.Server != "" || p.Series > 0 && !publicURL(p.Server) || !p.Value.Validate() {
			return errors.New("invalid quality profile or private server URL")
		}
	}
	for _, ch := range c.Choices {
		if !publicURL(ch.Server) || ch.Series <= 0 || ch.Episode <= 0 || ch.Keep == nil || len(ch.Files) < 2 || *ch.Keep != 0 && !slices.Contains(ch.Files, *ch.Keep) {
			return errors.New("invalid release choice or private server URL")
		}
		slices.Sort(ch.Files)
		if ch.Files[0] <= 0 || len(slices.Compact(slices.Clone(ch.Files))) != len(ch.Files) {
			return errors.New("invalid release file IDs")
		}
	}
	return nil
}

func parseConfig(data []byte) (*Configuration, error) {
	if len(data) > MaxConfig {
		return nil, errors.New("configuration exceeds 16 MiB")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var c Configuration
	if dec.Decode(&c) != nil || dec.Decode(new(any)) != io.EOF {
		return nil, errors.New("invalid configuration or unsupported fields")
	}
	return &c, c.validate()
}

func collect(query string, scan func(*sql.Rows) error) error {
	rows, err := database.DB.Query(query)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := scan(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (m *Manager) Export(settings Settings) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := Configuration{
		Format: ConfigFormat, Created: m.now().UTC(), Version: m.Version, Settings: settings,
		Rules: []rule{}, Folders: []folder{}, Profiles: []profile{}, Choices: []choice{},
	}
	var err error
	if err = collect(`SELECT name,query,show_name,media_type,season,min_seeders,resolution,filter,category,groups,auto_link,approval,enabled
		FROM rss_rules ORDER BY id`, func(rows *sql.Rows) error {
		var r rule
		if err := rows.Scan(&r.Name, &r.Query, &r.ShowName, &r.MediaType, &r.Season, &r.MinSeeders,
			&r.Resolution, &r.Filter, &r.Category, &r.Groups, &r.AutoLink, &r.Approval, &r.Enabled); err != nil {
			return err
		}
		c.Rules = append(c.Rules, r)
		return nil
	}); err != nil {
		return nil, err
	}
	if c.Mappings, err = linker.Mappings(); err != nil {
		return nil, err
	}
	if err = collect("SELECT server,path,series_id FROM folder_matches ORDER BY server,path", func(rows *sql.Rows) error {
		var f folder
		if err := rows.Scan(&f.Server, &f.Path, &f.Series); err != nil {
			return err
		}
		c.Folders = append(c.Folders, f)
		return nil
	}); err != nil {
		return nil, err
	}
	if err = collect("SELECT server,series_id,profile FROM quality_profiles ORDER BY server,series_id", func(rows *sql.Rows) error {
		var p profile
		var raw []byte
		if err := rows.Scan(&p.Server, &p.Series, &raw); err != nil {
			return err
		}
		if err := json.Unmarshal(raw, &p.Value); err != nil {
			return err
		}
		c.Profiles = append(c.Profiles, p)
		return nil
	}); err != nil {
		return nil, err
	}
	if err = collect("SELECT server,series_id,episode_id,files,keep_id FROM release_choices ORDER BY server,series_id,episode_id", func(rows *sql.Rows) error {
		var ch choice
		var raw []byte
		if err := rows.Scan(&ch.Server, &ch.Series, &ch.Episode, &raw, &ch.Keep); err != nil {
			return err
		}
		if err := json.Unmarshal(raw, &ch.Files); err != nil {
			return err
		}
		c.Choices = append(c.Choices, ch)
		return nil
	}); err != nil {
		return nil, err
	}
	if err := c.validate(); err != nil {
		return nil, err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if len(data) > MaxConfig {
		return nil, errors.New("configuration exceeds 16 MiB, use a full backup")
	}
	return data, err
}

// Merge by stable natural keys. Never delete existing rules (deletion
// cascades to their matches), history, or records absent from the import.
func (c *Configuration) merge(tx *sql.Tx) error {
	for key, value := range c.Settings.fields() {
		if _, err := tx.Exec("INSERT OR REPLACE INTO settings(key,value) VALUES(?,?)", key, *value); err != nil {
			return err
		}
	}
	// Match duplicates in export order. Two rules may have the same title
	// and search but different groups or filters. Preserve each local ID and
	// its associated matches even if the same file is imported more than once.
	type key struct {
		name, query, show, media string
		season                   int
	}
	last := make(map[key]int64)
	for _, r := range c.Rules {
		k := key{r.Name, r.Query, r.ShowName, r.MediaType, r.Season}
		var id int64
		err := tx.QueryRow(`SELECT id FROM rss_rules WHERE name=? AND query=? AND show_name=?
			AND media_type=? AND season=? AND id>? ORDER BY id LIMIT 1`,
			r.Name, r.Query, r.ShowName, r.MediaType, r.Season, last[k]).Scan(&id)
		switch err {
		case sql.ErrNoRows:
			err = tx.QueryRow(`INSERT INTO rss_rules(name,query,show_name,media_type,season,min_seeders,
				resolution,filter,category,groups,auto_link,approval,enabled)
				VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?) RETURNING id`,
				r.Name, r.Query, r.ShowName, r.MediaType, r.Season, r.MinSeeders, r.Resolution,
				r.Filter, r.Category, r.Groups, r.AutoLink, r.Approval, r.Enabled).Scan(&id)
		case nil:
			_, err = tx.Exec(`UPDATE rss_rules SET min_seeders=?,resolution=?,filter=?,category=?,
				groups=?,auto_link=?,approval=?,enabled=? WHERE id=?`,
				r.MinSeeders, r.Resolution, r.Filter, r.Category, r.Groups, r.AutoLink, r.Approval, r.Enabled, id)
		}
		if err != nil {
			return fmt.Errorf("could not import RSS rule: %w", err)
		}
		last[k] = id
	}
	for _, f := range c.Folders {
		if _, err := tx.Exec("INSERT OR REPLACE INTO folder_matches(server,path,series_id) VALUES(?,?,?)", f.Server, f.Path, f.Series); err != nil {
			return err
		}
	}
	for _, v := range c.Mappings {
		seasons, _ := json.Marshal(v.SeasonMap)
		if _, err := tx.Exec(`INSERT OR REPLACE INTO release_mappings(title,source_season,source_kind,media_type,name,season,season_map)
			VALUES(?,?,?,?,?,?,?)`, v.Title, v.SourceSeason, v.SourceKind, v.Type, v.Name, v.Season, string(seasons)); err != nil {
			return err
		}
	}
	for _, p := range c.Profiles {
		value, _ := json.Marshal(p.Value)
		if _, err := tx.Exec("INSERT OR REPLACE INTO quality_profiles(server,series_id,profile) VALUES(?,?,?)", p.Server, p.Series, string(value)); err != nil {
			return err
		}
	}
	for _, v := range c.Choices {
		files, _ := json.Marshal(v.Files)
		if _, err := tx.Exec("INSERT OR REPLACE INTO release_choices(server,series_id,episode_id,files,keep_id) VALUES(?,?,?,?,?)",
			v.Server, v.Series, v.Episode, string(files), *v.Keep); err != nil {
			return err
		}
	}
	return nil
}
