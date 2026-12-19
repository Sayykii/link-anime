package shoko

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
)

func (c *Client) request(method, path string, body, out any) error {
	return c.requestContext(context.Background(), method, path, body, out)
}

var unsupported = errors.New("optional Shoko fields unavailable")

func (c *Client) requestContext(ctx context.Context, method, path string, body, out any) error {
	resp, err := c.doContext(ctx, method, path, body)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("Shoko connection failed, check the server address")
	}
	defer resp.Body.Close()
	if resp.StatusCode == 401 || resp.StatusCode == 403 {
		return fmt.Errorf("Shoko denied access, check the key and admin permissions")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if resp.StatusCode == 400 || resp.StatusCode == 422 {
			return fmt.Errorf("Shoko returned %d for %s: %w", resp.StatusCode, resp.Request.URL.Path, unsupported)
		}
		return fmt.Errorf("Shoko returned %d for %s", resp.StatusCode, resp.Request.URL.Path)
	}
	if out != nil {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			return fmt.Errorf("invalid Shoko response: %w", err)
		}
	}
	return nil
}

// Distinguish an empty list from a missing response field before it
// can replace a valid cache entry. A changing total across pages means
// the list cannot be used as evidence for a release decision.
func readPage[T any](c *Client, ctx context.Context, path string) (listResult[T], error) {
	var v struct {
		Total *int
		List  []T
	}
	if err := c.requestContext(ctx, http.MethodGet, path, nil, &v); err != nil {
		return listResult[T]{}, err
	}
	if v.Total == nil || v.List == nil || *v.Total < len(v.List) {
		return listResult[T]{}, errors.New("invalid Shoko list response")
	}
	return listResult[T]{Total: *v.Total, List: v.List}, nil
}

type ImportState struct {
	State     string   `json:"state"`
	Progress  *float64 `json:"progress"`
	LastRunAt *string  `json:"lastRunAt"`
}

func (c *Client) ImportStatus() (ImportState, error) {
	var state ImportState
	id, err := c.importActionID()
	if err != nil {
		return state, err
	}
	err = c.request(http.MethodGet, scheduledActions+"/"+id, nil, &state)
	if err == nil && state.State == "" {
		err = fmt.Errorf("Shoko did not report an import state")
	}
	return state, err
}

type Gap struct {
	Placements []SeasonEpisode `json:"placements,omitempty"`
	ID         int             `json:"id"`
	Series     int             `json:"series"`
	Title      string          `json:"title"`
	Number     int             `json:"number"`
	Date       *string         `json:"date"`
}

// Shoko distinguishes aired missing episodes from unaired ones. Ask for
// each subset once across the library, then classify actual dates in the UI.
func (c *Client) Gaps() ([]Gap, error) {
	return c.GapsContext(context.Background(), false)
}
func (c *Client) GapsContext(ctx context.Context, refresh bool) ([]Gap, error) {
	return c.cache.gaps.get(ctx, 0, refresh, false, func(bool) ([]Gap, error) { return c.readGaps(ctx) })
}
func (c *Client) readGaps(ctx context.Context) ([]Gap, error) {
	gaps := []Gap{}
	seen := map[int]bool{}
	for _, filters := range []string{"includeMissing=Only&includeUnaired=True", "includeMissing=True&includeUnaired=Only"} {
		read := 0
		for page := 1; ; page++ {
			path := fmt.Sprintf("/api/v3/Episode?type=Episode&includeDataFrom=AniDB,TMDB&%s&pageSize=500&page=%d", filters, page)
			data, err := readPage[ShokoEpisode](c, ctx, path)
			if err != nil {
				return nil, err
			}
			for _, e := range data.List {
				if e.IsHidden || e.Size > 0 || e.AniDB == nil || seen[e.IDs.ID] {
					continue
				}
				seen[e.IDs.ID] = true
				title := e.Name
				if title == "" {
					title = e.AniDB.Title
				}
				gap := Gap{ID: e.IDs.ID, Series: e.IDs.ParentSeries, Title: title, Number: e.AniDB.Number, Date: e.AniDB.AirDate}
				if e.TMDB != nil {
					gap.Placements = e.TMDB.Episodes
				}
				gaps = append(gaps, gap)
			}
			read += len(data.List)
			if read >= data.Total {
				break
			}
			if len(data.List) == 0 {
				return nil, fmt.Errorf("incomplete Shoko episode list")
			}
		}
	}
	return gaps, nil
}
