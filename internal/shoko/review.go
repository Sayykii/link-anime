package shoko

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"link-anime/internal/scanner"
)

// LocalLink carries a library-relative suffix so different container mount
// prefixes do not prevent a match. A bare filename is never enough.
type LocalLink struct {
	Path, Relative, Folder, Batch string
	Source, LinkStatus            string
	LinkID                        int64
	FilenameSeason                *int
	Size                          int64
	Recent                        bool
}
type FileReview struct {
	Reviewed        bool         `json:"reviewed,omitempty"`
	Quality         *FileQuality `json:"quality,omitempty"`
	SeasonConfirmed bool         `json:"seasonConfirmed,omitempty"`
	Source          string       `json:"source,omitempty"`
	LinkID          int64        `json:"linkId,omitempty"`
	LinkStatus      string       `json:"linkStatus,omitempty"`
	FilenameSeason  *int         `json:"filenameSeason,omitempty"`
	Size            int64        `json:"size,omitempty"`
	ExpectedID      int          `json:"expectedId,omitempty"`
	Recent          bool         `json:"-"`
	ID              int          `json:"id"`
	Batch           string       `json:"batch,omitempty"`
	Path            string       `json:"path"`
	Status          string       `json:"status"`
	Expected        string       `json:"expected,omitempty"`
	Matches         []Reference  `json:"matches"`
	Revision        string       `json:"revision,omitempty"`
	Locations       int          `json:"locations"`
	Duplicates      []string     `json:"duplicates,omitempty"`
}
type Reference struct {
	Keep       *int            `json:"keep,omitempty"`
	Placements []SeasonEpisode `json:"placements,omitempty"`
	Series     int             `json:"series"`
	Name       string          `json:"name"`
	Episode    int             `json:"episode"`
	Number     *int            `json:"number,omitempty"`
	Type       string          `json:"type,omitempty"`
	Title      string          `json:"title,omitempty"`
}

func normalizePath(path string) string {
	return strings.ToLower(strings.Trim(strings.ReplaceAll(path, "\\", "/"), "/"))
}

func (f shokoFile) revision(server string) string {
	h := fnv.New128a()
	encoder := json.NewEncoder(h)
	encoder.Encode(server)
	encoder.Encode(f)
	return fmt.Sprintf("%x", h.Sum(nil))
}

func (f shokoFile) review(server string, names map[int]string) FileReview {
	row := FileReview{ID: f.ID, Size: f.Size, Revision: f.revision(server), Matches: []Reference{}, Locations: len(f.Locations), Status: "unrecognized"}
	for _, xref := range f.SeriesIDs {
		if xref.SeriesID.ID == nil {
			continue
		}
		id := *xref.SeriesID.ID
		for _, ep := range xref.EpisodeIDs {
			if id > 0 && ep.ID > 0 {
				row.Matches = append(row.Matches, Reference{Series: id, Name: names[id], Episode: ep.ID})
			}
		}
	}
	if len(row.Matches) > 0 {
		row.Status = "recognized"
	}
	if f.IsIgnored {
		row.Status = "ignored"
	}
	return row
}

func (c *Client) Review(links []LocalLink, overrides map[string]int, refresh bool) ([]FileReview, error) {
	return c.matchFiles(links, overrides, refresh, false)
}

// Inspection also includes Shoko releases outside link-anime history.
func (c *Client) Inspection(links []LocalLink, overrides map[string]int, refresh bool) ([]FileReview, error) {
	return c.matchFiles(links, overrides, refresh, true)
}

func (c *Client) matchFiles(links []LocalLink, overrides map[string]int, refresh, all bool) ([]FileReview, error) {
	folders, files, err := c.fileIndex(refresh, all)
	if err != nil {
		return nil, err
	}
	catalog, err := c.Catalog(refresh)
	if err != nil {
		return nil, err
	}
	names := map[int]string{}
	titles := map[string]int{}
	for _, s := range catalog {
		names[s.ID] = s.Name
		for _, title := range []string{s.Name, s.Title} {
			if title != "" {
				addMatch(titles, strings.ToLower(title), s.ID)
			}
		}
	}
	index := map[string][]int{}
	for i, f := range files {
		for _, loc := range f.Locations {
			path := normalizePath(loc.RelativePath)
			// Include suffixes for managed folders above the library root.
			for strings.Contains(path, "/") {
				index[path] = append(index[path], i)
				_, path, _ = strings.Cut(path, "/")
			}
		}
	}
	seen := map[int]bool{}
	rows := make([]FileReview, 0, len(links))
	for _, l := range links {
		row := FileReview{Path: l.Path, Batch: l.Batch, Status: "not-found", Matches: []Reference{}}
		// A season-specific choice wins over its parent. A folder holding
		// several AniDB series cannot be judged by its title alone.
		var expected int
		var manual bool
		within, _ := filepath.Rel(l.Folder, filepath.Dir(l.Path))
		season, _, _ := strings.Cut(within, string(filepath.Separator))
		isSeason := scanner.LibrarySeasonNumber(season) >= 0
		if isSeason {
			expected, manual = overrides[filepath.Join(l.Folder, season)]
		}
		seasonChoice := manual && expected > 0
		if !manual {
			expected, manual = overrides[l.Folder]
		}
		if !manual {
			name := filepath.Base(l.Folder)
			if id, ok := folders[name]; !ok || id != 0 {
				expected = titles[strings.ToLower(name)]
			} else if isSeason {
				expected = folders[name+"/"+season]
			}
		}
		if l.Size < 0 {
			row.Status = "missing-local"
		} else {
			candidates := map[int]bool{}
			for _, i := range index[normalizePath(l.Relative)] {
				seen[files[i].ID] = true
				row.Status = "size-mismatch"
				if files[i].Size == l.Size {
					candidates[i] = true
				}
			}
			if len(candidates) > 1 {
				row.Status = "ambiguous"
			}
			if len(candidates) == 1 {
				for i := range candidates {
					f := files[i]
					row = f.review(c.baseURL, names)
					if all {
						row.Quality = &f.quality
					}
					row.Path = l.Path
					row.Batch = l.Batch
					if expected > 0 && row.Status == "recognized" {
						row.Status = "different"
						for _, ref := range row.Matches {
							if ref.Series == expected {
								row.Status = "recognized"
								break
							}
						}
					}
				}
			}
		}
		row.SeasonConfirmed = seasonChoice && row.Status == "recognized"
		row.Expected = names[expected]
		row.ExpectedID = expected
		row.Source, row.LinkID, row.LinkStatus = l.Source, l.LinkID, l.LinkStatus
		row.FilenameSeason = l.FilenameSeason
		if l.Size > 0 {
			row.Size = l.Size
		}
		row.Recent = l.Recent
		rows = append(rows, row)
	}
	// Compare all releases, including separate Shoko imports. Only surface
	// external files if they need identification or share an episode.
	tracked := len(rows)
	for _, f := range files {
		if seen[f.ID] || len(f.Locations) == 0 || f.IsIgnored {
			continue
		}
		row := f.review(c.baseURL, names)
		if all {
			row.Quality = &f.quality
		}
		row.Path = f.Locations[0].RelativePath
		rows = append(rows, row)
	}
	if err := c.verifyEpisodes(rows); err != nil {
		return nil, err
	}
	if all {
		return rows, nil
	}
	external := slices.DeleteFunc(rows[tracked:], func(row FileReview) bool {
		return len(row.Matches) > 0 && len(row.Duplicates) == 0
	})
	rows = rows[:tracked+len(external)]
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].NeedsReview() && !rows[j].NeedsReview() })
	return rows, nil
}

func (row FileReview) NeedsReview() bool {
	return row.Status != "ignored" && (row.Status != "recognized" || len(row.Duplicates) > 0 && !row.Reviewed)
}

// Avoid retaining episode artwork and descriptions for the entire server.
type localEpisode struct {
	IDs   ShokoEpIDs
	TMDB  *EpisodePlacements
	AniDB *struct {
		Number int `json:"EpisodeNumber"`
		Title  string
		Type   string
	}
}

func (c *Client) localEpisodes(sources string) (map[int]localEpisode, error) {
	episodes := map[int]localEpisode{}
	read := 0
	for page := 1; ; page++ {
		var data listResult[localEpisode]
		path := fmt.Sprintf("/api/v3/Episode?includeMissing=False&includeUnaired=True&includeDataFrom=%s&pageSize=500&page=%d", sources, page)
		if err := c.request("GET", path, nil, &data); err != nil {
			return nil, fmt.Errorf("could not verify Shoko episodes: %w", err)
		}
		for _, ep := range data.List {
			episodes[ep.IDs.ID] = ep
		}
		read += len(data.List)
		if read >= data.Total {
			break
		}
		if len(data.List) == 0 {
			return nil, fmt.Errorf("incomplete Shoko episode list")
		}
	}
	return episodes, nil
}

// Compare against the local episode index once per review, never once per
// library file. AniDB numbers can be absolute across multiple season folders.
func (c *Client) verifyEpisodes(rows []FileReview) error {
	type key struct{ series, episode int }
	byEpisode := map[key]map[int]bool{}
	for i, row := range rows {
		if row.Status == "ignored" {
			continue
		}
		for _, ref := range row.Matches {
			k := key{ref.Series, ref.Episode}
			if byEpisode[k] == nil {
				byEpisode[k] = map[int]bool{}
			}
			byEpisode[k][i] = true
		}
	}
	if len(byEpisode) == 0 {
		return nil
	}
	sources := "AniDB"
	for _, row := range rows {
		if row.Quality != nil || row.FilenameSeason != nil && row.Status == "recognized" && !row.SeasonConfirmed {
			sources += ",TMDB"
			break
		}
	}
	episodes, err := c.localEpisodes(sources)
	if err != nil && sources != "AniDB" {
		// Season placements are optional. A server without TMDB support
		// can still verify the exact episode IDs and AniDB numbers.
		episodes, err = c.localEpisodes("AniDB")
	}
	if err != nil {
		return err
	}
	for i := range rows {
		row := &rows[i]
		if row.Status == "ignored" {
			continue
		}
		others := map[string]bool{}
		season := scanner.LibrarySeasonNumber(filepath.Base(filepath.Dir(row.Path)))
		confirmed := row.FilenameSeason != nil && len(row.Matches) > 0 && season >= 0
		for j := range row.Matches {
			ref := &row.Matches[j]
			ep, ok := episodes[ref.Episode]
			if !ok || ep.IDs.ParentSeries != ref.Series {
				row.Status = "unverified"
				continue
			}
			confirmed = confirmed && ep.TMDB.confirmsSeason(season)
			if row.Quality != nil && ep.TMDB != nil {
				ref.Placements = ep.TMDB.Episodes
			}
			if ep.AniDB != nil {
				ref.Number = &ep.AniDB.Number
				ref.Type = ep.AniDB.Type
				ref.Title = ep.AniDB.Title
			}
			for other := range byEpisode[key{ref.Series, ref.Episode}] {
				if rows[other].Path != row.Path && (row.ID == 0 || rows[other].ID != row.ID) {
					others[rows[other].Path] = true
				}
			}
		}
		row.SeasonConfirmed = row.Status == "recognized" && (row.SeasonConfirmed || confirmed)
		for path := range others {
			row.Duplicates = append(row.Duplicates, path)
		}
		sort.Strings(row.Duplicates)
	}
	return nil
}

// A conflicting filename is only explained if every visible placement
// agrees with the folder. Absolute episode numbers give no season evidence.
func (p *EpisodePlacements) confirmsSeason(season int) bool {
	if p == nil {
		return false
	}
	var only *SeasonEpisode
	for i := range p.Episodes {
		pos := &p.Episodes[i]
		if pos.IsHidden {
			continue
		}
		if pos.EpisodeNumber <= 0 || pos.SeasonNumber != season || (only != nil && *only != *pos) {
			return false
		}
		only = pos
	}
	return only != nil
}

type Correction struct {
	ID       int    `json:"id"`
	Revision string `json:"revision"`
	Action   string `json:"action"`
	Episode  int    `json:"episode"`
	Series   int    `json:"series"`
}

// Recheck the file and episode immediately before sending a manual command.
// Replacing a multi-episode release requires Shoko's full mapping editor.
func (c *Client) Correct(input Correction) error {
	if input.ID <= 0 || input.Revision == "" {
		return fmt.Errorf("review a Shoko file first")
	}
	path := fmt.Sprintf("/api/v3/File/%d", input.ID)
	var f shokoFile
	if err := c.request("GET", path+"?include=XRefs", nil, &f); err != nil {
		return err
	}
	if f.ID != input.ID || f.revision(c.baseURL) != input.Revision || f.IsIgnored {
		return fmt.Errorf("file or match changed, refresh Shoko review")
	}
	var err error
	switch input.Action {
	case "rescan":
		err = c.request("POST", path+"/Rescan", nil, nil)
	case "assign":
		if len(f.SeriesIDs) > 1 || len(f.SeriesIDs) == 1 && len(f.SeriesIDs[0].EpisodeIDs) > 1 {
			return fmt.Errorf("edit multi-episode assignments in Shoko")
		}
		if input.Series <= 0 || input.Episode <= 0 {
			return fmt.Errorf("select an episode")
		}
		var ep ShokoEpisode
		if err := c.request("GET", fmt.Sprintf("/api/v3/Episode/%d", input.Episode), nil, &ep); err != nil {
			return err
		}
		if ep.IDs.ID != input.Episode || ep.IDs.ParentSeries != input.Series {
			return fmt.Errorf("episode no longer matches the chosen series")
		}
		err = c.request("POST", path+"/Link", map[string][]int{"EpisodeIDs": {input.Episode}}, nil)
	default:
		return fmt.Errorf("unknown file action")
	}
	if err == nil {
		c.Invalidate()
	}
	return err
}
func (c *Client) Invalidate() {
	c.foldersMu.Lock()
	c.foldersUntil = time.Time{}
	c.foldersMu.Unlock()
	c.catalogMu.Lock()
	c.catalogUntil = time.Time{}
	c.catalogMu.Unlock()
}
