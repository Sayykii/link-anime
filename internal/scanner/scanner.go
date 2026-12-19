package scanner

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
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
