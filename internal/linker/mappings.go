package linker

import (
	"database/sql"
	"encoding/json"
	"path/filepath"
	"strings"

	"link-anime/internal/database"
	"link-anime/internal/models"
	"link-anime/internal/parser"
)

// Key the choice by the parsed release title and ORIGINAL season. Correcting
// a season should not silently redirect every later season of the show.
type Mapping struct {
	SourceKind   string      `json:"sourceKind"`
	Title        string      `json:"title"`
	SourceSeason int         `json:"sourceSeason"`
	Type         string      `json:"type"`
	Name         string      `json:"name"`
	Season       int         `json:"season"`
	SeasonMap    map[int]int `json:"seasonMap,omitempty"`
}

func remember(tx *sql.Tx, req models.LinkRequest, row models.LinkResult) error {
	parsed := parser.ParseReleaseName(req.Source)
	if parsed.Name == "" {
		return nil
	}
	sourceSeason := -1
	if parsed.Season != nil {
		sourceSeason = *parsed.Season
	}
	kind := "series"
	if filepath.Dir(row.Details[0].Destination) != row.DestDir {
		kind = "pack"
	} else if !parsed.IsEpisode && parsed.Season == nil && filepath.Base(row.Details[0].Source) == req.Source {
		kind = "movie"
	}
	seasons, err := json.Marshal(req.SeasonMap)
	if err != nil {
		return err
	}
	_, err = tx.Exec(`INSERT OR REPLACE INTO release_mappings(title,source_season,source_kind,media_type,name,season,season_map)
		VALUES(?,?,?,?,?,?,?)`, strings.ToLower(parsed.Name), sourceSeason, kind, req.Type, req.Name, req.Season, string(seasons))
	return err
}

func Mappings() ([]Mapping, error) {
	rows, err := database.DB.Query("SELECT title,source_season,source_kind,media_type,name,season,season_map FROM release_mappings ORDER BY title,source_season")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []Mapping{}
	for rows.Next() {
		var m Mapping
		var seasons string
		if err := rows.Scan(&m.Title, &m.SourceSeason, &m.SourceKind, &m.Type, &m.Name, &m.Season, &seasons); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(seasons), &m.SeasonMap); err != nil {
			return nil, err
		}
		result = append(result, m)
	}
	return result, rows.Err()
}

func ForgetMapping(title string, season int, kind string) error {
	_, err := database.DB.Exec("DELETE FROM release_mappings WHERE title=? AND source_season=? AND source_kind=?", strings.ToLower(title), season, kind)
	return err
}
