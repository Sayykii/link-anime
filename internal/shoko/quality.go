package shoko

import (
	"fmt"
	"slices"
	"strings"
)

// FileQuality contains only the stream and release properties used by the
// Library. Keep chapters, hashes and provider metadata out of the cache.
type FileQuality struct {
	Width          int      `json:"width,omitempty"`
	Height         int      `json:"height,omitempty"`
	Resolution     string   `json:"resolution,omitempty"`
	Codec          string   `json:"codec,omitempty"`
	BitDepth       int      `json:"bitDepth,omitempty"`
	BitRate        int64    `json:"bitRate,omitempty"`
	VideoRate      bool     `json:"videoRate,omitempty"`
	Audio          []string `json:"audio,omitempty"`
	Subtitles      []string `json:"subtitles,omitempty"`
	UnknownAudio   bool     `json:"unknownAudio,omitempty"`
	AudioTracks    int      `json:"audioTracks,omitempty"`
	SubtitleTracks int      `json:"subtitleTracks,omitempty"`
	Group          string   `json:"group,omitempty"`
	GroupName      string   `json:"groupName,omitempty"`
	Source         string   `json:"source,omitempty"`
	Version        int      `json:"version,omitempty"`
	OriginalName   string   `json:"originalName,omitempty"`
	Corrupted      bool     `json:"corrupted,omitempty"`
	Deprecated     bool     `json:"deprecated,omitempty"`
	Partial        bool     `json:"partial,omitempty"`
}

type languageStream struct {
	Language, LanguageCode string
}

type videoStream struct {
	IsDefault               bool
	Width, Height, BitDepth int
	BitRate                 int64
	Resolution              string
	Codec                   struct{ Name, Simplified, Raw string }
	Format                  struct{ Name string }
}

type indexedFile struct {
	shokoFile
	Resolution                        string
	AudioLanguages, SubtitleLanguages []string
	MediaInfo                         *struct {
		BitRate          int64
		Video            []videoStream
		Audio, Subtitles []languageStream
	}
	Release *struct {
		Source, OriginalFilename  string
		Group                     struct{ Name, ShortName string }
		Version                   int
		IsCorrupted, IsDeprecated bool
	}
}

func known(values ...string) string {
	for _, raw := range values {
		s := strings.TrimSpace(raw)
		switch strings.ToLower(s) {
		case "", "unknown", "none", "und", "unk", "unidentified", "n/a":
			continue
		}
		return s
	}
	return ""
}

// Prefer observed streams. If streams are untagged Shoko may still have
// languages supplied by the release provider. Repeated tracks need not be
// different languages (e.g. commentary).
func languages(streams []languageStream, fallback []string) ([]string, bool) {
	var list []string
	unknown := false
	add := func(s string) {
		if s == "" {
			unknown = true
		} else if !slices.Contains(list, s) {
			list = append(list, s)
		}
	}
	for _, track := range streams {
		add(known(track.Language, track.LanguageCode))
	}
	if len(list) == 0 {
		for _, lang := range fallback {
			add(known(lang))
		}
	}
	return list, unknown
}

func (f indexedFile) details(partial bool) FileQuality {
	q := FileQuality{Resolution: known(f.Resolution), Partial: partial}
	var audio, subs []languageStream
	if m := f.MediaInfo; m != nil {
		q.BitRate = m.BitRate
		audio, subs = m.Audio, m.Subtitles
		q.AudioTracks, q.SubtitleTracks = len(audio), len(subs)
		for i, v := range m.Video {
			if i != 0 && !v.IsDefault {
				continue
			}
			q.Width, q.Height, q.BitDepth = v.Width, v.Height, v.BitDepth
			q.Resolution = known(v.Resolution, f.Resolution)
			q.Codec = known(v.Codec.Simplified, v.Codec.Name, v.Format.Name, v.Codec.Raw)
			if m.BitRate <= 0 {
				q.BitRate, q.VideoRate = v.BitRate, v.BitRate > 0
			}
			if v.IsDefault {
				break
			}
		}
	}
	q.Audio, q.UnknownAudio = languages(audio, f.AudioLanguages)
	q.Subtitles, _ = languages(subs, f.SubtitleLanguages)
	if r := f.Release; r != nil {
		q.Group, q.GroupName = known(r.Group.ShortName, r.Group.Name), known(r.Group.Name)
		q.Source, q.Version = known(r.Source), r.Version
		q.Corrupted, q.Deprecated = r.IsCorrupted, r.IsDeprecated
		q.OriginalName = known(r.OriginalFilename)
	}
	return q
}

func (c *Client) readFiles(details bool) ([]shokoFile, error) {
	include, size := "XRefs", 500
	if details {
		include, size = "XRefs,MediaInfo,ReleaseInfo", 150
	}
	var files []shokoFile
	for page := 1; ; page++ {
		var data listResult[indexedFile]
		path := fmt.Sprintf("/api/v3/File?pageSize=%d&page=%d&include=%s", size, page, include)
		if err := c.request("GET", path, nil, &data); err != nil {
			return nil, err
		}
		for _, f := range data.List {
			record := f.shokoFile
			record.quality = f.details(!details)
			files = append(files, record)
		}
		if len(files) >= data.Total {
			return files, nil
		}
		if len(data.List) == 0 {
			return nil, fmt.Errorf("incomplete Shoko file list")
		}
	}
}
