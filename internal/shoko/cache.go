package shoko

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

// Each client owns its cache. A server/key change creates a new client, so
// cached results cannot travel across connections. Published values are
// immutable, including their nested slices.
type memo[K comparable, T any] struct {
	mu    sync.Mutex
	items map[K]*entry[T]
}
type entry[T any] struct {
	value       T
	saved, used time.Time
	valid, rich bool
	reading     *flight[T]
}
type flight[T any] struct {
	done  chan struct{}
	rich  bool
	value T
	err   error
}

const metadataTTL = 2 * time.Minute
const seriesLimit = 96

// Never promote a partial list or an in-flight read invalidated by a write.
// Concurrent misses, including explicit refreshes, share one upstream call.
// Rich indexes satisfy basic reads, but never the other way around.
func (m *memo[K, T]) get(ctx context.Context, key K, refresh, rich bool, read func(bool) (T, error)) (T, error) {
	var zero T
	for {
		if err := ctx.Err(); err != nil {
			return zero, err
		}
		m.mu.Lock()
		if m.items == nil {
			m.items = make(map[K]*entry[T])
		}
		e := m.items[key]
		if e == nil {
			if len(m.items) >= seriesLimit {
				var oldest *entry[T]
				var evict K
				for k, item := range m.items {
					if item.reading == nil && (oldest == nil || item.used.Before(oldest.used)) {
						oldest, evict = item, k
					}
				}
				if oldest != nil {
					delete(m.items, evict)
				}
			}
			e = &entry[T]{}
			m.items[key] = e
		}
		e.used = time.Now()
		fresh := e.valid && time.Since(e.saved) < metadataTTL
		if job := e.reading; job != nil {
			m.mu.Unlock()
			select {
			case <-ctx.Done():
				return zero, ctx.Err()
			case <-job.done:
				if errors.Is(job.err, context.Canceled) && ctx.Err() == nil {
					continue
				}
				if job.err == nil && rich && !job.rich {
					continue
				}
				return job.value, job.err
			}
		}
		if !refresh && fresh && (!rich || e.rich) {
			v := e.value
			m.mu.Unlock()
			return v, nil
		}
		job := &flight[T]{done: make(chan struct{}), rich: rich || fresh && e.rich}
		e.reading = job
		m.mu.Unlock()

		value, err := read(job.rich)
		m.mu.Lock()
		if e.reading != job {
			value = zero
			err = errors.New("Shoko changed during refresh. Try again.")
		} else {
			e.reading = nil
			if err == nil {
				e.value, e.rich, e.saved, e.valid = value, job.rich, time.Now(), true
			} else if !errors.Is(err, context.Canceled) {
				e.valid = false
			}
		}
		job.value, job.err = value, err
		close(job.done)
		m.mu.Unlock()
		return value, err
	}
}

// existing is for a narrower query that can reuse a richer completed read.
func (m *memo[K, T]) existing(key K, rich bool) (T, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if e := m.items[key]; e != nil && e.valid && e.reading == nil && (!rich || e.rich) && time.Since(e.saved) < metadataTTL {
		return e.value, true
	}
	var zero T
	return zero, false
}

// Only browse endpoints may opt into this fallback. Callers must explicitly
// identify stale data and must never use it for an assignment or unlink.
func (m *memo[K, T]) previous(key K) (T, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if e := m.items[key]; e != nil && !e.saved.IsZero() {
		return e.value, true
	}
	var zero T
	return zero, false
}

func (m *memo[K, T]) invalidate() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, e := range m.items {
		e.valid = false
		e.reading = nil
	}
}

type seriesQuery struct {
	id           int
	missing, all bool
}
type fileInventory struct {
	folders SeriesFolderMap
	files   []shokoFile
	byID    map[int]int
	byPath  map[string][]int
	pages   *memo[int, []shokoFile] // detail pages live only as long as this light inventory
}
type cache struct {
	catalog        memo[int, []SeriesSummary]
	files          memo[int, fileInventory]
	episodes       memo[int, map[int]localEpisode]
	details        memo[int, *ShokoSeries]
	seriesEpisodes memo[seriesQuery, []ShokoEpisode]
	extras         memo[int, SeriesExtras]
	gaps           memo[int, []Gap]
}

func (c *Client) Invalidate() {
	c.cache.catalog.invalidate()
	c.cache.files.invalidate()
	c.cache.episodes.invalidate()
	c.invalidateSeries()
}
func (c *Client) invalidateSeries() {
	c.cache.details.invalidate()
	c.cache.seriesEpisodes.invalidate()
	c.cache.extras.invalidate()
	c.cache.gaps.invalidate()
}

type Progress func(stage string, done, total int)
type readOptions struct {
	ctx      context.Context
	refresh  bool
	progress Progress
	series   int
}

func (o readOptions) update(stage string, done, total int) {
	if o.progress != nil {
		o.progress(stage, done, total)
	}
}

// Sync only reads metadata. It never submits an import or changes Shoko.
func (c *Client) Sync(ctx context.Context, progress Progress) (string, error) {
	opts := readOptions{ctx: ctx, refresh: true, progress: progress}
	opts.update("Reading series", 0, 0)
	series, err := c.catalog(opts)
	if err != nil {
		return "", err
	}
	opts.update("Reading release details", 0, 0)
	files, err := c.inventory(opts, true)
	if err != nil {
		return "", err
	}
	opts.update("Verifying episodes", 0, 0)
	episodes, err := c.episodeIndex(opts, true)
	if err != nil {
		return "", err
	}
	c.invalidateSeries()
	return fmt.Sprintf("%d series, %d files and %d episodes", len(series), len(files.files), len(episodes)), nil
}
