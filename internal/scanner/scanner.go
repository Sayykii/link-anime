package scanner

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"

	"link-anime/internal/models"
	"link-anime/internal/parser"
)

// videoRe matches video file extensions.
var videoRe *regexp.Regexp

// InitVideoExtensions compiles the video extension regex.
func InitVideoExtensions(exts []string) {
	pattern := `(?i)\.(?:` + strings.Join(exts, "|") + `)$`
	videoRe = regexp.MustCompile(pattern)
}

func init() {
	// Default, overridden by InitVideoExtensions if called.
	InitVideoExtensions([]string{"mkv", "mp4", "avi"})
}

// IsVideo checks if a filename has a video extension.
func IsVideo(name string) bool {
	return videoRe.MatchString(name)
}

// ScanLibrary returns all shows in the media directory.
func ScanLibrary(mediaDir string) ([]models.Show, error) {
	entries, err := os.ReadDir(mediaDir)
	if err != nil {
		if os.IsNotExist(err) {
			return []models.Show{}, nil
		}
		return nil, fmt.Errorf("read media dir: %w", err)
	}

	shows := []models.Show{}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}

		showPath := filepath.Join(mediaDir, entry.Name())
		show := models.Show{
			Name:       entry.Name(),
			Path:       showPath,
			Seasons:    []models.Season{},
			LooseFiles: []string{},
		}

		// Scan seasons
		seasonEntries, err := os.ReadDir(showPath)
		if err != nil {
			continue
		}

		for _, se := range seasonEntries {
			if !se.IsDir() {
				if IsVideo(se.Name()) {
					show.LooseFiles = append(show.LooseFiles, se.Name())
				}
				continue
			}

			seasonNum := LibrarySeasonNumber(se.Name())
			if seasonNum < 0 {
				// Count loose videos at show root that might be in non-season dirs
				continue
			}

			seasonPath := filepath.Join(showPath, se.Name())
			files := collectVideos(seasonPath)
			show.Seasons = append(show.Seasons, models.Season{
				Number:   seasonNum,
				Path:     seasonPath,
				Episodes: len(files),
				Files:    files,
			})
			show.Episodes += len(files)
		}

		// Also count loose videos at show root
		show.Episodes += len(show.LooseFiles)

		sort.Slice(show.Seasons, func(i, j int) bool {
			return show.Seasons[i].Number < show.Seasons[j].Number
		})

		shows = append(shows, show)
	}

	sort.Slice(shows, func(i, j int) bool {
		return strings.ToLower(shows[i].Name) < strings.ToLower(shows[j].Name)
	})

	return shows, nil
}

// ScanMovies returns all movies in the movies directory.
func ScanMovies(moviesDir string) ([]models.Movie, error) {
	entries, err := os.ReadDir(moviesDir)
	if err != nil {
		if os.IsNotExist(err) {
			return []models.Movie{}, nil
		}
		return nil, fmt.Errorf("read movies dir: %w", err)
	}

	movies := []models.Movie{}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}

		moviePath := filepath.Join(moviesDir, entry.Name())
		files := collectVideos(moviePath)
		movies = append(movies, models.Movie{
			Name:      entry.Name(),
			Path:      moviePath,
			Files:     len(files),
			Filenames: files,
		})
	}

	sort.Slice(movies, func(i, j int) bool {
		return strings.ToLower(movies[i].Name) < strings.ToLower(movies[j].Name)
	})

	return movies, nil
}

// ScanDownloads returns all downloadable items (folders + loose video files).
// Each item includes a Linked flag based on whether its video files have hardlink count > 1.
func ScanDownloads(downloadDir string) ([]models.DownloadItem, error) {
	entries, err := os.ReadDir(downloadDir)
	if err != nil {
		if os.IsNotExist(err) {
			return []models.DownloadItem{}, nil
		}
		return nil, fmt.Errorf("read download dir: %w", err)
	}

	items := []models.DownloadItem{}
	for _, entry := range entries {
		fullPath := filepath.Join(downloadDir, entry.Name())

		item := models.DownloadItem{Name: entry.Name(), Path: fullPath, IsDir: entry.IsDir(), Seasons: []int{}}
		if entry.IsDir() {
			scanDownloadFolder(&item)
		} else {
			if !IsVideo(entry.Name()) {
				continue
			}
			info, err := entry.Info()
			if err != nil {
				continue
			}
			item.VideoCount = 1
			item.Size = info.Size()
			if hasHardlink(info) {
				item.LinkedCount = 1
			}
		}
		item.Linked = item.LinkedCount > 0
		item.Parsed = parser.ParseReleaseName(item.Name)
		items = append(items, item)
	}

	sort.Slice(items, func(i, j int) bool {
		return strings.ToLower(items[i].Name) < strings.ToLower(items[j].Name)
	})

	return items, nil
}

func hasHardlink(info os.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && stat.Nlink > 1
}

// Keep coverage aligned with Link: flat releases link files in the root,
// while season packs link files directly inside the detected season folders.
// Unrelated extras still contribute to disk size but don't become pending links.
func scanDownloadFolder(item *models.DownloadItem) {
	seasons := FindSeasonDirs(item.Path)
	eligible := make(map[string]bool)
	if len(seasons) == 0 {
		eligible[item.Path] = true
	}
	for number, dir := range seasons {
		item.Seasons = append(item.Seasons, number)
		eligible[dir] = true
	}
	sort.Ints(item.Seasons)
	filepath.Walk(item.Path, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		item.Size += info.Size()
		if IsVideo(info.Name()) {
			if !eligible[filepath.Dir(path)] {
				item.ExcludedVideos++
				return nil
			}
			item.VideoCount++
			if hasHardlink(info) {
				item.LinkedCount++
			}
		}
		return nil
	})
}

// LibrarySize calculates total video file size across media + movies dirs.
func LibrarySize(mediaDir, moviesDir string) int64 {
	var total int64
	for _, dir := range []string{mediaDir, moviesDir} {
		filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
			if err != nil {
				return nil
			}
			if !info.IsDir() && IsVideo(info.Name()) {
				total += info.Size()
			}
			return nil
		})
	}
	return total
}

// FindSeasonDirs detects season subdirectories within a source path.
// Returns a map of season number -> directory path.
func FindSeasonDirs(sourcePath string) map[int]string {
	result := make(map[int]string)
	entries, err := os.ReadDir(sourcePath)
	if err != nil {
		return result
	}

	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		snum := SeasonNumber(entry.Name())
		if snum >= 0 {
			result[snum] = filepath.Join(sourcePath, entry.Name())
		}
	}
	return result
}

// SeasonDestination reuses the spelling already present in the library.
// Prefer the original default when a library already contains duplicates.
func SeasonDestination(showDir string, number int) string {
	defaultName := fmt.Sprintf("Season %d", number)
	entries, _ := os.ReadDir(showDir)
	name := ""
	for _, entry := range entries {
		if !entry.IsDir() || LibrarySeasonNumber(entry.Name()) != number {
			continue
		}
		if name == "" || entry.Name() == defaultName {
			name = entry.Name()
		}
	}
	if name == "" {
		name = defaultName
	}
	return filepath.Join(showDir, name)
}

// CountVideosIn counts video files in a directory (recursively within that dir only for depth 1).
func CountVideosIn(dir string) int {
	return countVideos(dir)
}

// --- helpers ---

var reSeasonDir = regexp.MustCompile(`(?i)^(?:season\s*0*(\d+)|s0*(\d+))(?:\s|$)`)

// LibrarySeasonNumber recognizes Specials in an existing library without
// changing how download packs are parsed or new directories are named.
func LibrarySeasonNumber(name string) int {
	if strings.EqualFold(name, "Specials") {
		return 0
	}
	return SeasonNumber(name)
}

func SeasonNumber(name string) int {
	m := reSeasonDir.FindStringSubmatch(name)
	if m == nil {
		return -1
	}
	numStr := m[1]
	if numStr == "" {
		numStr = m[2]
	}
	n, err := strconv.Atoi(numStr)
	if err != nil {
		return -1
	}
	return n
}

func countVideos(dir string) int {
	count := 0
	filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if !info.IsDir() && IsVideo(info.Name()) {
			count++
		}
		return nil
	})
	return count
}

// collectVideos walks a directory and returns sorted paths relative to the selected folder.
func collectVideos(dir string) []string {
	files := []string{}
	filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if !info.IsDir() && IsVideo(info.Name()) {
			if relative, err := filepath.Rel(dir, path); err == nil {
				files = append(files, relative)
			}
		}
		return nil
	})
	sort.Strings(files)
	return files
}

// FilenameSeason is advisory. AniDB often counts episodes continuously
// where release groups restart the counter for each season.
var explicitSeason = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])s([0-9]{1,3})e[0-9]{1,4}(?:[^a-z0-9]|$)`)

func FilenameSeason(name string) (int, bool) {
	match := explicitSeason.FindStringSubmatch(name)
	if match == nil {
		return 0, false
	}
	n, err := strconv.Atoi(match[1])
	return n, err == nil
}
