package shoko

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"link-anime/internal/scanner"
)

// SeriesFolderMap maps library folder names to Shoko series IDs.
// It uses Shoko's file locations to determine which series lives in which folder.
type SeriesFolderMap map[string]int // folderName → shokoSeriesID

// shokoFile represents a file in the Shoko API.
type shokoFile struct {
	Size      int64
	IsIgnored bool
	ID        int               `json:"ID"`
	Locations []shokoLocation   `json:"Locations"`
	SeriesIDs []shokoSeriesXRef `json:"SeriesIDs"`
}

type shokoLocation struct {
	ManagedFolderID int    `json:"ManagedFolderID"`
	RelativePath    string `json:"RelativePath"`
}

type shokoSeriesXRef struct {
	EpisodeIDs []struct {
		ID    int
		AniDB int
	}
	SeriesID struct {
		ID *int `json:"ID"` // null when local metadata doesn't exist yet
	} `json:"SeriesID"`
}

// A folder can contain several Shoko series. Zero marks an ambiguous match
// and prevents falling back to an unrelated title in that case.
func addMatch(index map[string]int, key string, id int) {
	if prior, ok := index[key]; ok && prior != id {
		index[key] = 0
		return
	}
	index[key] = id
}

func (c *Client) BuildFolderMap(refresh bool) (SeriesFolderMap, error) {
	folders, _, err := c.fileIndex(refresh)
	return folders, err
}

func (c *Client) fileIndex(refresh bool) (SeriesFolderMap, []shokoFile, error) {
	c.foldersMu.Lock()
	defer c.foldersMu.Unlock()
	if !refresh && time.Now().Before(c.foldersUntil) {
		return c.folders, c.files, nil
	}
	var all []shokoFile
	result := make(SeriesFolderMap)
	read := 0
	const pageSize = 500
	for page := 1; ; page++ {
		path := fmt.Sprintf("/api/v3/File?pageSize=%d&page=%d&include=XRefs", pageSize, page)
		resp, err := c.doRequest("GET", path, nil)
		if err != nil {
			return nil, nil, err
		}
		if resp.StatusCode != 200 {
			resp.Body.Close()
			return nil, nil, fmt.Errorf("Shoko file list returned status %d", resp.StatusCode)
		}
		var files listResult[shokoFile]
		err = json.NewDecoder(resp.Body).Decode(&files)
		resp.Body.Close()
		if err != nil {
			return nil, nil, fmt.Errorf("decode Shoko files: %w", err)
		}
		all = append(all, files.List...)
		for _, file := range files.List {
			for _, location := range file.Locations {
				relative := strings.TrimLeft(strings.ReplaceAll(location.RelativePath, "\\", "/"), "/")
				parts := strings.Split(relative, "/")
				if len(parts) < 2 {
					continue
				}
				folder := parts[len(parts)-2]
				season := ""
				if len(parts) >= 3 && scanner.LibrarySeasonNumber(folder) >= 0 {
					folder = parts[len(parts)-3]
					season = folder + "/" + parts[len(parts)-2]
				}
				for _, xref := range file.SeriesIDs {
					if id := xref.SeriesID.ID; id != nil && *id > 0 {
						addMatch(result, folder, *id)
						if season != "" {
							addMatch(result, season, *id)
						}
					}
				}
			}
		}
		read += len(files.List)
		if read >= files.Total {
			break
		}
		if len(files.List) == 0 {
			return nil, nil, fmt.Errorf("incomplete Shoko file list")
		}
	}
	c.files = all
	c.folders = result
	c.foldersUntil = time.Now().Add(2 * time.Minute)
	return result, all, nil
}

// SeriesSummary is the browse index. Keep full descriptions, image collections
// and other detail-only data out of both the cache and the library response.
type SeriesSummary struct {
	Aliases   []string `json:"aliases,omitempty"`
	ID        int      `json:"id"`
	Name      string   `json:"name"`
	Title     string   `json:"title,omitempty"`
	Type      string   `json:"type,omitempty"`
	AirDate   *string  `json:"airDate,omitempty"`
	EndDate   *string  `json:"endDate,omitempty"`
	PosterURL string   `json:"posterUrl,omitempty"`
	Local     int      `json:"local"`
	Total     int      `json:"total"`
	Missing   int      `json:"missing"`
	Watched   int      `json:"watched"`
	Rating    float64  `json:"rating,omitempty"`
}

func summarize(series *ShokoSeries) SeriesSummary {
	s := SeriesSummary{ID: series.IDs.ID, Name: series.Name, Local: series.Sizes.Local.Episodes,
		Total: series.Sizes.Total.Episodes, Missing: series.Sizes.Missing.Episodes, Watched: series.Sizes.Watched.Episodes}
	if uid := GetPreferredPoster(series); uid != "" {
		s.PosterURL = "/api/shoko/image/" + uid
	}
	if a := series.AniDB; a != nil {
		s.Title, s.Type, s.AirDate, s.EndDate = a.Title, a.Type, a.AirDate, a.EndDate
		for _, title := range a.Titles {
			switch strings.ToLower(title.Language) {
			case "en", "eng", "ja", "jpn", "x-jat", "romaji":
				if title.Name != "" && title.Name != s.Name && title.Name != s.Title && !slices.Contains(s.Aliases, title.Name) {
					s.Aliases = append(s.Aliases, title.Name)
				}
			}
		}
		if a.Rating != nil && a.Rating.MaxValue > 0 {
			s.Rating = a.Rating.Value * 10 / a.Rating.MaxValue
		}
	}
	return s
}

// Catalog follows every page. Never cache a partial response as the entire library.
func (c *Client) Catalog(refresh bool) ([]SeriesSummary, error) {
	c.catalogMu.Lock()
	defer c.catalogMu.Unlock()
	if !refresh && time.Now().Before(c.catalogUntil) {
		return c.catalog, nil
	}
	result := []SeriesSummary{}
	for page := 1; ; page++ {
		list, total, err := c.GetSeries(page, 100)
		if err != nil {
			return nil, err
		}
		for i := range list {
			result = append(result, summarize(&list[i]))
		}
		if len(result) >= total {
			break
		}
		if len(list) == 0 {
			return nil, fmt.Errorf("incomplete Shoko series list")
		}
	}
	c.catalog = result
	c.catalogUntil = time.Now().Add(2 * time.Minute)
	return result, nil
}

// GetPreferredPoster returns the UID of the preferred poster for a series,
// or an empty string if there is none. Shoko 6 serves every image by its UID.
func GetPreferredPoster(s *ShokoSeries) string {
	if s == nil || len(s.Images.Posters) == 0 {
		return ""
	}
	for _, p := range s.Images.Posters {
		if p.Preferred {
			return p.UID
		}
	}
	return s.Images.Posters[0].UID
}

type FolderMapping struct {
	ShokoID   int    `json:"shokoId"`
	Name      string `json:"name"`
	PosterURL string `json:"posterUrl,omitempty"`
	Source    string `json:"source"`
}

// MatchFolders uses a saved choice, file evidence or a unique exact title.
// Always key the result by actual local paths, even for equally named movies and shows.
func MatchFolders(paths []string, catalog []SeriesSummary, files SeriesFolderMap, overrides map[string]int) map[string]FolderMapping {
	ids := make(map[int]SeriesSummary)
	titles := make(map[string]int)
	for _, series := range catalog {
		ids[series.ID] = series
		for _, title := range []string{series.Name, series.Title} {
			if title != "" {
				addMatch(titles, strings.ToLower(title), series.ID)
			}
		}
	}
	result := make(map[string]FolderMapping)
	folders := map[string]bool{}
	for _, path := range paths {
		folders[path] = true
	}
	for _, path := range paths {
		name := filepath.Base(path)
		source := "manual"
		id, ok := overrides[path]
		if !ok && folders[filepath.Dir(path)] {
			// A saved parent applies to all seasons without their own
			// explicit choice. Inheritance is resolved by the caller.
			if _, parentManual := overrides[filepath.Dir(path)]; parentManual {
				continue
			}
			source = "files"
			id = files[filepath.Base(filepath.Dir(path))+"/"+name]
		} else if !ok {
			source = "files"
			id, ok = files[name]
			if !ok {
				source = "title"
				id = titles[strings.ToLower(name)]
			}
		}
		if series, found := ids[id]; found && id > 0 {
			result[path] = FolderMapping{ShokoID: id, Name: series.Name, PosterURL: series.PosterURL, Source: source}
		} else if source == "manual" {
			result[path] = FolderMapping{Source: source}
		}
	}
	return result
}
