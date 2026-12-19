package shoko

import (
	"errors"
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

const detailPageSize = 150

func (c *Client) filePage(opts readOptions, details bool, page int) ([]shokoFile, int, error) {
	include, size := "XRefs", 500
	if details {
		include, size = "XRefs,MediaInfo,ReleaseInfo", detailPageSize
	}
	path := fmt.Sprintf("/api/v3/File?pageSize=%d&page=%d&include=%s", size, page, include)
	data, err := readPage[indexedFile](c, opts.ctx, path)
	if err != nil {
		return nil, 0, err
	}
	files := make([]shokoFile, 0, len(data.List))
	for _, f := range data.List {
		record := f.shokoFile
		record.quality = f.details(!details)
		files = append(files, record)
	}
	return files, data.Total, nil
}

func (c *Client) readFiles(opts readOptions, details bool) ([]shokoFile, error) {
	var files []shokoFile
	expected := -1
	for page := 1; ; page++ {
		batch, total, err := c.filePage(opts, details, page)
		if err != nil {
			return nil, err
		}
		if expected >= 0 && expected != total || len(files)+len(batch) > total {
			return nil, errInventoryChanged
		}
		expected = total
		files = append(files, batch...)
		opts.update("Reading release details", len(files), total)
		if len(files) >= total {
			return files, nil
		}
		if len(batch) == 0 {
			return nil, fmt.Errorf("incomplete Shoko file list")
		}
	}
}

var errInventoryChanged = errors.New("Shoko files changed during inspection. Refresh to try again.")

// A light inventory gives us a hint about which detail pages to request.
// Page order is never evidence of identity. Join by ID and revision only.
// If Shoko paginates differently or records have moved, rebuild from a full
// inventory instead of mixing details from two versions.
func (c *Client) seriesQuality(opts readOptions, inv fileInventory, rows []FileReview) error {
	if inv.pages == nil {
		return nil
	}
	needed := map[int]bool{}
	for _, row := range rows {
		if row.Quality != nil && row.ID > 0 {
			needed[row.ID] = true
		}
	}
	if len(needed) == 0 {
		return nil
	}
	details := map[int]shokoFile{}
	for i := range inv.files {
		f := &inv.files[i]
		if !needed[f.ID] {
			continue
		}
		page := i/detailPageSize + 1
		batch, err := inv.pages.get(opts.ctx, page, false, true, func(bool) ([]shokoFile, error) {
			data, total, err := c.filePage(opts, true, page)
			if err == nil && total != len(inv.files) {
				return nil, errInventoryChanged
			}
			return data, err
		})
		if errors.Is(err, unsupported) {
			return nil
		}
		if err != nil {
			return err
		}
		for _, item := range batch {
			if needed[item.ID] {
				details[item.ID] = item
				delete(needed, item.ID)
			}
		}
		if _, ok := details[f.ID]; !ok {
			return errInventoryChanged
		}
		if len(needed) == 0 {
			break
		}
	}
	for i, row := range rows {
		if row.Quality == nil || row.ID <= 0 {
			continue
		}
		f, ok := details[row.ID]
		if !ok || f.revision(c.baseURL) != row.Revision {
			return errInventoryChanged
		}
		rows[i].Quality = &f.quality
	}
	return nil
}
