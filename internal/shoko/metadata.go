package shoko

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"slices"
)

// GetSeries returns a paginated list of series from Shoko.
func (c *Client) GetSeries(page, pageSize int) ([]ShokoSeries, int, error) {
	return c.getSeries(context.Background(), page, pageSize)
}
func (c *Client) getSeries(ctx context.Context, page, pageSize int) ([]ShokoSeries, int, error) {
	if !c.IsConfigured() {
		return nil, 0, fmt.Errorf("shoko not configured")
	}

	path := fmt.Sprintf("/api/v3/Series?page=%d&pageSize=%d&includeDataFrom=AniDB", page, pageSize)
	result, err := readPage[ShokoSeries](c, ctx, path)
	return result.List, result.Total, err
}

// SearchSeries searches for series by name.
func (c *Client) SearchSeries(query string) ([]ShokoSeries, error) {
	if !c.IsConfigured() {
		return nil, fmt.Errorf("shoko not configured")
	}

	// Shoko 6 removed `includeDataFrom` from the series search endpoint; the
	// results are still full Series models (plus match metadata).
	path := fmt.Sprintf("/api/v3/Series/Search?query=%s&limit=20", url.QueryEscape(query))
	resp, err := c.doRequest("GET", path, nil)
	if err != nil {
		return nil, fmt.Errorf("shoko search series: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("shoko search failed (status %d): %s", resp.StatusCode, string(body))
	}

	var results []ShokoSeries
	if err := json.NewDecoder(resp.Body).Decode(&results); err != nil {
		return nil, fmt.Errorf("shoko decode search: %w", err)
	}

	return results, nil
}

// GetSeriesDetails returns detailed info for a single series.
func (c *Client) GetSeriesDetails(id int) (*ShokoSeries, error) {
	return c.DetailsContext(context.Background(), id, false)
}
func (c *Client) PreviousDetails(id int) (*ShokoSeries, bool) { return c.cache.details.previous(id) }
func (c *Client) DetailsContext(ctx context.Context, id int, refresh bool) (*ShokoSeries, error) {
	if !c.IsConfigured() || id < 1 {
		return nil, fmt.Errorf("choose a configured Shoko series")
	}
	series, err := c.cache.details.get(ctx, id, refresh, false, func(bool) (*ShokoSeries, error) {
		var series ShokoSeries
		path := fmt.Sprintf("/api/v3/Series/%d?includeDataFrom=AniDB,TMDB", id)
		if err := c.requestContext(ctx, "GET", path, nil, &series); err != nil {
			return nil, err
		}
		if series.IDs.ID != id {
			return nil, fmt.Errorf("Shoko returned an unexpected series")
		}
		return &series, nil
	})
	// Update this title in the browse index without extending the freshness
	// of other titles or mutating a catalog in use by another request.
	if refresh && err == nil {
		m := &c.cache.catalog
		m.mu.Lock()
		if e := m.items[0]; e != nil && e.valid {
			if i := slices.IndexFunc(e.value, func(s SeriesSummary) bool { return s.ID == id }); i >= 0 {
				e.value = slices.Clone(e.value)
				e.value[i] = summarize(series)
			}
		}
		m.mu.Unlock()
	}
	return series, err
}

// GetSeriesEpisodes keeps the regular-only behavior of older API clients.
func (c *Client) GetSeriesEpisodes(seriesID int, includeMissing bool) ([]ShokoEpisode, error) {
	return c.SeriesEpisodes(seriesID, includeMissing, false)
}

func (c *Client) SeriesEpisodes(id int, missing, allTypes bool) ([]ShokoEpisode, error) {
	return c.SeriesEpisodesContext(context.Background(), id, missing, allTypes, false)
}
func (c *Client) PreviousSeriesEpisodes(id int, missing, allTypes bool) ([]ShokoEpisode, bool) {
	return c.cache.seriesEpisodes.previous(seriesQuery{id, missing, allTypes})
}
func (c *Client) SeriesEpisodesContext(ctx context.Context, id int, missing, allTypes, refresh bool) ([]ShokoEpisode, error) {
	if !c.IsConfigured() || id < 1 {
		return nil, fmt.Errorf("choose a configured Shoko series")
	}
	return c.cache.seriesEpisodes.get(ctx, seriesQuery{id, missing, allTypes}, refresh, false, func(bool) ([]ShokoEpisode, error) {
		filters := "&type=Episode"
		if allTypes {
			filters = ""
		}
		episodes := []ShokoEpisode{}
		seen := map[int]bool{}
		total := -1
		for page := 1; ; page++ {
			path := fmt.Sprintf("/api/v3/Series/%d/Episode?pageSize=500&page=%d&includeMissing=%t&includeUnaired=%t&includeDataFrom=AniDB,TMDB%s", id, page, missing, missing, filters)
			data, err := readPage[ShokoEpisode](c, ctx, path)
			if err != nil {
				return nil, err
			}
			if total >= 0 && data.Total != total || len(episodes)+len(data.List) > data.Total {
				return nil, fmt.Errorf("Shoko episode list changed during refresh")
			}
			total = data.Total
			for _, ep := range data.List {
				if ep.IDs.ID <= 0 || seen[ep.IDs.ID] || (ep.IDs.ParentSeries > 0 && ep.IDs.ParentSeries != id) {
					return nil, fmt.Errorf("invalid Shoko series episode list")
				}
				seen[ep.IDs.ID] = true
			}
			episodes = append(episodes, data.List...)
			if len(episodes) >= data.Total {
				return episodes, nil
			}
			if len(data.List) == 0 {
				return nil, fmt.Errorf("incomplete Shoko series episode list")
			}
		}
	})
}

// GetDashboardStats returns collection statistics.
func (c *Client) GetDashboardStats() (*ShokoDashboardStats, error) {
	if !c.IsConfigured() {
		return nil, fmt.Errorf("shoko not configured")
	}

	resp, err := c.doRequest("GET", "/api/v3/Dashboard/Stats", nil)
	if err != nil {
		return nil, fmt.Errorf("shoko dashboard stats: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("shoko dashboard stats failed (status %d): %s", resp.StatusCode, string(body))
	}

	var stats ShokoDashboardStats
	if err := json.NewDecoder(resp.Body).Decode(&stats); err != nil {
		return nil, fmt.Errorf("shoko decode stats: %w", err)
	}

	return &stats, nil
}

// GetRecentlyAddedEpisodes returns recently imported episodes.
func (c *Client) GetRecentlyAddedEpisodes(limit int) ([]ShokoDashboardEpisode, error) {
	if !c.IsConfigured() {
		return nil, fmt.Errorf("shoko not configured")
	}

	path := fmt.Sprintf("/api/v3/Dashboard/RecentlyAddedEpisodes?pageSize=%d&page=1", limit)
	resp, err := c.doRequest("GET", path, nil)
	if err != nil {
		return nil, fmt.Errorf("shoko recently added: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("shoko recently added failed (status %d): %s", resp.StatusCode, string(body))
	}

	// Shoko 6 returns a paginated ListResult here.
	var result listResult[ShokoDashboardEpisode]
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("shoko decode recently added: %w", err)
	}

	return result.List, nil
}

// GetContinueWatching returns series the user is mid-way through.
func (c *Client) GetContinueWatching(limit int) ([]ShokoDashboardEpisode, error) {
	if !c.IsConfigured() {
		return nil, fmt.Errorf("shoko not configured")
	}

	path := fmt.Sprintf("/api/v3/Dashboard/ContinueWatchingEpisodes?pageSize=%d&page=1", limit)
	resp, err := c.doRequest("GET", path, nil)
	if err != nil {
		return nil, fmt.Errorf("shoko continue watching: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("shoko continue watching failed (status %d): %s", resp.StatusCode, string(body))
	}

	// Shoko 6 returns a paginated ListResult here.
	var result listResult[ShokoDashboardEpisode]
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("shoko decode continue watching: %w", err)
	}

	return result.List, nil
}

// GetCalendar returns upcoming airing episodes.
func (c *Client) GetCalendar(days int) ([]ShokoDashboardEpisode, error) {
	if !c.IsConfigured() {
		return nil, fmt.Errorf("shoko not configured")
	}

	path := fmt.Sprintf("/api/v3/Dashboard/AniDBCalendar?numberOfDays=%d&showAll=false", days)
	resp, err := c.doRequest("GET", path, nil)
	if err != nil {
		return nil, fmt.Errorf("shoko calendar: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("shoko calendar failed (status %d): %s", resp.StatusCode, string(body))
	}

	var episodes []ShokoDashboardEpisode
	if err := json.NewDecoder(resp.Body).Decode(&episodes); err != nil {
		return nil, fmt.Errorf("shoko decode calendar: %w", err)
	}

	return episodes, nil
}

// GetImage proxies an image from Shoko by its UID. Returns the response body
// and content type. Shoko 6 serves every image through a single GUID-addressed
// endpoint instead of the old source/type/id route.
func (c *Client) GetImage(uid string) ([]byte, string, error) {
	if !c.IsConfigured() {
		return nil, "", fmt.Errorf("shoko not configured")
	}

	path := fmt.Sprintf("/api/v3/Image/%s", url.PathEscape(uid))
	resp, err := c.doRequest("GET", path, nil)
	if err != nil {
		return nil, "", fmt.Errorf("shoko image: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		return nil, "", fmt.Errorf("shoko image failed (status %d)", resp.StatusCode)
	}

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, "", fmt.Errorf("shoko read image: %w", err)
	}

	contentType := resp.Header.Get("Content-Type")
	if contentType == "" {
		contentType = "image/jpeg"
	}

	return data, contentType, nil
}
