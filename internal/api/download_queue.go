package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"link-anime/internal/qbit"
)

// Confirmed submissions run independently of the browser. Keep a bounded,
// in-memory receipt list, never a durable write job that could replay on boot.
const maxDownloadItems = 100
const maxReceipts = 50

type downloadRequest struct {
	ID     string          `json:"id"`
	Name   string          `json:"name"`
	Series int             `json:"series,omitempty"`
	Items  []downloadInput `json:"items"`
}
type downloadInput struct {
	Title    string `json:"title"`
	InfoHash string `json:"infoHash"`
	Magnet   string `json:"magnet,omitempty"`
	Size     string `json:"size"`
	Number   int    `json:"number"`
	Season   int    `json:"season,omitempty"`
	Episode  int    `json:"episode,omitempty"`
}

type downloadResult struct {
	downloadInput
	Status  string `json:"status"`
	Message string `json:"message,omitempty"`
}
type downloadBatch struct {
	ID      string           `json:"id"`
	Name    string           `json:"name"`
	Series  int              `json:"series,omitempty"`
	Created time.Time        `json:"created"`
	Updated time.Time        `json:"updated"`
	Attempt int              `json:"attempt"`
	Running bool             `json:"running"`
	Items   []downloadResult `json:"items"`

	request    downloadRequest
	connection downloadConnection
}

type downloadQueue struct {
	mu             sync.Mutex
	wg             sync.WaitGroup
	batches        []*downloadBatch
	active, closed bool
}

var receiptID = regexp.MustCompile("^[0-9a-f]{32}$")
var nyaaDownload = regexp.MustCompile(`^https://nyaa\.si/download/[1-9][0-9]*\.torrent$`)

func validDownloadLink(link, hash string) bool {
	if len(link) > 4096 || strings.ContainsAny(link, "\r\n\x00") {
		return false
	}
	if nyaaDownload.MatchString(link) {
		return true
	}
	u, err := url.Parse(link)
	return err == nil && u.Scheme == "magnet" && len(u.Query()["xt"]) == 1 && qbit.MagnetHash(link) == hash
}

func (r downloadRequest) valid() bool {
	if !receiptID.MatchString(r.ID) || strings.TrimSpace(r.Name) == "" || len(r.Name) > 512 || r.Series < 0 || len(r.Items) == 0 || len(r.Items) > maxDownloadItems {
		return false
	}
	hashes := map[string]bool{}
	links := map[string]bool{}
	positions := map[[2]int]bool{}
	episodes := map[int]bool{}
	for i := range r.Items {
		item := &r.Items[i]
		item.InfoHash = strings.ToLower(item.InfoHash)
		pos := [2]int{item.Season, item.Number}
		if r.Series == 0 && item.Season == 0 {
			pos[0] = 1
		}
		if !qbit.ValidHash(item.InfoHash) || !validDownloadLink(item.Magnet, item.InfoHash) ||
			hashes[item.InfoHash] || links[item.Magnet] || positions[pos] || episodes[item.Episode] ||
			item.Number < 1 || item.Number > 9999 || item.Season < 0 || item.Season > 99 || item.Episode < 0 ||
			(item.Episode > 0) != (r.Series > 0) || strings.TrimSpace(item.Title) == "" || len(item.Title) > 1024 || len(item.Size) > 40 {
			return false
		}
		hashes[item.InfoHash], positions[pos] = true, true
		links[item.Magnet] = true
		if item.Episode > 0 {
			episodes[item.Episode] = true
		}
	}
	return true
}

func readDownloadRequest(w http.ResponseWriter, r *http.Request, target any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 640<<10))
	dec.DisallowUnknownFields()
	return dec.Decode(target) == nil && dec.Decode(new(any)) == io.EOF
}

func (b *downloadBatch) snapshot() downloadBatch {
	copy := *b
	copy.Items = slices.Clone(b.Items)
	copy.request = downloadRequest{}
	copy.connection = downloadConnection{}
	return copy
}

func (s *Server) handleDownloadQueue(w http.ResponseWriter, _ *http.Request) {
	q := &s.downloads
	q.mu.Lock()
	list := make([]downloadBatch, 0, len(q.batches))
	for i := len(q.batches) - 1; i >= 0; i-- {
		list = append(list, q.batches[i].snapshot())
	}
	q.mu.Unlock()
	jsonOK(w, list)
}

func (s *Server) handleQueueDownloads(w http.ResponseWriter, r *http.Request) {
	var req downloadRequest
	if !readDownloadRequest(w, r, &req) || !req.valid() {
		jsonError(w, "Choose 1–100 different episodes with valid download links.", 400)
		return
	}
	s.scheduleDownloads(w, req, 0)
}

func (s *Server) handleRetryDownloads(w http.ResponseWriter, r *http.Request) {
	var retry struct {
		ID      string
		Attempt int
	}
	if !readDownloadRequest(w, r, &retry) || !receiptID.MatchString(retry.ID) || retry.Attempt < 1 {
		jsonError(w, "Choose a previous download attempt.", 400)
		return
	}
	s.scheduleDownloads(w, downloadRequest{ID: retry.ID}, retry.Attempt)
}

func (s *Server) scheduleDownloads(w http.ResponseWriter, req downloadRequest, attempt int) {
	connection := s.downloadConnection()
	if connection.client == nil || !connection.client.IsConfigured() {
		jsonError(w, "Configure qBittorrent first.", 400)
		return
	}
	q := &s.downloads
	q.mu.Lock()
	batch, msg := q.enqueue(req, attempt, connection)
	if msg != "" {
		q.mu.Unlock()
		jsonError(w, msg, 409)
		return
	}
	result := batch.snapshot()
	if !q.active {
		q.active = true
		q.wg.Add(1)
		go s.sendDownloads()
	}
	q.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	jsonOK(w, result)
}

// A repeat of the same confirmation returns its receipt. A retry explicitly
// names the attempt the user saw, so two taps cannot replay a second failure.
func (q *downloadQueue) enqueue(req downloadRequest, attempt int, connection downloadConnection) (*downloadBatch, string) {
	if q.closed {
		return nil, "Server is stopping."
	}
	for _, b := range q.batches {
		if b.ID != req.ID {
			continue
		}
		if attempt == 0 {
			if b.Series != req.Series || b.Name != req.Name || !slices.Equal(b.request.Items, req.Items) {
				return nil, "This confirmation was already used."
			}
			return b, ""
		}
		if b.Running || attempt != b.Attempt {
			return nil, "This batch has changed. Check its current progress."
		}
		for i, item := range b.Items {
			if item.Status == "failed" {
				b.Items[i].Status, b.Items[i].Message = "queued", ""
				b.Running = true
			}
		}
		if !b.Running {
			return nil, "There are no failed downloads to retry."
		}
		b.Attempt++
		b.connection = connection
		return b, ""
	}
	if attempt != 0 {
		return nil, "This receipt has expired. Check your transfers before searching again."
	}
	if len(q.batches) >= maxReceipts {
		idx := slices.IndexFunc(q.batches, func(b *downloadBatch) bool { return !b.Running })
		if idx < 0 {
			return nil, "The queue is full. Wait for a download batch to finish."
		}
		q.batches = slices.Delete(q.batches, idx, idx+1)
	}
	now := time.Now()
	b := &downloadBatch{ID: req.ID, Series: req.Series, Name: req.Name, Created: now, Updated: now, Running: true, Attempt: 1, request: req, connection: connection}
	for _, item := range req.Items {
		item.Magnet = "" // Links stay in the private request, never in receipts.
		b.Items = append(b.Items, downloadResult{downloadInput: item, Status: "queued"})
	}
	q.batches = append(q.batches, b)
	return b, ""
}

func (q *downloadQueue) close() {
	q.mu.Lock()
	q.closed = true
	q.mu.Unlock()
	q.wg.Wait()
}

func (s *Server) sendDownloads() {
	q := &s.downloads
	defer q.wg.Done()
	for {
		q.mu.Lock()
		i := slices.IndexFunc(q.batches, func(b *downloadBatch) bool { return b.Running })
		if i < 0 || q.closed {
			q.active = false
			q.mu.Unlock()
			return
		}
		b := q.batches[i]
		q.mu.Unlock()
		checks := s.checkDownloads(b.request, b.connection)
		for i, item := range b.request.Items {
			q.mu.Lock()
			if q.closed {
				q.mu.Unlock()
				break
			}
			if b.Items[i].Status != "queued" {
				q.mu.Unlock()
				continue
			}
			b.Items[i].Status = "sending"
			recent := q.recent(b, item)
			q.mu.Unlock()
			state, message := s.sendDownload(checks, item, recent)
			q.mu.Lock()
			b.Items[i].Status, b.Items[i].Message = state, message
			b.Updated = time.Now()
			q.mu.Unlock()
		}
		q.mu.Lock()
		b.Running = false
		b.connection = downloadConnection{}
		q.mu.Unlock()
	}
}

// Cover the interval between qBittorrent accepting and listing a transfer,
// including an alternate group chosen on another device.
func (q *downloadQueue) recent(b *downloadBatch, item downloadInput) bool {
	for _, prior := range q.batches {
		if time.Since(prior.Updated) > 90*time.Second {
			continue
		}
		for _, p := range prior.Items {
			if p.Status != "added" && p.Status != "unknown" {
				continue
			}
			if item.InfoHash == p.InfoHash || (b.Series != 0 && b.Series == prior.Series && item.Episode == p.Episode) ||
				(strings.EqualFold(b.Name, prior.Name) && p.Season == item.Season && p.Number == item.Number) {
				return true
			}
		}
	}
	return false
}
