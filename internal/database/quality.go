package database

import (
	"encoding/json"
	"slices"
	"strings"
)

// Series zero is the user's global default. Shoko IDs only have meaning
// within the server they belong to.
type QualityProfile struct {
	Minimum int      `json:"minimum"`
	Groups  []string `json:"groups"`
	Codecs  []string `json:"codecs"`
	Sources []string `json:"sources"`
	Audio   []string `json:"audio"`
	Dual    bool     `json:"dual"`
}

func (p *QualityProfile) Validate() bool {
	if !slices.Contains([]int{0, 480, 576, 720, 1080, 1440, 2160}, p.Minimum) {
		return false
	}
	for _, list := range []*[]string{&p.Groups, &p.Codecs, &p.Sources, &p.Audio} {
		if len(*list) > 32 {
			return false
		}
		if *list == nil {
			*list = []string{}
		}
		seen := map[string]bool{}
		for i, raw := range *list {
			value := strings.TrimSpace(raw)
			key := strings.ToLower(value)
			if value == "" || len(value) > 96 || strings.ContainsAny(value, ",\r\n\x00") || seen[key] {
				return false
			}
			seen[key] = true
			(*list)[i] = value
		}
	}
	return true
}

func QualityProfiles(server string) (map[int]QualityProfile, error) {
	rows, err := DB.Query("SELECT series_id,profile FROM quality_profiles WHERE server='' OR server=?", server)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[int]QualityProfile{}
	for rows.Next() {
		var series int
		var raw string
		var profile QualityProfile
		if err := rows.Scan(&series, &raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(raw), &profile); err != nil {
			return nil, err
		}
		result[series] = profile
	}
	return result, rows.Err()
}

func SaveQualityProfile(server string, series int, profile *QualityProfile) error {
	if series == 0 {
		server = ""
	}
	if profile == nil {
		_, err := DB.Exec("DELETE FROM quality_profiles WHERE server=? AND series_id=?", server, series)
		return err
	}
	raw, err := json.Marshal(profile)
	if err != nil {
		return err
	}
	_, err = DB.Exec("INSERT OR REPLACE INTO quality_profiles(server,series_id,profile) VALUES(?,?,?)", server, series, string(raw))
	return err
}

type EpisodeKey struct {
	Series  int `json:"series"`
	Episode int `json:"episode"`
}

type ReleaseChoice struct {
	EpisodeKey
	Files []int `json:"files"`
	// nil clears a choice, zero keeps every version, positive IDs mark
	// a preferred version. None of these operations touches media files.
	Keep *int `json:"keep"`
}

func ReleaseChoices(server string) (map[EpisodeKey]ReleaseChoice, error) {
	rows, err := DB.Query("SELECT series_id,episode_id,files,keep_id FROM release_choices WHERE server=?", server)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[EpisodeKey]ReleaseChoice{}
	for rows.Next() {
		var c ReleaseChoice
		var files string
		if err := rows.Scan(&c.Series, &c.Episode, &files, &c.Keep); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(files), &c.Files); err != nil {
			return nil, err
		}
		result[c.EpisodeKey] = c
	}
	return result, rows.Err()
}

func SaveReleaseChoice(server string, choice ReleaseChoice) error {
	if choice.Keep == nil {
		_, err := DB.Exec("DELETE FROM release_choices WHERE server=? AND series_id=? AND episode_id=?", server, choice.Series, choice.Episode)
		return err
	}
	raw, err := json.Marshal(choice.Files)
	if err != nil {
		return err
	}
	_, err = DB.Exec("INSERT OR REPLACE INTO release_choices(server,series_id,episode_id,files,keep_id) VALUES(?,?,?,?,?)", server, choice.Series, choice.Episode, string(raw), *choice.Keep)
	return err
}
