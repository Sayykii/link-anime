package shoko

import (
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
		studiosErr = c.request("GET", fmt.Sprintf("/api/v3/WebUI/Series/%d", id), nil, &overview)
	}()
	go func() {
		defer wg.Done()
		relationsErr = c.request("GET", fmt.Sprintf("/api/v3/Series/%d/AniDB/Related", id), nil, &related)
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
