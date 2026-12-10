package shoko

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Client is a Shoko Server API client.
type Client struct {
	baseURL string
	apiKey  string
	client  *http.Client
}

// New creates a new Shoko client.
func New(baseURL, apiKey string) *Client {
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		apiKey:  apiKey,
		client:  &http.Client{Timeout: 30 * time.Second},
	}
}

// IsConfigured returns true if the Shoko URL is set.
func (c *Client) IsConfigured() bool {
	return c.baseURL != ""
}

// doRequest executes an authenticated HTTP request.
func (c *Client) doRequest(method, path string, body interface{}) (*http.Response, error) {
	var reqBody io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reqBody = bytes.NewReader(data)
	}

	req, err := http.NewRequest(method, c.baseURL+path, reqBody)
	if err != nil {
		return nil, err
	}

	req.Header.Set("Content-Type", "application/json")
	if c.apiKey != "" {
		req.Header.Set("apikey", c.apiKey)
	}

	return c.client.Do(req)
}

// ImportNewFiles triggers Shoko to import only new/unrecognized files.
// This is much faster than a full scan since it skips files Shoko already knows about.
//
// Shoko 6 replaced the old action endpoints with GUID-addressed actions, but
// keeps this legacy route (GET /api/v3/Action/ImportNewFiles) working.
func (c *Client) ImportNewFiles() error {
	if !c.IsConfigured() {
		return fmt.Errorf("shoko not configured")
	}

	resp, err := c.doRequest("GET", "/api/v3/Action/ImportNewFiles", nil)
	if err != nil {
		return fmt.Errorf("shoko import new files: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("shoko import new files failed (status %d): %s", resp.StatusCode, string(body))
	}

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

	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("shoko get folders failed (status %d): %s", resp.StatusCode, string(body))
	}

	var folders []ManagedFolder
	if err := json.NewDecoder(resp.Body).Decode(&folders); err != nil {
		return nil, fmt.Errorf("shoko decode folders: %w", err)
	}

	return folders, nil
}

// TestConnection checks if the Shoko server is reachable and authenticated.
func (c *Client) TestConnection() error {
	if !c.IsConfigured() {
		return fmt.Errorf("shoko not configured")
	}

	// First check reachability
	resp, err := c.doRequest("GET", "/api/v3/Init/Status", nil)
	if err != nil {
		return fmt.Errorf("shoko connection: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		return fmt.Errorf("shoko returned status %d", resp.StatusCode)
	}

	// Then verify auth works by hitting a protected endpoint
	if c.apiKey != "" {
		resp2, err := c.doRequest("GET", "/api/v3/ManagedFolder", nil)
		if err != nil {
			return fmt.Errorf("shoko auth check: %w", err)
		}
		defer resp2.Body.Close()

		if resp2.StatusCode == 401 || resp2.StatusCode == 403 {
			return fmt.Errorf("shoko auth failed: API key is invalid or expired")
		}
		if resp2.StatusCode >= 400 {
			body, _ := io.ReadAll(resp2.Body)
			return fmt.Errorf("shoko auth check failed (status %d): %s", resp2.StatusCode, string(body))
		}
	}

	return nil
}
