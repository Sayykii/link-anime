package shoko

import (
	"context"
	"errors"
	"fmt"
	"sync"
)

// Keep the optional parts of a series page independent of its episodes.
// Neither request changes Shoko or starts a metadata refresh.
type SeriesExtras struct {
	Studios        []string       `json:"studios"`
	SourceMaterial string         `json:"sourceMaterial,omitempty"`
	FirstAirSeason string         `json:"firstAirSeason,omitempty"`
	Related        []RelatedAnime `json:"related"`
	Unavailable    []string       `json:"unavailable,omitempty"`
	WebURL         string         `json:"webUrl,omitempty"`
}

type RelatedAnime struct {
	ID       int
	ShokoID  *int
	Title    string
	Relation string
	Type     string
	Poster   *ShokoImage `json:"Poster,omitempty"`
}

func (c *Client) Extras(id int) SeriesExtras {
	return c.ExtrasContext(context.Background(), id, false)
}
func (c *Client) ExtrasContext(ctx context.Context, id int, refresh bool) SeriesExtras {
	result, err := c.cache.extras.get(ctx, id, refresh, false, func(bool) (SeriesExtras, error) {
		v := c.readExtras(ctx, id)
		if len(v.Unavailable) > 0 {
			return v, errors.New("partial series extras")
		}
		return v, nil
	})
	if err != nil && result.Studios == nil {
		result = SeriesExtras{Studios: []string{}, Related: []RelatedAnime{}, Unavailable: []string{"production details", "related titles"}}
	}
	return result
}
func (c *Client) readExtras(ctx context.Context, id int) SeriesExtras {
	var overview struct {
		Studios        []struct{ Name string }
		SourceMaterial string
		FirstAirSeason string
	}
	var related []RelatedAnime
	var studiosErr, relationsErr error
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		studiosErr = c.requestContext(ctx, "GET", fmt.Sprintf("/api/v3/WebUI/Series/%d", id), nil, &overview)
	}()
	go func() {
		defer wg.Done()
		relationsErr = c.requestContext(ctx, "GET", fmt.Sprintf("/api/v3/Series/%d/AniDB/Related", id), nil, &related)
	}()
	wg.Wait()
	result := SeriesExtras{Studios: []string{}, Related: []RelatedAnime{}}
	if studiosErr != nil {
		result.Unavailable = append(result.Unavailable, "production details")
	} else {
		result.SourceMaterial = overview.SourceMaterial
		result.FirstAirSeason = overview.FirstAirSeason
		for _, studio := range overview.Studios {
			if studio.Name != "" {
				result.Studios = append(result.Studios, studio.Name)
			}
		}
	}
	if relationsErr != nil {
		result.Unavailable = append(result.Unavailable, "related titles")
	} else if related != nil {
		result.Related = related
	}
	return result
}
