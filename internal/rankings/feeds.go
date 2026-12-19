// Package rankings imports public release metadata. No search terms, library
// titles, file paths or transfer identifiers are sent to these services.
package rankings

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"link-anime/internal/qbit"
)

type Tiers struct {
	BD     map[string]int    `json:"bd"`
	Web    map[string]int    `json:"web"`
	Labels map[string]string `json:"labels"`
}

type Pick struct {
	AniList int      `json:"anilist"`
	Nyaa    int      `json:"nyaa,omitempty"`
	Hash    string   `json:"hash"`
	Group   string   `json:"group"`
	Best    bool     `json:"best"`
	Dual    bool     `json:"dual"`
	Tags    []string `json:"tags,omitempty"`
}

type Entry struct {
	Picks      []Pick `json:"picks"`
	Incomplete bool   `json:"incomplete"`
	Unmuxed    bool   `json:"unmuxed"`
}

type feeds struct {
	client          *http.Client
	tiers, sea, ids string
	pause           time.Duration
}

func publicFeeds() feeds {
	return feeds{
		client: &http.Client{Timeout: 20 * time.Second},
		tiers:  "https://raw.githubusercontent.com/TRaSH-Guides/Guides/master/docs/json/sonarr/cf/",
		sea:    "https://seadex.moe/api/collections/entries/records",
		ids:    "https://raw.githubusercontent.com/Fribb/anime-lists/master/anime-list-mini.json",
		pause:  350 * time.Millisecond,
	}
}

func (f feeds) get(ctx context.Context, address string, limit int64, dest any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "link-anime/1.0 (+https://github.com/Sayykii/link-anime)")
	resp, err := f.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("provider returned HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return err
	}
	if int64(len(data)) > limit {
		return fmt.Errorf("metadata exceeds size limit")
	}
	return json.Unmarshal(data, dest)
}

// Use only literal group names in the appropriate tier. A Sonarr expression
// is not executable matching logic in link-anime.
func (f feeds) trash(ctx context.Context) (Tiers, error) {
	tiers := Tiers{BD: map[string]int{}, Web: map[string]int{}, Labels: map[string]string{}}
	for _, list := range []struct {
		name   string
		count  int
		groups map[string]int
	}{{"BD", 8, tiers.BD}, {"Web", 6, tiers.Web}} {
		for i := 1; i <= list.count; i++ {
			var file struct {
				Name           string
				Specifications []struct {
					Name, Implementation string
					Negate               bool
				}
			}
			address := fmt.Sprintf("%sanime-%s-tier-%02d.json", f.tiers, strings.ToLower(list.name), i)
			if err := f.get(ctx, address, 512<<10, &file); err != nil {
				return Tiers{}, err
			}
			if file.Name != fmt.Sprintf("Anime %s Tier %02d", list.name, i) {
				return Tiers{}, fmt.Errorf("unexpected tier name")
			}
			n := len(list.groups)
			for _, spec := range file.Specifications {
				if spec.Negate || spec.Implementation != "ReleaseTitleSpecification" && spec.Implementation != "ReleaseGroupSpecification" {
					continue
				}
				group := strings.ToLower(strings.TrimSpace(spec.Name))
				if group == "" || len(group) > 128 {
					continue
				}
				if old := list.groups[group]; old != 0 && old != i {
					return Tiers{}, fmt.Errorf("conflicting group tier")
				}
				list.groups[group] = i
				tiers.Labels[group] = strings.TrimSpace(spec.Name)
			}
			if len(list.groups) == n {
				return Tiers{}, fmt.Errorf("empty tier")
			}
		}
	}
	return tiers, nil
}

type seaPage struct {
	Page, TotalPages, TotalItems int
	Items                        []struct {
		ALID            int
		Incomplete      bool
		TheoreticalBest string
		Expand          struct {
			Trs []struct {
				Tracker, ReleaseGroup, InfoHash, URL string
				IsBest                               *bool
				DualAudio                            bool
				Tags                                 []string
			}
		}
	}
}

// Keep only a public listing number. Never publish a tracker URL from
// provider metadata directly to the browser or retain its query string.
func listingID(address string) int {
	const prefix = "https://nyaa.si/view/"
	path, ok := strings.CutPrefix(address, prefix)
	if !ok {
		return 0
	}
	path, _, _ = strings.Cut(path, "?")
	n, err := strconv.Atoi(path)
	if err != nil || n <= 0 {
		return 0
	}
	return n
}

// Fetch small, stable pages of public metadata. The order and totals must
// remain consistent across pages before a previous snapshot can be replaced.
func (f feeds) seadex(ctx context.Context) (map[int]Entry, error) {
	entries := map[int]Entry{}
	query := url.Values{
		"sort": {"alID"}, "perPage": {"500"}, "expand": {"trs"},
		"fields": {"alID,incomplete,theoreticalBest,expand.trs.tracker,expand.trs.infoHash,expand.trs.isBest,expand.trs.releaseGroup,expand.trs.dualAudio,expand.trs.tags,expand.trs.url"},
	}
	pages, total, previous, public := 0, 0, 0, 0
	for page := 1; ; page++ {
		if page > 1 && f.pause > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(f.pause):
			}
		}
		query.Set("page", strconv.Itoa(page))
		var data seaPage
		if err := f.get(ctx, f.sea+"?"+query.Encode(), 4<<20, &data); err != nil {
			return nil, err
		}
		if page == 1 {
			pages, total = data.TotalPages, data.TotalItems
		}
		if data.Page != page || pages < 1 || pages > 100 || data.TotalPages != pages || data.TotalItems != total || len(data.Items) == 0 {
			return nil, fmt.Errorf("incomplete or changing SeaDex index")
		}
		for _, item := range data.Items {
			if item.ALID <= previous {
				return nil, fmt.Errorf("overlapping or invalid SeaDex rows")
			}
			previous = item.ALID
			entry := Entry{Incomplete: item.Incomplete, Unmuxed: strings.TrimSpace(item.TheoreticalBest) != "", Picks: []Pick{}}
			for _, tr := range item.Expand.Trs {
				hash := strings.ToLower(strings.TrimSpace(tr.InfoHash))
				if !strings.EqualFold(tr.Tracker, "Nyaa") || !qbit.ValidHash(hash) || tr.IsBest == nil || strings.TrimSpace(tr.ReleaseGroup) == "" {
					continue
				}
				entry.Picks = append(entry.Picks, Pick{AniList: item.ALID, Nyaa: listingID(tr.URL), Hash: hash, Group: tr.ReleaseGroup, Best: *tr.IsBest, Dual: tr.DualAudio, Tags: tr.Tags})
				public++
			}
			entries[item.ALID] = entry
		}
		if page == pages {
			break
		}
	}
	if len(entries) != total || public == 0 {
		return nil, fmt.Errorf("incomplete SeaDex results")
	}
	return entries, nil
}

func (f feeds) mapping(ctx context.Context) (map[int]int, error) {
	var rows []struct {
		AniDB   int `json:"anidb_id"`
		AniList int `json:"anilist_id"`
	}
	if err := f.get(ctx, f.ids, 32<<20, &rows); err != nil {
		return nil, err
	}
	ids := map[int]int{}
	for _, row := range rows {
		if row.AniDB <= 0 || row.AniList <= 0 {
			continue
		}
		if old, ok := ids[row.AniDB]; ok && row.AniList != old {
			ids[row.AniDB] = 0
		} else {
			ids[row.AniDB] = row.AniList
		}
	}
	if len(ids) == 0 {
		return nil, fmt.Errorf("empty AniDB mapping")
	}
	return ids, nil
}
