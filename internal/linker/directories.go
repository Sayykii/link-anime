package linker

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"

	"link-anime/internal/database"
)

// Only claim directories created by a successful Mkdir. A pre-existing empty
// season can be a deliberate part of the user's library.
type createdDirs map[string]string

func (dirs createdDirs) ensure(root, dest string) error {
	if !within(root, dest) {
		return ErrChanged
	}
	if info, err := os.Stat(dest); err == nil && info.IsDir() {
		return nil
	}
	// The root is managed by the host. Create only child folders, so
	// a disconnected mount cannot silently become an ordinary directory.
	if info, err := os.Stat(root); err != nil || !info.IsDir() {
		return ErrChanged
	}
	relative, err := filepath.Rel(root, dest)
	if err != nil {
		return err
	}
	path := root
	for _, part := range strings.Split(relative, string(filepath.Separator)) {
		path = filepath.Join(path, part)
		err := os.Mkdir(path, 0755)
		if err != nil && !os.IsExist(err) {
			return err
		}
		info, statErr := os.Lstat(path)
		if statErr != nil || !info.IsDir() {
			return ErrChanged
		}
		if err == nil {
			dirs[path] = identity(info)
		}
	}
	return nil
}

func removeEmpty(path, key string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.IsDir() && identity(info) == key && syscall.Rmdir(path) == nil
}

// If a link or the database write failed, discard any unused new folders.
func (dirs createdDirs) discardEmpty() {
	paths := make([]string, 0, len(dirs))
	for path := range dirs {
		paths = append(paths, path)
	}
	sort.Sort(sort.Reverse(sort.StringSlice(paths)))
	for _, path := range paths {
		if removeEmpty(path, dirs[path]) {
			delete(dirs, path)
		}
	}
}

func (r Roots) prune(dir string) {
	for r.LibraryPath(dir) {
		var key string
		err := database.DB.QueryRow("SELECT identity FROM link_directories WHERE path=?", dir).Scan(&key)
		if err != nil || !removeEmpty(dir, key) {
			return
		}
		database.DB.Exec("DELETE FROM link_directories WHERE path=?", dir)
		dir = filepath.Dir(dir)
	}
}
