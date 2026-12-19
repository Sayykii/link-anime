package monitor

import (
	"log"
	"sync"
	"time"

	"link-anime/internal/database"
	"link-anime/internal/models"
	"link-anime/internal/notify"
	"link-anime/internal/qbit"
	"link-anime/internal/rss"
	"link-anime/internal/ws"
)

// DownloadMonitor polls qBittorrent for torrent progress and broadcasts
// updates via WebSocket. It also sends notifications when downloads complete.
type DownloadMonitor struct {
	hub        *ws.Hub
	qbitGetter func() *qbit.Client
	notifier   func() *notify.Notifier
	category   func() string
	interval   time.Duration

	OnSnapshot   func([]models.TorrentStatus)
	OnComplete   func([]models.TorrentStatus)
	Background   sync.Locker
	disconnected bool
	issues       map[string]string

	// Track previous torrent states to detect completions
	prevStates map[string]bool
	mu         sync.Mutex

	stopCh chan struct{}
	done   chan struct{}
}

// NewDownloadMonitor creates a new monitor instance.
// qbitGetter and notifier are functions so they pick up reinitClients() changes.
// category is a function that returns the current qBit category from settings.
func NewDownloadMonitor(
	hub *ws.Hub,
	qbitGetter func() *qbit.Client,
	notifier func() *notify.Notifier,
	category func() string,
	interval time.Duration,
) *DownloadMonitor {
	return &DownloadMonitor{
		hub:        hub,
		qbitGetter: qbitGetter,
		notifier:   notifier,
		category:   category,
		interval:   interval,
		issues:     map[string]string{},
		prevStates: make(map[string]bool),
		stopCh:     make(chan struct{}),
		done:       make(chan struct{}),
	}
}

// Start begins the monitoring loop in a goroutine.
func (m *DownloadMonitor) Start() {
	go m.run()
}

// Stop signals the monitor to shut down and waits for it.
func (m *DownloadMonitor) Stop() {
	close(m.stopCh)
	<-m.done
}

func (m *DownloadMonitor) run() {
	defer close(m.done)
	ticker := time.NewTicker(m.interval)
	defer ticker.Stop()

	// Do an initial poll right away
	m.poll()

	for {
		select {
		case <-m.stopCh:
			return
		case <-ticker.C:
			m.poll()
		}
	}
}

func (m *DownloadMonitor) poll() {
	client := m.qbitGetter()
	if client == nil || !client.IsConfigured() {
		return
	}

	cat := m.category()
	torrents, err := client.ListTorrents(cat)
	if m.Background != nil {
		m.Background.Lock()
		defer m.Background.Unlock()
	}
	// A restore or settings change replaces the client. Discard any
	// response from the previous connection before reconciling matches.
	if m.qbitGetter() != client {
		return
	}
	if err != nil {
		if !m.disconnected {
			database.Record("downloads", "connection", "qBittorrent unavailable", "Check connection and category settings", "/settings", true)
		}
		m.disconnected = true
		log.Printf("[monitor] failed to poll qBit: %v", err)
		m.hub.Broadcast(models.WSMessage{Type: "torrent_error"})
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if m.disconnected {
		database.Record("downloads", "connection", "qBittorrent reconnected", "", "/downloads?tab=torrents", false)
		m.disconnected = false
	}
	var completed []models.TorrentStatus

	for _, t := range torrents {
		wasComplete, tracked := m.prevStates[t.Hash]
		complete := rss.Complete(t)
		if tracked && !wasComplete && complete {
			completed = append(completed, t)
			database.Record("downloads", t.Hash, t.Name, "Download complete", "/downloads?tab=local", false)
		}
		// Checking a completed torrent must not generate another completion.
		m.prevStates[t.Hash] = complete || (wasComplete && t.Progress >= 1)
		switch t.State {
		case "error", "missingFiles", "stalledDL":
			if m.issues[t.Hash] != t.State {
				database.Record("downloads", t.Hash, t.Name, "qBittorrent · "+t.State, "/downloads?tab=torrents", true)
				m.issues[t.Hash] = t.State
			}
		default:
			if m.issues[t.Hash] != "" {
				database.Resolve("downloads", t.Hash)
				delete(m.issues, t.Hash)
			}
		}
	}

	// Clean up old hashes no longer in the torrent list
	currentHashes := make(map[string]bool, len(torrents))
	for _, t := range torrents {
		currentHashes[t.Hash] = true
	}
	for hash := range m.prevStates {
		if !currentHashes[hash] {
			delete(m.prevStates, hash)
			if m.issues[hash] != "" {
				database.Resolve("downloads", hash)
				delete(m.issues, hash)
			}
		}
	}

	if len(completed) > 0 && m.OnComplete != nil {
		m.OnComplete(completed)
	}
	rss.AttachTitles(torrents)
	// Broadcast torrent progress to all WebSocket clients
	m.hub.Broadcast(models.WSMessage{
		Type: "torrent_progress",
		Data: models.TorrentProgress{
			Torrents:  torrents,
			Completed: completed,
		},
	})

	if m.OnSnapshot != nil {
		m.OnSnapshot(torrents)
	}
	// Send notifications for newly completed downloads
	if len(completed) > 0 {
		n := m.notifier()
		for _, t := range completed {
			log.Printf("[monitor] download complete: %s", t.Name)

			// Broadcast a specific completion event
			m.hub.Broadcast(models.WSMessage{
				Type: "download_complete",
				Data: t,
			})

			// Send external notification
			if n != nil {
				n.Send(
					"Download Complete",
					t.Name,
					[]notify.Field{
						{Name: "Size", Value: notify.FormatSize(t.Size)},
					},
					"blue",
				)
			}

		}
	}
}
