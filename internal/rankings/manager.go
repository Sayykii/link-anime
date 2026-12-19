package rankings

import (
	"context"
	"log"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"link-anime/internal/statefile"
)

const lifetime = 24 * time.Hour

type Status struct {
	Updated   int64 `json:"updated"`
	Failed    bool  `json:"failed"`
	Available bool  `json:"available"`
	Stale     bool  `json:"stale"`
}

type Guides struct {
	Tiers      Tiers             `json:"tiers"`
	AniList    int               `json:"anilist,omitempty"`
	Series     *Entry            `json:"series,omitempty"`
	Matches    map[string][]Pick `json:"matches"`
	Sources    map[string]Status `json:"sources"`
	Refreshing bool              `json:"refreshing"`
}

// Each provider has an independent, immutable last-good snapshot. Failed
// reads leave both the file and published data intact.
type cache[T any] struct {
	Updated int64
	Value   T
	failed  bool
}

func (c cache[T]) status() Status {
	return Status{Updated: c.Updated, Available: c.Updated > 0, Failed: c.failed, Stale: c.Updated > 0 && time.Since(time.Unix(c.Updated, 0)) >= lifetime}
}

type Manager struct {
	feeds       feeds
	dir         string
	mu          sync.RWMutex
	trash       cache[Tiers]
	sea         cache[map[int]Entry]
	ids         cache[map[int]int]
	refreshing  atomic.Bool
	wake        chan struct{}
	lastAttempt time.Time
}

func (m *Manager) path(name string) string { return filepath.Join(m.dir, "guides-v1-"+name+".json") }

func New(dir string) *Manager {
	m := &Manager{dir: dir, feeds: publicFeeds(), wake: make(chan struct{}, 1)}
	if statefile.Read(m.path("trash"), &m.trash) != nil || len(m.trash.Value.Web) == 0 || len(m.trash.Value.BD) == 0 {
		m.trash = cache[Tiers]{}
	}
	if statefile.Read(m.path("seadex"), &m.sea) != nil || len(m.sea.Value) == 0 {
		m.sea = cache[map[int]Entry]{}
	}
	if statefile.Read(m.path("mapping"), &m.ids) != nil || len(m.ids.Value) == 0 {
		m.ids = cache[map[int]int]{}
	}
	return m
}

func (m *Manager) Lookup(anidb int, hashes []string) Guides {
	m.mu.RLock()
	trash, sea, ids := m.trash, m.sea, m.ids
	refreshing := m.refreshing.Load()
	m.mu.RUnlock()
	out := Guides{Tiers: trash.Value, AniList: ids.Value[anidb], Matches: map[string][]Pick{}, Refreshing: refreshing,
		Sources: map[string]Status{"trash": trash.status(), "seadex": sea.status(), "mapping": ids.status()}}
	if entry, ok := sea.Value[out.AniList]; ok {
		out.Series = &entry
	}
	if len(hashes) > 0 {
		requested := make(map[string]bool, len(hashes))
		for _, hash := range hashes {
			requested[strings.ToLower(hash)] = true
		}
		for _, entry := range sea.Value {
			for _, pick := range entry.Picks {
				if requested[pick.Hash] {
					out.Matches[pick.Hash] = append(out.Matches[pick.Hash], pick)
				}
			}
		}
	}
	return out
}

func refresh[T any](ctx context.Context, m *Manager, key string, dest *cache[T], fetch func(context.Context) (T, error), force bool) {
	m.mu.RLock()
	status := dest.status()
	m.mu.RUnlock()
	if !force && status.Available && !status.Stale {
		return
	}
	value, err := fetch(ctx)
	if ctx.Err() == context.Canceled {
		return
	}
	next := cache[T]{Updated: time.Now().Unix(), Value: value}
	if err == nil {
		err = statefile.Replace(m.path(key), &next)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err != nil {
		log.Printf("Release rankings: %s update failed: %v", key, err)
		dest.failed = true
		return
	}
	*dest = next
}

func (m *Manager) sync(ctx context.Context, force bool) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	var wg sync.WaitGroup
	wg.Add(3)
	go func() { defer wg.Done(); refresh(ctx, m, "trash", &m.trash, m.feeds.trash, force) }()
	go func() { defer wg.Done(); refresh(ctx, m, "seadex", &m.sea, m.feeds.seadex, force) }()
	go func() { defer wg.Done(); refresh(ctx, m, "mapping", &m.ids, m.feeds.mapping, force) }()
	wg.Wait()
}

// RequestRefresh coalesces button presses and bounds provider traffic.
func (m *Manager) RequestRefresh() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if time.Since(m.lastAttempt) < time.Minute || !m.refreshing.CompareAndSwap(false, true) {
		return false
	}
	m.lastAttempt = time.Now()
	m.wake <- struct{}{}
	return true
}

func (m *Manager) Start() func() {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	m.refreshing.Store(true)
	go func() {
		defer close(done)
		tick := time.NewTicker(time.Hour)
		defer tick.Stop()
		m.sync(ctx, false)
		m.refreshing.Store(false)
		for {
			select {
			case <-ctx.Done():
				return
			case <-m.wake:
				m.sync(ctx, true)
			case <-tick.C:
				if !m.refreshing.CompareAndSwap(false, true) {
					continue
				}
				m.sync(ctx, false)
			}
			m.refreshing.Store(false)
		}
	}()
	return func() { cancel(); <-done }
}
