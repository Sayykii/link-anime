package shoko

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"link-anime/internal/scanner"
)

// SeriesFolderMap maps library folder names to Shoko series IDs.
// It uses Shoko's file locations to determine which series lives in which folder.
type SeriesFolderMap map[string]int // folderName → shokoSeriesID

// shokoFile represents a file in the Shoko API.
type shokoFile struct {
	// Extra media fields must not affect the correction revision.
	quality   FileQuality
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
	return c.FoldersContext(context.Background(), refresh)
}
func (c *Client) FoldersContext(ctx context.Context, refresh bool) (SeriesFolderMap, error) {
	inv, err := c.inventory(readOptions{ctx: ctx, refresh: refresh}, false)
	return inv.folders, err
}

func (c *Client) fileIndex(refresh, details bool) (SeriesFolderMap, []shokoFile, error) {
	inv, err := c.inventory(readOptions{ctx: context.Background(), refresh: refresh}, details)
	return inv.folders, inv.files, err
}
func (c *Client) inventory(opts readOptions, details bool) (fileInventory, error) {
	return c.cache.files.get(opts.ctx, 0, opts.refresh, details, func(rich bool) (fileInventory, error) {
		all, err := c.readFiles(opts, rich)
		if rich && errors.Is(err, unsupported) {
			all, err = c.readFiles(opts, false)
		}
		if err != nil {
			return fileInventory{}, err
		}
		result := make(SeriesFolderMap)
		v := fileInventory{folders: result, files: all, byID: make(map[int]int, len(all)), byPath: make(map[string][]int)}
		for i := range all {
			file := &all[i]
			if file.ID > 0 {
				if _, exists := v.byID[file.ID]; exists {
					return fileInventory{}, fmt.Errorf("Shoko returned duplicate file IDs. Refresh to try again.")
				}
				v.byID[file.ID] = i
			}
			for _, location := range file.Locations {
				// Index suffixes once for managed folders above the library root.
				path := normalizePath(location.RelativePath)
				for strings.Contains(path, "/") {
					v.byPath[path] = append(v.byPath[path], i)
					_, path, _ = strings.Cut(path, "/")
				}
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
		if !rich {
			v.pages = &memo[int, []shokoFile]{}
		}
		return v, nil
	})
}

// SeriesSummary is the browse index. Keep full descriptions, image collections
// and other detail-only data out of both the cache and the library response.
type SeriesSummary struct {
	AniDB     int      `json:"anidb,omitempty"`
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
	s := SeriesSummary{ID: series.IDs.ID, AniDB: series.IDs.AniDB, Name: series.Name, Local: series.Sizes.Local.Episodes,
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
	return c.CatalogContext(context.Background(), refresh)
}
func (c *Client) CatalogContext(ctx context.Context, refresh bool) ([]SeriesSummary, error) {
	return c.catalog(readOptions{ctx: ctx, refresh: refresh})
}
func (c *Client) PreviousCatalog() ([]SeriesSummary, bool) { return c.cache.catalog.previous(0) }
func (c *Client) catalog(opts readOptions) ([]SeriesSummary, error) {
	return c.cache.catalog.get(opts.ctx, 0, opts.refresh, false, func(bool) ([]SeriesSummary, error) {
		result := []SeriesSummary{}
		seen := map[int]bool{}
		expected := -1
		for page := 1; ; page++ {
			list, total, err := c.getSeries(opts.ctx, page, 100)
			if err != nil {
				return nil, err
			}
			if expected >= 0 && expected != total || len(result)+len(list) > total {
				return nil, fmt.Errorf("Shoko catalog changed during refresh")
			}
			expected = total
			for i := range list {
				id := list[i].IDs.ID
				if id <= 0 || seen[id] {
					return nil, fmt.Errorf("invalid Shoko series list")
				}
				seen[id] = true
				result = append(result, summarize(&list[i]))
			}
			opts.update("Reading series", len(result), total)
			if len(result) >= total {
				break
			}
			if len(list) == 0 {
				return nil, fmt.Errorf("incomplete Shoko series list")
			}
		}
		return result, nil
	})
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
