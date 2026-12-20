package qbit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"link-anime/internal/models"
)

// Client is a qBittorrent Web API client.
type Client struct {
	baseURL  string
	username string
	password string
	client   *http.Client
	addMu    sync.Mutex
	recent   map[string]time.Time
	mu       sync.Mutex
	loggedIn bool
}

// New creates a new qBittorrent client.
func New(baseURL, username, password string) *Client {
	jar, _ := cookiejar.New(nil)
	return &Client{
		recent:   make(map[string]time.Time),
		baseURL:  strings.TrimRight(baseURL, "/"),
		username: username,
		password: password,
		client: &http.Client{
			Timeout: 15 * time.Second,
			Jar:     jar,
		},
	}
}

// Login authenticates with qBittorrent.
func (c *Client) Login() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.loginLocked(context.Background())
}

func (c *Client) loginLocked(ctx context.Context) error {
	c.loggedIn = false
	data := url.Values{
		"username": {c.username},
		"password": {c.password},
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/v2/auth/login", strings.NewReader(data.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := c.client.Do(req)
	if err != nil {
		return fmt.Errorf("qbit login request: %w", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	// qBittorrent <5.2 returns 200 "Ok."/"Fails."; 5.2+ returns 204 on success, 401 on bad creds
	ok := resp.StatusCode == 204 || (resp.StatusCode == 200 && string(body) == "Ok.")
	if !ok {
		return fmt.Errorf("qbit login failed: %s (status %d)", string(body), resp.StatusCode)
	}

	c.loggedIn = true
	return nil
}

// ensureLoggedIn logs in if not already authenticated.
func (c *Client) ensureLoggedIn() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.loggedIn {
		return c.loginLocked(context.Background())
	}
	return nil
}

// Probe checks authenticated API access without downloading the torrent list.
func (c *Client) Probe(ctx context.Context) error {
	for attempt := 0; attempt < 2; attempt++ {
		c.mu.Lock()
		if err := ctx.Err(); err != nil {
			c.mu.Unlock()
			return err
		}
		if !c.loggedIn || attempt != 0 {
			if err := c.loginLocked(ctx); err != nil {
				c.mu.Unlock()
				return err
			}
		}
		c.mu.Unlock()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/api/v2/torrents/info?limit=1", nil)
		if err != nil {
			return err
		}
		resp, err := c.client.Do(req)
		if err != nil {
			return err
		}
		var data []json.RawMessage
		if resp.StatusCode == http.StatusOK {
			err = json.NewDecoder(resp.Body).Decode(&data)
		}
		resp.Body.Close()
		if err == nil && data != nil {
			return nil
		}
		if resp.StatusCode != http.StatusForbidden {
			break
		}
	}
	return errors.New("qBittorrent did not return a transfer list")
}

// ListTorrents returns torrents, optionally filtered by category.
func (c *Client) ListTorrents(category string) ([]models.TorrentStatus, error) {
	return c.listTorrents(category, "", true)
}

// FindTorrents uses qBittorrent's batch filter across all categories. Older
// servers may return extra rows, so also restrict results on our side.
func (c *Client) FindTorrents(hashes []string) ([]models.TorrentStatus, error) {
	if len(hashes) == 0 {
		return nil, nil
	}
	wanted := make(map[string]bool, len(hashes))
	keys := make([]string, 0, len(hashes))
	for _, hash := range hashes {
		if !ValidHash(hash) {
			return nil, fmt.Errorf("invalid torrent identifier")
		}
		hash = strings.ToLower(hash)
		if !wanted[hash] {
			wanted[hash] = true
			keys = append(keys, hash)
		}
	}
	list, err := c.listTorrents("", strings.Join(keys, "|"), true)
	if err != nil {
		return nil, err
	}
	matches := list[:0]
	for _, t := range list {
		t.Hash = strings.ToLower(t.Hash)
		if wanted[t.Hash] {
			matches = append(matches, t)
		}
	}
	return matches, nil
}

func (c *Client) listTorrents(category, hashes string, retry bool) ([]models.TorrentStatus, error) {
	if err := c.ensureLoggedIn(); err != nil {
		return nil, err
	}

	params := url.Values{}
	if category != "" {
		params.Set("category", category)
	}
	if hashes != "" {
		params.Set("hashes", hashes)
	}
	params.Set("sort", "added_on")
	params.Set("reverse", "true")

	resp, err := c.client.Get(c.baseURL + "/api/v2/torrents/info?" + params.Encode())
	if err != nil {
		return nil, fmt.Errorf("qbit list: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == 403 && retry {
		if err := c.Login(); err != nil {
			return nil, err
		}
		return c.listTorrents(category, hashes, false)
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("qBittorrent returned status %d", resp.StatusCode)
	}
	var raw []struct {
		ContentPath string  `json:"content_path"`
		Category    string  `json:"category"`
		Tags        string  `json:"tags"`
		Name        string  `json:"name"`
		Hash        string  `json:"hash"`
		State       string  `json:"state"`
		Progress    float64 `json:"progress"`
		DLSpeed     int64   `json:"dlspeed"`
		ULSpeed     int64   `json:"upspeed"`
		Size        int64   `json:"size"`
		ETA         int     `json:"eta"`
		Ratio       float64 `json:"ratio"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return nil, fmt.Errorf("qbit decode: %w", err)
	}

	torrents := make([]models.TorrentStatus, len(raw))
	for i, t := range raw {
		torrents[i] = models.TorrentStatus{
			ContentPath: t.ContentPath, Category: t.Category, Tags: t.Tags,
			Name:     t.Name,
			Hash:     t.Hash,
			State:    t.State,
			Progress: t.Progress,
			DLSpeed:  t.DLSpeed,
			ULSpeed:  t.ULSpeed,
			Size:     t.Size,
			ETA:      t.ETA,
			Ratio:    t.Ratio,
		}
	}

	return torrents, nil
}

var hashPattern = regexp.MustCompile(`(?i)^(?:[a-f0-9]{40}|[a-f0-9]{64})$`)
var ErrDuplicate = errors.New("already in qBittorrent")
var ErrAddUnknown = errors.New("could not confirm whether qBittorrent accepted the download")
var errUnsupported = errors.New("unsupported qBittorrent method")

func ValidHash(hash string) bool { return hashPattern.MatchString(hash) }

func MagnetHash(link string) string {
	u, err := url.Parse(link)
	if err == nil && u.Scheme == "magnet" {
		for _, xt := range u.Query()["xt"] {
			hash, ok := strings.CutPrefix(strings.ToLower(xt), "urn:btih:")
			if ok && ValidHash(hash) {
				return hash
			}
		}
	}
	return ""
}

func (c *Client) post(method string, data url.Values) ([]byte, error) {
	if err := c.ensureLoggedIn(); err != nil {
		return nil, err
	}
	for attempt := 0; attempt < 2; attempt++ {
		resp, err := c.client.PostForm(c.baseURL+"/api/v2/torrents/"+method, data)
		if err != nil {
			if method == "add" {
				return nil, ErrAddUnknown
			}
			return nil, fmt.Errorf("qBittorrent %s request failed: %w", method, err)
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, 65536))
		resp.Body.Close()
		if method == "add" && (err != nil || resp.StatusCode >= 500) {
			return nil, ErrAddUnknown
		}
		if err != nil {
			return nil, err
		}
		if resp.StatusCode == 403 && attempt == 0 {
			if err := c.Login(); err != nil {
				return nil, err
			}
			continue
		}
		if resp.StatusCode == 404 || resp.StatusCode == 405 {
			return nil, errUnsupported
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return nil, fmt.Errorf("qBittorrent %s returned status %d", method, resp.StatusCode)
		}
		if strings.EqualFold(strings.TrimSpace(string(body)), "Fails.") {
			return nil, fmt.Errorf("qBittorrent rejected %s", method)
		}
		return body, nil
	}
	return nil, fmt.Errorf("qBittorrent authentication failed")
}

// Serialize duplicate checks with submissions, including manual adds and RSS.
func (c *Client) Add(link, category, savePath, hash, tag string) (string, error) {
	c.addMu.Lock()
	defer c.addMu.Unlock()
	magnet := MagnetHash(link)
	hash = strings.ToLower(hash)
	if hash == "" {
		hash = magnet
	} else if magnet != "" && hash != magnet {
		return "", fmt.Errorf("torrent identifier does not match the magnet")
	}
	// qBittorrent may accept a torrent asynchronously. Cover the gap before
	// it appears in the live list, including two rapid submissions on mobile.
	now := time.Now()
	for id, until := range c.recent {
		if !now.Before(until) {
			delete(c.recent, id)
		}
	}
	if _, ok := c.recent[hash]; ok {
		return hash, ErrDuplicate
	}
	if hash != "" {
		if !ValidHash(hash) {
			return "", fmt.Errorf("invalid torrent identifier")
		}
		all, err := c.FindTorrents([]string{hash})
		if err != nil {
			return "", err
		}
		if len(all) > 0 {
			return hash, ErrDuplicate
		}
	}
	data := url.Values{"urls": {link}}
	if category != "" {
		data.Set("category", category)
	}
	if savePath != "" {
		data.Set("savepath", savePath)
	}
	if tag != "" {
		data.Set("tags", tag)
	}
	body, err := c.post("add", data)
	if err != nil {
		if errors.Is(err, ErrAddUnknown) && hash != "" {
			c.recent[hash] = time.Now().Add(90 * time.Second)
		}
		return "", err
	}
	value := strings.TrimSpace(string(body))
	accepted := func(id string) (string, error) {
		if hash != "" {
			c.recent[hash] = time.Now().Add(90 * time.Second)
		}
		if id != "" {
			c.recent[id] = time.Now().Add(90 * time.Second)
		}
		return id, nil
	}
	if value == "" || value == "Ok." {
		return accepted(hash)
	}
	var added struct {
		IDs     []string `json:"added_torrent_ids"`
		Success int      `json:"success_count"`
		Pending int      `json:"pending_count"`
	}
	if json.Unmarshal(body, &added) != nil {
		if hash != "" {
			c.recent[hash] = time.Now().Add(90 * time.Second)
		}
		return "", ErrAddUnknown
	}
	if added.Success+added.Pending == 0 {
		return "", fmt.Errorf("qBittorrent did not accept the download")
	}
	if len(added.IDs) == 1 && ValidHash(added.IDs[0]) {
		return accepted(strings.ToLower(added.IDs[0]))
	}
	return accepted(hash)
}

func (c *Client) Control(hash, action string) error {
	if !ValidHash(hash) {
		return fmt.Errorf("select one torrent")
	}
	var method string
	switch action {
	case "pause":
		method = "stop"
	case "resume":
		method = "start"
	default:
		return fmt.Errorf("invalid torrent action")
	}
	data := url.Values{"hashes": {hash}}
	_, err := c.post(method, data)
	if errors.Is(err, errUnsupported) {
		_, err = c.post(action, data)
	}
	return err
}

func (c *Client) DeleteTorrent(hash string, deleteFiles bool) error {
	if !ValidHash(hash) {
		return fmt.Errorf("select one torrent")
	}
	c.addMu.Lock()
	defer c.addMu.Unlock()
	_, err := c.post("delete", url.Values{"hashes": {hash}, "deleteFiles": {fmt.Sprint(deleteFiles)}})
	if err == nil {
		delete(c.recent, strings.ToLower(hash))
	}
	return err
}

// IsConfigured returns true if qBittorrent URL is set.
func (c *Client) IsConfigured() bool {
	return c.baseURL != ""
}
