package scanner

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"link-anime/internal/models"
	"link-anime/internal/statefile"
)

type Kind string

const (
	Shows       Kind = "shows"
	Movies      Kind = "movies"
	Downloads   Kind = "downloads"
	indexFormat      = 1
	// Directory times catch moves and new entries, but not in-place edits or
	// changes to link counts from another filesystem path.
	deepInterval = 6 * time.Hour
)

var ErrReplaced = errors.New("storage changed, verify the mount before a full rescan")
var ErrUnavailable = errors.New("storage unavailable")

type identity struct{ Device, Inode uint64 }
type stamp struct {
	identity
	Modified int64
}

func signature(info os.FileInfo) stamp {
	stat := info.Sys().(*syscall.Stat_t)
	return stamp{identity{uint64(stat.Dev), stat.Ino}, info.ModTime().UnixNano()}
}

type directory struct {
	Path  string
	Stamp stamp
}
type video struct {
	Path   string
	Size   int64
	ID     identity
	Linked bool
}

// One independently reusable top-level show, movie or download.
type branch struct {
	Name   string
	Stamp  stamp
	Dirs   []directory
	Videos []video
	Size   int64
}

// Snapshot is immutable once published. Only the raw file inventory is
// persisted. Rebuild the navigation and aggregate views from it in memory.
type Snapshot struct {
	Format      int
	Root        string
	Matcher     string
	Stamp       stamp
	Checked     time.Time
	DeepChecked time.Time
	Entries     []*branch

	Shows     []models.Show         `json:"-"`
	Movies    []models.Movie        `json:"-"`
	Downloads []models.DownloadItem `json:"-"`
	ShowList  []models.Show         `json:"-"`
	MovieList []models.Movie        `json:"-"`
	Folders   []string              `json:"-"`
	Size      int64                 `json:"-"`
	Seasons   int                   `json:"-"`
	Episodes  int                   `json:"-"`
	Files     map[string]int64      `json:"-"`
	ids       map[string]identity
	sources   map[identity][]string
}

// Keep one snapshot per root kind. Settings changes cannot return a
// different directory's entries, even if a refresh of the old one failed.
type Index struct{ slots map[Kind]*slot }
type slot struct {
	file    string
	current atomic.Pointer[Snapshot]
	writer  chan struct{}
	mu      sync.Mutex
	dirty   map[string]bool
	failed  bool
}

func NewIndex(dataDir string) *Index {
	idx := &Index{slots: make(map[Kind]*slot)}
	for _, k := range []Kind{Shows, Movies, Downloads} {
		s := &slot{writer: make(chan struct{}, 1)}
		idx.slots[k] = s
		if dataDir == "" {
			continue
		}
		s.file = filepath.Join(dataDir, "index-"+string(k)+".json")
		var v Snapshot
		if statefile.Read(s.file, &v) == nil && v.Format == indexFormat && v.Matcher == videoRe.String() && v.valid() {
			v.build(k)
			s.current.Store(&v)
		}
	}
	return idx
}

func (v *Snapshot) valid() bool {
	if v.Root == "" || v.Checked.IsZero() || v.Entries == nil {
		return false
	}
	for _, b := range v.Entries {
		if b == nil || filepath.Base(b.Name) != b.Name || !filepath.IsLocal(b.Name) || b.Name == "." {
			return false
		}
		for _, d := range b.Dirs {
			if !inside(b.Name, d.Path) {
				return false
			}
		}
		for _, f := range b.Videos {
			if !inside(b.Name, f.Path) {
				return false
			}
		}
	}
	return true
}

func inside(name, path string) bool {
	return filepath.IsLocal(path) && filepath.Clean(path) == path && (path == name || strings.HasPrefix(path, name+string(filepath.Separator)))
}

func (idx *Index) Last(k Kind, root string) *Snapshot {
	v := idx.slots[k].current.Load()
	if v != nil && v.Root == filepath.Clean(root) {
		return v
	}
	return nil
}

func rootStamp(root string) (stamp, error) {
	if root == "" {
		return stamp{}, ErrUnavailable
	}
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0444 == 0 || info.Mode().Perm()&0111 == 0 {
		return stamp{}, ErrUnavailable
	}
	return signature(info), nil
}

// Check the live root, independent of the cached directory listing.
func (idx *Index) Check(k Kind, root string) error {
	actual, err := rootStamp(root)
	if err != nil {
		return err
	}
	if last := idx.Last(k, root); last != nil && last.Stamp.identity != actual.identity {
		return ErrReplaced
	}
	return nil
}

func (s *slot) mark(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dirty == nil {
		s.dirty = make(map[string]bool)
	}
	s.dirty[name] = true
}

// Changed also invalidates the corresponding download on unlink. The link
// count can change without any write to the source directory.
func (idx *Index) Changed(k Kind, root string, paths ...string) {
	last := idx.Last(k, root)
	downloads := idx.slots[Downloads].current.Load()
	for _, path := range paths {
		rel, err := filepath.Rel(root, path)
		if err != nil || !filepath.IsLocal(rel) || rel == "." {
			continue
		}
		name, _, _ := strings.Cut(rel, string(filepath.Separator))
		idx.slots[k].mark(name)
		if k != Downloads && last != nil && downloads != nil {
			if id, ok := last.ids[path]; ok {
				for _, source := range downloads.sources[id] {
					idx.slots[Downloads].mark(source)
				}
			}
		}
	}
}

// Pending reports invalidations that arrived after a scan took its work.
// They must wake the worker even if the original signal was coalesced.
func (idx *Index) Pending(k Kind) bool {
	s := idx.slots[k]
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.dirty) > 0
}

type Progress func(done, total int)
type Result struct{ Read, Reused int }

func (idx *Index) View(ctx context.Context, k Kind, root string) (*Snapshot, error) {
	// Readers can still browse the last complete view during a periodic scan.
	if last := idx.Last(k, root); last != nil {
		actual, err := rootStamp(root)
		if err != nil {
			return last, err
		}
		if actual.identity != last.Stamp.identity {
			return last, ErrReplaced
		}
		s := idx.slots[k]
		s.mu.Lock()
		pending := len(s.dirty) > 0 || s.failed
		s.mu.Unlock()
		if actual == last.Stamp && !pending {
			return last, nil
		}
	}
	v, _, err := idx.scan(ctx, k, root, browse, nil)
	return v, err
}

func (idx *Index) Refresh(ctx context.Context, k Kind, root string, full bool, report Progress) (*Snapshot, Result, error) {
	mode := reconcileChanges
	if full {
		mode = forceRescan
	}
	return idx.scan(ctx, k, root, mode, report)
}

// Verify rereads files for a manual decision. Only a separate, explicit
// full rescan is allowed to adopt a different storage volume.
func (idx *Index) Verify(ctx context.Context, k Kind, root string) (*Snapshot, error) {
	v, _, err := idx.scan(ctx, k, root, verifyFiles, nil)
	return v, err
}

type scanMode uint8

const (
	browse scanMode = iota
	reconcileChanges
	verifyFiles
	forceRescan
)

func (idx *Index) scan(ctx context.Context, k Kind, root string, mode scanMode, report Progress) (*Snapshot, Result, error) {
	reconcile := mode != browse
	full := mode == verifyFiles || mode == forceRescan
	s := idx.slots[k]
	select {
	case s.writer <- struct{}{}:
		defer func() { <-s.writer }()
	case <-ctx.Done():
		return idx.Last(k, root), Result{}, ctx.Err()
	}
	last := idx.Last(k, root)
	actual, err := rootStamp(root)
	if err != nil {
		return last, Result{}, err
	}
	if mode != forceRescan && last != nil && last.Stamp.identity != actual.identity {
		return last, Result{}, ErrReplaced
	}
	s.mu.Lock()
	// A top-level directory may have been replaced under the same name.
	reconcile = reconcile || s.failed || last != nil && last.Stamp != actual
	dirty := s.dirty
	if !reconcile && last != nil && last.Stamp == actual && len(dirty) == 0 {
		s.mu.Unlock()
		return last, Result{}, nil
	}
	// Leave newer invalidations pending for the next scan.
	s.dirty = nil
	s.failed = s.failed || len(dirty) > 0
	s.mu.Unlock()
	next, result, err := collect(ctx, k, filepath.Clean(root), actual, last, dirty, reconcile, full, report)
	if err != nil {
		s.mu.Lock()
		for name := range dirty {
			if s.dirty == nil {
				s.dirty = make(map[string]bool)
			}
			s.dirty[name] = true
		}
		s.failed = err != context.Canceled || len(s.dirty) > 0
		s.mu.Unlock()
		return last, result, err
	}
	if s.file != "" && (last == nil || result.Read != 0 || len(last.Entries) != len(next.Entries) || next.DeepChecked != last.DeepChecked || next.Stamp != last.Stamp) {
		if err := statefile.Replace(s.file, next); err != nil {
			log.Printf("Could not save %s index: %v", k, err)
		}
	}
	s.current.Store(next)
	s.mu.Lock()
	s.failed = false
	s.mu.Unlock()
	return next, result, nil
}

func collect(ctx context.Context, k Kind, root string, actual stamp, last *Snapshot, dirty map[string]bool, reconcile, full bool, report Progress) (*Snapshot, Result, error) {
	result := Result{}
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, result, ErrUnavailable
	}
	now := time.Now().UTC()
	v := &Snapshot{Format: indexFormat, Matcher: videoRe.String(), Root: root, Stamp: actual, Checked: now, DeepChecked: now, Entries: []*branch{}}
	old := map[string]*branch{}
	if last != nil && !full && now.Sub(last.DeepChecked) < deepInterval {
		v.DeepChecked = last.DeepChecked
		for _, b := range last.Entries {
			old[b.Name] = b
		}
	}
	if last != nil && actual.identity != last.Stamp.identity && len(entries) == 0 && len(last.Entries) > 0 {
		return nil, result, ErrReplaced
	}
	if report != nil {
		report(0, len(entries))
	}
	for i, e := range entries {
		if err := ctx.Err(); err != nil {
			return nil, result, err
		}
		name := e.Name()
		if e.IsDir() || e.Type().IsRegular() && IsVideo(name) {
			b := old[name]
			if b != nil && !dirty[name] && (!reconcile || b.unchanged(root)) {
				result.Reused++
			} else {
				b, err = readBranch(ctx, root, name)
				if err != nil {
					return nil, result, err
				}
				result.Read++
			}
			v.Entries = append(v.Entries, b)
		}
		if report != nil {
			report(i+1, len(entries))
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, result, err
	}
	after, err := rootStamp(root)
	if err != nil || after != actual {
		return nil, result, fmt.Errorf("%s changed during scan, retry", k)
	}
	// A newly mounted empty volume may still contain system folders, e.g.
	// lost+found. Never discard an inventory of videos for such a replacement.
	if last != nil && last.Stamp.identity != actual.identity && last.hasVideos() && !v.hasVideos() {
		return nil, result, ErrReplaced
	}
	if last != nil && result.Read == 0 && len(last.Entries) == len(v.Entries) {
		// Share the derived views, too. The full inventory has not changed.
		copy := *last
		copy.Checked, copy.DeepChecked, copy.Stamp = now, v.DeepChecked, actual
		return &copy, result, nil
	}
	v.build(k)
	return v, result, nil
}

func (v *Snapshot) hasVideos() bool {
	return slices.ContainsFunc(v.Entries, func(b *branch) bool { return len(b.Videos) > 0 })
}

func (b *branch) unchanged(root string) bool {
	if len(b.Dirs) == 0 {
		info, err := os.Lstat(filepath.Join(root, b.Name))
		return err == nil && info.Mode().IsRegular() && signature(info) == b.Stamp && len(b.Videos) == 1 && hasHardlink(info) == b.Videos[0].Linked && info.Size() == b.Videos[0].Size
	}
	for _, dir := range b.Dirs {
		info, err := os.Lstat(filepath.Join(root, dir.Path))
		if err != nil || !info.IsDir() || signature(info) != dir.Stamp {
			return false
		}
	}
	return true
}

func readBranch(ctx context.Context, root, name string) (*branch, error) {
	b := &branch{Name: name}
	err := filepath.Walk(filepath.Join(root, name), func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if rel == name {
			b.Stamp = signature(info)
		}
		if info.IsDir() {
			b.Dirs = append(b.Dirs, directory{rel, signature(info)})
		} else if info.Mode().IsRegular() {
			b.Size += info.Size()
			if IsVideo(info.Name()) {
				b.Videos = append(b.Videos, video{rel, info.Size(), signature(info).identity, hasHardlink(info)})
			}
		}
		return nil
	})
	return b, err
}

func (v *Snapshot) build(k Kind) {
	v.Shows = []models.Show{}
	v.Movies = []models.Movie{}
	v.ShowList = []models.Show{}
	v.MovieList = []models.Movie{}
	v.Downloads = []models.DownloadItem{}
	v.Files = make(map[string]int64)
	v.ids = make(map[string]identity)
	v.sources = make(map[identity][]string)
	slices.SortStableFunc(v.Entries, func(a, b *branch) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	for _, b := range v.Entries {
		for _, f := range b.Videos {
			if k == Downloads {
				v.sources[f.ID] = append(v.sources[f.ID], b.Name)
			} else {
				path := filepath.Join(v.Root, f.Path)
				v.Size += f.Size
				v.Files[path] = f.Size
				v.ids[path] = f.ID
			}
		}
		if k == Downloads {
			v.Downloads = append(v.Downloads, b.download(v.Root))
			continue
		}
		if len(b.Dirs) == 0 {
			continue
		}
		path := filepath.Join(v.Root, b.Name)
		v.Folders = append(v.Folders, path)
		if k == Movies {
			m := models.Movie{Name: b.Name, Path: path, Files: len(b.Videos), Filenames: []string{}}
			v.MovieList = append(v.MovieList, m)
			for _, f := range b.Videos {
				m.Filenames = append(m.Filenames, strings.TrimPrefix(f.Path, b.Name+"/"))
			}
			slices.Sort(m.Filenames)
			v.Movies = append(v.Movies, m)
		} else {
			show := b.show(path)
			v.Shows = append(v.Shows, show)
			v.Episodes += show.Episodes
			v.Seasons += len(show.Seasons)
			show.LooseFiles = []string{}
			show.Seasons = slices.Clone(show.Seasons)
			for i, season := range show.Seasons {
				show.Seasons[i].Files = []string{}
				v.Folders = append(v.Folders, season.Path)
			}
			v.ShowList = append(v.ShowList, show)
		}
	}
}
