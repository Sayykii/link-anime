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
			Name:    entry.Name(),
			Path:    showPath,
			Seasons: []models.Season{},
		}

		// Scan seasons
		seasonEntries, err := os.ReadDir(showPath)
		if err != nil {
			continue
		}

		for _, se := range seasonEntries {
			if !se.IsDir() {
				continue
			}

			seasonNum := parseSeasonDir(se.Name())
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
		show.Episodes += countVideosFlat(showPath)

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
		fileCount := countVideos(moviePath)
		movies = append(movies, models.Movie{
			Name:  entry.Name(),
			Path:  moviePath,
			Files: fileCount,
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

		if entry.IsDir() {
			vc := countVideos(fullPath)
			size := dirSize(fullPath)
			seasonDirs := FindSeasonDirs(fullPath)
			seasons := make([]int, 0, len(seasonDirs))
			for n := range seasonDirs {
				seasons = append(seasons, n)
			}
			sort.Ints(seasons)
			items = append(items, models.DownloadItem{
				Name:       entry.Name(),
				Path:       fullPath,
				IsDir:      true,
				VideoCount: vc,
				Size:       size,
				Linked:     hasLinkedVideos(fullPath),
				Seasons:    seasons,
			})
		} else if IsVideo(entry.Name()) {
			info, err := entry.Info()
			if err != nil {
				continue
			}
			items = append(items, models.DownloadItem{
				Name:       entry.Name(),
				Path:       fullPath,
				IsDir:      false,
				Seasons:    []int{},
				VideoCount: 1,
				Size:       info.Size(),
				Linked:     isFileLinked(fullPath),
			})
		}
	}

	sort.Slice(items, func(i, j int) bool {
		return strings.ToLower(items[i].Name) < strings.ToLower(items[j].Name)
	})

	return items, nil
}

// isFileLinked checks if a file has hardlink count > 1.
func isFileLinked(path string) bool {
	var stat syscall.Stat_t
	if err := syscall.Stat(path, &stat); err != nil {
		return false
	}
	return stat.Nlink > 1
}

// hasLinkedVideos checks if any video file in the directory tree has a hardlink
// count > 1.
//
// It must recurse: download folders commonly nest their episodes under
// "Season NN" subdirectories, and a top-level-only scan reports such a folder as
// never linked — so a fully linked show keeps being offered for linking.
func hasLinkedVideos(dir string) bool {
	linked := false
	filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil || linked {
			return nil
		}
		if info.IsDir() || !IsVideo(info.Name()) {
			return nil
		}
		if isFileLinked(path) {
			linked = true
			return filepath.SkipAll
		}
		return nil
	})
	return linked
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
		snum := parseSeasonDir(entry.Name())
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
		if !entry.IsDir() || parseSeasonDir(entry.Name()) != number {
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

func parseSeasonDir(name string) int {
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

func countVideosFlat(dir string) int {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	count := 0
	for _, e := range entries {
		if !e.IsDir() && IsVideo(e.Name()) {
			count++
		}
	}
	return count
}

// collectVideos walks a directory and returns sorted video filenames (names only, not paths).
func collectVideos(dir string) []string {
	files := []string{}
	filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if !info.IsDir() && IsVideo(info.Name()) {
			files = append(files, info.Name())
		}
		return nil
	})
	sort.Strings(files)
	return files
}

func dirSize(dir string) int64 {
	var total int64
	filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if !info.IsDir() {
			total += info.Size()
		}
		return nil
	})
	return total
}
