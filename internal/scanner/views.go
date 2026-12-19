package scanner

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"link-anime/internal/models"
	"link-anime/internal/parser"
)

func (b *branch) show(path string) models.Show {
	show := models.Show{Name: b.Name, Path: path, Seasons: []models.Season{}, LooseFiles: []string{}}
	seasons := map[string]int{}
	for _, d := range b.Dirs {
		if filepath.Dir(d.Path) != b.Name {
			continue
		}
		name := filepath.Base(d.Path)
		if num := LibrarySeasonNumber(name); num >= 0 {
			seasons[name] = len(show.Seasons)
			show.Seasons = append(show.Seasons, models.Season{Path: filepath.Join(path, name), Number: num, Files: []string{}})
		}
	}
	for _, v := range b.Videos {
		folder, file, nested := strings.Cut(strings.TrimPrefix(v.Path, b.Name+"/"), "/")
		if !nested {
			show.LooseFiles = append(show.LooseFiles, folder)
		} else if i, ok := seasons[folder]; ok {
			season := &show.Seasons[i]
			season.Files = append(season.Files, file)
			season.Episodes++
		} else {
			continue
		}
		show.Episodes++
	}
	for _, s := range show.Seasons {
		slices.Sort(s.Files)
	}
	slices.SortStableFunc(show.Seasons, func(a, b models.Season) int { return a.Number - b.Number })
	return show
}

// Only count videos the linker can actually use. Extras still count toward size.
func (b *branch) download(root string) models.DownloadItem {
	item := models.DownloadItem{Name: b.Name, Path: filepath.Join(root, b.Name), IsDir: len(b.Dirs) > 0, Size: b.Size, Seasons: []int{}, Parsed: parser.ParseReleaseName(b.Name)}
	seasons := map[int]string{}
	for _, dir := range b.Dirs {
		if filepath.Dir(dir.Path) == b.Name {
			if n := SeasonNumber(filepath.Base(dir.Path)); n >= 0 {
				seasons[n] = dir.Path
			}
		}
	}
	eligible := map[string]bool{}
	for n, path := range seasons {
		item.Seasons = append(item.Seasons, n)
		eligible[path] = true
	}
	slices.Sort(item.Seasons)
	if len(seasons) == 0 {
		eligible[b.Name] = true
	}
	for _, f := range b.Videos {
		if item.IsDir && !eligible[filepath.Dir(f.Path)] {
			item.ExcludedVideos++
			continue
		}
		item.VideoCount++
		if f.Linked {
			item.LinkedCount++
		}
	}
	item.Linked = item.LinkedCount > 0
	return item
}

func hasHardlink(info os.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && stat.Nlink > 1
}

// One-off scans use the same inventory rules as the persistent index.
func ScanDownloads(dir string) ([]models.DownloadItem, error) {
	snapshot, err := NewIndex("").View(context.Background(), Downloads, dir)
	if err != nil {
		return nil, err
	}
	return snapshot.Downloads, nil
}
func ScanLibrary(dir string) ([]models.Show, error) {
	snapshot, err := NewIndex("").View(context.Background(), Shows, dir)
	if err != nil {
		return nil, err
	}
	return snapshot.Shows, nil
}
func ScanMovies(dir string) ([]models.Movie, error) {
	snapshot, err := NewIndex("").View(context.Background(), Movies, dir)
	if err != nil {
		return nil, err
	}
	return snapshot.Movies, nil
}
