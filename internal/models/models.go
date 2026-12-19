package models

import "time"

// Show represents an anime series in the media library.
type Show struct {
	LooseFiles []string `json:"looseFiles"`
	Name       string   `json:"name"`
	Path       string   `json:"path"`
	Seasons    []Season `json:"seasons"`
	Episodes   int      `json:"episodes"`
}

// Season represents a season directory within a show.
type Season struct {
	Number   int      `json:"number"`
	Path     string   `json:"path"`
	Episodes int      `json:"episodes"`
	Files    []string `json:"files"`
}

// Movie represents a movie in the movies library.
type Movie struct {
	Filenames []string `json:"filenames"`
	Name      string   `json:"name"`
	Path      string   `json:"path"`
	Files     int      `json:"files"`
}

// DownloadItem represents a folder or file in the download directory.
type DownloadItem struct {
	Name           string      `json:"name"`
	Path           string      `json:"path"`
	IsDir          bool        `json:"isDir"`
	VideoCount     int         `json:"videoCount"`
	ExcludedVideos int         `json:"excludedVideos"`
	Size           int64       `json:"size"`
	Linked         bool        `json:"linked"`
	LinkedCount    int         `json:"linkedCount"`
	Parsed         ParseResult `json:"parsed"`
	// Seasons lists season numbers detected from subdirectories (e.g. "Season 1"),
	// sorted ascending. Empty for flat sources and loose files.
	Seasons []int `json:"seasons"`
}

// LinkRequest is the payload for creating hardlinks.
type LinkRequest struct {
	SeasonMap map[int]int `json:"seasonMap,omitempty"` // optional season pack corrections
	Remember  bool        `json:"remember,omitempty"`
	Source    string      `json:"source"` // folder/file name in downloads dir
	Type      string      `json:"type"`   // "series" or "movie"
	Name      string      `json:"name"`   // show name or movie name
	Season    int         `json:"season"` // season number (series only)
	DryRun    bool        `json:"dryRun"`
}

// LinkResult describes the outcome of a link operation.
type LinkResult struct {
	BatchID   string     `json:"batchId,omitempty"`
	Details   []FilePlan `json:"details,omitempty"`
	Conflicts int        `json:"conflicts"`
	Error     string     `json:"error,omitempty"`
	Linked    int        `json:"linked"`
	Skipped   int        `json:"skipped"`
	Failed    int        `json:"failed"`
	Size      int64      `json:"size"`
	DestDir   string     `json:"destDir"`
	Files     []string   `json:"files"`
}

type FilePlan struct {
	Source      string `json:"source"`
	Destination string `json:"destination"`
	Status      string `json:"status"`
	Reason      string `json:"reason,omitempty"`
	Size        int64  `json:"size"`
	Season      int    `json:"season"`
	Identity    string `json:"-"`
}

type LinkBatch struct {
	ID       string       `json:"id,omitempty"`
	Revision string       `json:"revision"`
	Results  []LinkResult `json:"results"`
}

// HistoryEntry records a past link operation.
type HistoryEntry struct {
	BatchID   string    `json:"batchId"`
	Undone    int       `json:"undone"`
	ID        int64     `json:"id"`
	Timestamp time.Time `json:"timestamp"`
	MediaType string    `json:"mediaType"`
	ShowName  string    `json:"showName"`
	Season    *int      `json:"season,omitempty"`
	FileCount int       `json:"fileCount"`
	TotalSize int64     `json:"totalSize"`
	DestPath  string    `json:"destPath"`
	Source    string    `json:"source"`
}

// LinkedFile records a single hardlinked file for undo.
type LinkedFile struct {
	ID         int64  `json:"id"`
	HistoryID  int64  `json:"historyId"`
	FilePath   string `json:"filePath"`
	SourcePath string `json:"sourcePath"`
}

// ParseResult is the output of release name parsing.
type ParseResult struct {
	Name      string `json:"name"`
	Season    *int   `json:"season"`
	IsEpisode bool   `json:"isEpisode"`
}

// LibraryStats gives an overview of the library.
type LibraryStats struct {
	Shows    int   `json:"shows"`
	Seasons  int   `json:"seasons"`
	Episodes int   `json:"episodes"`
	Movies   int   `json:"movies"`
	Size     int64 `json:"size"`
}

// Settings represents user-configurable settings stored in DB.
type Settings struct {
	QbitURL      string `json:"qbitUrl"`
	QbitUser     string `json:"qbitUser"`
	QbitPass     string `json:"qbitPass"`
	QbitCategory string `json:"qbitCategory"`
	ShokoURL     string `json:"shokoUrl"`
	ShokoWebURL  string `json:"shokoWebUrl"`
	ShokoAPIKey  string `json:"shokoApiKey"`
	NotifyURL    string `json:"notifyUrl"`
	DownloadDir  string `json:"downloadDir"`
	MediaDir     string `json:"mediaDir"`
	MoviesDir    string `json:"moviesDir"`
}

// WSMessage is a typed WebSocket message.
type WSMessage struct {
	Type string      `json:"type"`
	Data interface{} `json:"data,omitempty"`
}

// LinkProgress is sent over WebSocket during linking.
type LinkProgress struct {
	Revision string `json:"revision,omitempty"`
	File     string `json:"file"`
	Status   string `json:"status"` // "linked", "skipped", "failed"
	Current  int    `json:"current"`
	Total    int    `json:"total"`
}

// TorrentStatus represents a torrent in qBittorrent.
type TorrentStatus struct {
	ReleaseTitle string  `json:"releaseTitle,omitempty"`
	Tags         string  `json:"-"`
	ContentPath  string  `json:"-"`
	Category     string  `json:"-"`
	Name         string  `json:"name"`
	Hash         string  `json:"hash"`
	State        string  `json:"state"`
	Progress     float64 `json:"progress"`
	DLSpeed      int64   `json:"dlSpeed"`
	ULSpeed      int64   `json:"ulSpeed"`
	Size         int64   `json:"size"`
	ETA          int     `json:"eta"`
	Ratio        float64 `json:"ratio"`
}

// NyaaResult represents a search result from Nyaa.
type NyaaResult struct {
	InfoHash string `json:"infoHash,omitempty"`
	Title    string `json:"title"`
	Magnet   string `json:"magnet"`
	Size     string `json:"size"`
	Seeders  int    `json:"seeders"`
	Leechers int    `json:"leechers"`
}

// RSSRule defines an auto-download rule.
type RSSRule struct {
	Approval   bool       `json:"approval"`
	ID         int64      `json:"id"`
	Name       string     `json:"name"`
	Query      string     `json:"query"`
	ShowName   string     `json:"showName"`
	Season     int        `json:"season"`
	MediaType  string     `json:"mediaType"`
	MinSeeders int        `json:"minSeeders"`
	Resolution string     `json:"resolution,omitempty"`
	Filter     string     `json:"filter,omitempty"`   // "", "noremakes", "trusted"
	Category   string     `json:"category,omitempty"` // nyaa category: "1_2", "1_0", etc.
	Groups     string     `json:"groups,omitempty"`   // comma-separated release group allowlist
	AutoLink   bool       `json:"autoLink"`
	Enabled    bool       `json:"enabled"`
	LastCheck  *time.Time `json:"lastCheck,omitempty"`
	CreatedAt  time.Time  `json:"createdAt"`
	MatchCount int        `json:"matchCount"` // populated by queries, not stored
}

// FileSafetyInfo describes a file's hardlink safety status.
type FileSafetyInfo struct {
	Path  string `json:"path"`
	Nlink uint64 `json:"nlink"` // hard link count
	Safe  bool   `json:"safe"`  // another copy remains when removing safe files
}

// UnlinkPreview summarizes what would happen if an unlink/undo proceeded.
type UnlinkPreview struct {
	Revision    string           `json:"revision,omitempty"`
	SafeFiles   []FileSafetyInfo `json:"safeFiles"`
	UnsafeFiles []FileSafetyInfo `json:"unsafeFiles"`
	TotalFiles  int              `json:"totalFiles"`
}

// TorrentProgress is broadcast over WebSocket for live download monitoring.
type TorrentProgress struct {
	Torrents  []TorrentStatus `json:"torrents"`
	Completed []TorrentStatus `json:"completed,omitempty"` // newly completed this tick
}

// RSSMatch records a torrent matched by an RSS rule.
type RSSMatch struct {
	Ambiguous   bool      `json:"ambiguous,omitempty"`
	Changed     int64     `json:"-"`
	InfoHash    string    `json:"infoHash"`
	Reason      string    `json:"reason"`
	URL         string    `json:"-"`
	EpisodeKey  string    `json:"-"`
	ID          int64     `json:"id"`
	RuleID      int64     `json:"ruleId"`
	Title       string    `json:"title"`
	Hash        string    `json:"hash"`
	TorrentName string    `json:"torrentName,omitempty"` // qBit torrent name for auto-link matching
	Matched     time.Time `json:"matched"`
	Status      string    `json:"status"`
	RuleName    string    `json:"ruleName,omitempty"` // populated by join queries
}
