package shoko

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// LocalLink carries a library-relative suffix so different container mount
// prefixes do not prevent a match. A bare filename is never enough.
type LocalLink struct {
	Path, Relative, Folder, Batch string
	Size                          int64
	Recent                        bool
}
type FileReview struct {
	Recent    bool        `json:"-"`
	ID        int         `json:"id"`
	Batch     string      `json:"batch,omitempty"`
	Path      string      `json:"path"`
	Status    string      `json:"status"`
	Expected  string      `json:"expected,omitempty"`
	Matches   []Reference `json:"matches"`
	Revision  string      `json:"revision,omitempty"`
	Locations int         `json:"locations"`
}
type Reference struct {
	Series  int    `json:"series"`
	Name    string `json:"name"`
	Episode int    `json:"episode"`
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
	row := FileReview{ID: f.ID, Revision: f.revision(server), Matches: []Reference{}, Locations: len(f.Locations), Status: "unrecognized"}
	for _, xref := range f.SeriesIDs {
		if xref.SeriesID.ID == nil {
			continue
		}
		id := *xref.SeriesID.ID
		for _, ep := range xref.EpisodeIDs {
			if id > 0 && ep.ID > 0 {
				row.Matches = append(row.Matches, Reference{id, names[id], ep.ID})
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
	_, files, err := c.fileIndex(refresh)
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
		expected, manual := overrides[l.Folder]
		if !manual {
			expected = titles[strings.ToLower(filepath.Base(l.Folder))]
		}
		if l.Size < 0 {
			row.Status = "missing-local"
		} else {
			candidates := map[int]bool{}
			for _, i := range index[normalizePath(l.Relative)] {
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
					seen[f.ID] = true
					row = f.review(c.baseURL, names)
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
		row.Expected = names[expected]
		row.Recent = l.Recent
		rows = append(rows, row)
	}
	// Include unmatched files even if they were imported outside this app.
	for _, f := range files {
		if seen[f.ID] || len(f.Locations) == 0 || len(f.SeriesIDs) > 0 || f.IsIgnored {
			continue
		}
		row := f.review(c.baseURL, names)
		row.Path = f.Locations[0].RelativePath
		rows = append(rows, row)
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].Status != "recognized" && rows[j].Status == "recognized" })
	return rows, nil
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
