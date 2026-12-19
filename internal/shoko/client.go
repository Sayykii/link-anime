package shoko

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Client is a Shoko Server API client.
type Client struct {
	baseURL  string
	apiKey   string
	client   *http.Client
	actionMu sync.Mutex
	importID string
	cache    cache
}

// New creates a new Shoko client.
func New(baseURL, apiKey string) *Client {
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		apiKey:  apiKey,
		client:  &http.Client{Timeout: 15 * time.Second},
	}
}

// ForVerification shares the HTTP connection pool but starts with no
// cached results or in-flight reads. A manual decision must be checked
// against evidence requested after the user submitted it.
func (c *Client) ForVerification() *Client {
	return &Client{baseURL: c.baseURL, apiKey: c.apiKey, client: c.client}
}

func (c *Client) ServerURL() string { return c.baseURL }

// IsConfigured returns true if the Shoko URL is set.
func (c *Client) IsConfigured() bool {
	return c.baseURL != ""
}

// doRequest executes an authenticated HTTP request.
func (c *Client) doRequest(method, path string, body interface{}) (*http.Response, error) {
	return c.doContext(context.Background(), method, path, body)
}
func (c *Client) doContext(ctx context.Context, method, path string, body any) (*http.Response, error) {
	var reqBody io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reqBody = bytes.NewReader(data)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reqBody)
	if err != nil {
		return nil, err
	}

	req.Header.Set("Content-Type", "application/json")
	if c.apiKey != "" {
		req.Header.Set("apikey", c.apiKey)
	}

	return c.client.Do(req)
}

const scheduledActions = "/api/v3/Action/Scheduled"

// Shoko 6 exposes Import New Files as a scheduled action. Cache only a
// successful lookup, so a temporary outage doesn't disable later imports.
func (c *Client) importActionID() (string, error) {
	c.actionMu.Lock()
	defer c.actionMu.Unlock()
	if c.importID != "" {
		return c.importID, nil
	}
	resp, err := c.doRequest(http.MethodGet, scheduledActions, nil)
	if err != nil {
		return "", fmt.Errorf("list Shoko scheduled actions: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusForbidden {
		return "", fmt.Errorf("Shoko imports require an admin API key")
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("Shoko scheduled actions returned status %d", resp.StatusCode)
	}
	var actions []struct{ Name, ID string }
	if err := json.NewDecoder(resp.Body).Decode(&actions); err != nil {
		return "", fmt.Errorf("decode scheduled actions: %w", err)
	}
	for _, action := range actions {
		if action.Name == "Import New Files" {
			id, err := uuid.Parse(action.ID)
			if err != nil || id == uuid.Nil {
				return "", fmt.Errorf("invalid Shoko import action ID")
			}
			c.importID = id.String()
			return c.importID, nil
		}
	}
	return "", fmt.Errorf("Shoko did not list the Import New Files action")
}

// ImportNewFiles queues a scan for new files without running a full import.
func (c *Client) ImportNewFiles() error {
	if !c.IsConfigured() {
		return fmt.Errorf("shoko not configured")
	}
	id, err := c.importActionID()
	if err != nil {
		return err
	}
	resp, err := c.doRequest(http.MethodPost, scheduledActions+"/"+id, nil)
	if err != nil {
		return fmt.Errorf("queue Shoko import: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return fmt.Errorf("Shoko import failed (status %d): %s", resp.StatusCode, body)
	}
	c.Invalidate()
	return nil
}

// ScanManagedFolder triggers a full scan of a specific managed folder in Shoko.
// This checks ALL files — prefer ImportNewFiles() for post-link scanning.
func (c *Client) ScanManagedFolder(folderID int) error {
	if !c.IsConfigured() {
		return fmt.Errorf("shoko not configured")
	}

	resp, err := c.doRequest("GET", fmt.Sprintf("/api/v3/ManagedFolder/%d/Scan", folderID), nil)
	if err != nil {
		return fmt.Errorf("shoko scan: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("shoko scan failed (status %d): %s", resp.StatusCode, string(body))
	}

	c.Invalidate()
	return nil
}

// ScanAllManagedFolders triggers a full scan of all managed folders.
func (c *Client) ScanAllManagedFolders() error {
	if !c.IsConfigured() {
		return fmt.Errorf("shoko not configured")
	}

	folders, err := c.GetManagedFolders()
	if err != nil {
		return err
	}

	for _, f := range folders {
		if err := c.ScanManagedFolder(f.ID); err != nil {
			return fmt.Errorf("scan folder %d (%s): %w", f.ID, f.Name, err)
		}
	}

	return nil
}

// ManagedFolder represents a Shoko managed folder (formerly "import folder").
type ManagedFolder struct {
	ID               int    `json:"ID"`
	Name             string `json:"Name"`
	Path             string `json:"Path"`
	WatchForNewFiles bool   `json:"WatchForNewFiles"`
}

// GetManagedFolders returns the list of managed folders.
func (c *Client) GetManagedFolders() ([]ManagedFolder, error) {
	if !c.IsConfigured() {
		return nil, fmt.Errorf("shoko not configured")
	}

	resp, err := c.doRequest("GET", "/api/v3/ManagedFolder", nil)
	if err != nil {
		return nil, fmt.Errorf("shoko get folders: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == 401 || resp.StatusCode == 403 {
		return nil, fmt.Errorf("Shoko denied access to managed folders. Check the API key")
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Shoko managed folders returned status %d", resp.StatusCode)
	}

	var folders []ManagedFolder
	if err := json.NewDecoder(resp.Body).Decode(&folders); err != nil {
		return nil, fmt.Errorf("shoko decode folders: %w", err)
	}

	return folders, nil
}

// Probe tests current library access without requiring import permissions.
func (c *Client) Probe(ctx context.Context) error {
	_, err := readPage[json.RawMessage](c, ctx, "/api/v3/Series?page=1&pageSize=1")
	return err
}

// TestConnection checks version, library access and import permission without running an import.
func (c *Client) TestConnection() (string, error) {
	if !c.IsConfigured() {
		return "", fmt.Errorf("Shoko not configured")
	}
	if strings.TrimSpace(c.apiKey) == "" {
		return "", fmt.Errorf("enter a Shoko API key")
	}
	resp, err := c.doRequest(http.MethodGet, "/api/v3/Init/Version", nil)
	if err != nil {
		return "", fmt.Errorf("Shoko connection: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("Shoko version check returned status %d", resp.StatusCode)
	}
	var info struct{ Server struct{ Version string } }
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil || info.Server.Version == "" {
		return "", fmt.Errorf("expected a Shoko API v3 version response. Check the server URL")
	}
	version := info.Server.Version
	if _, err := c.GetManagedFolders(); err != nil {
		return version, err
	}
	_, err = c.importActionID()
	return version, err
}
