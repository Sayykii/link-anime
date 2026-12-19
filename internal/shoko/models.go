package shoko

// Paginated response wrapper from Shoko API.
type listResult[T any] struct {
	Total int `json:"Total"`
	List  []T `json:"List"`
}

// ShokoSeries represents a series from the Shoko API.
type ShokoSeries struct {
	Name        string      `json:"Name"`
	IDs         ShokoIDs    `json:"IDs"`
	Images      ShokoImages `json:"Images"`
	Sizes       ShokoSizes  `json:"Sizes"`
	Size        int         `json:"Size"` // total local file count
	Description string      `json:"Description"`
	AirsOn      []string    `json:"AirsOn,omitempty"`
	Created     string      `json:"Created"`
	Updated     string      `json:"Updated"`

	// Included when ?includeDataFrom=AniDB
	AniDB *ShokoAniDB `json:"AniDB,omitempty"`
	TMDB  *struct {
		Shows  []GenreList
		Movies []GenreList
	} `json:"TMDB,omitempty"`
}

// ShokoIDs contains cross-reference IDs for a series.
type ShokoIDs struct {
	ID            int   `json:"ID"`
	AniDB         int   `json:"AniDB"`
	MAL           []int `json:"MAL,omitempty"`
	ParentGroup   int   `json:"ParentGroup"`
	TopLevelGroup int   `json:"TopLevelGroup"`
}

// ShokoImages contains image collections for a series or episode.
// Shoko 6 streamlined the image types and serves every image by its UID.
type ShokoImages struct {
	Posters   []ShokoImage `json:"Posters,omitempty"`
	Backdrops []ShokoImage `json:"Backdrops,omitempty"`
	Banners   []ShokoImage `json:"Banners,omitempty"`
	Logos     []ShokoImage `json:"Logos,omitempty"`
	Discs     []ShokoImage `json:"Discs,omitempty"`
}

// ShokoImage represents a single image reference.
type ShokoImage struct {
	UID        string `json:"UID"`        // GUID used to fetch the image
	PrimaryUID string `json:"PrimaryUID"` // GUID of the primary image in a linked list
	Type       string `json:"Type"`       // Primary, Backdrop, Banner, Logo, Disc
	Source     string `json:"Source"`     // AniDB, TMDB, Shoko, ...
	ResourceID string `json:"ResourceID"`
	Available  bool   `json:"Available"`
	Preferred  bool   `json:"Preferred"`
	Width      int    `json:"Width,omitempty"`
	Height     int    `json:"Height,omitempty"`
}

// ShokoSizes contains episode count breakdowns by type.
type ShokoSizes struct {
	Local   ShokoEpisodeTypeCounts `json:"Local"`
	Watched ShokoEpisodeTypeCounts `json:"Watched"`
	Total   ShokoEpisodeTypeCounts `json:"Total"`
	Missing ShokoMissingCounts     `json:"Missing"`
}

// ShokoEpisodeTypeCounts has counts per episode type.
type ShokoEpisodeTypeCounts struct {
	Unknown  int `json:"Unknown"`
	Episodes int `json:"Episodes"`
	Specials int `json:"Specials"`
	Credits  int `json:"Credits"`
	Trailers int `json:"Trailers"`
	Parodies int `json:"Parodies"`
	Others   int `json:"Others"`
}

// ShokoMissingCounts has missing counts (only episodes and specials).
type ShokoMissingCounts struct {
	Episodes int `json:"Episodes"`
	Specials int `json:"Specials"`
}

type GenreList struct{ Genres []string }

type Title struct {
	Name      string
	Language  string
	Type      string
	Default   bool
	Preferred bool
}

// ShokoAniDB contains AniDB-specific metadata (the v6 AnidbAnime model).
type ShokoAniDB struct {
	Titles       []Title      `json:"Titles,omitempty"`
	ID           int          `json:"ID"`
	ShokoID      *int         `json:"ShokoID,omitempty"`
	Type         string       `json:"Type"` // TVSeries, Movie, OVA, etc.
	Title        string       `json:"Title"`
	Description  string       `json:"Description"`
	AirDate      *string      `json:"AirDate,omitempty"` // yyyy, yyyy-MM or yyyy-MM-dd
	EndDate      *string      `json:"EndDate,omitempty"`
	Restricted   bool         `json:"Restricted"`
	Poster       *ShokoImage  `json:"Poster,omitempty"`
	EpisodeCount *int         `json:"EpisodeCount,omitempty"`
	Rating       *ShokoRating `json:"Rating,omitempty"`
}

// ShokoRating contains rating info.
type ShokoRating struct {
	Value    float64 `json:"Value"`
	MaxValue float64 `json:"MaxValue"`
	Votes    int     `json:"Votes"`
	Source   string  `json:"Source"`
	Type     string  `json:"Type,omitempty"`
}

// ShokoEpisode represents an episode from the Shoko API.
type ShokoEpisode struct {
	Name        string      `json:"Name"`
	IDs         ShokoEpIDs  `json:"IDs"`
	Images      ShokoImages `json:"Images"`
	Description string      `json:"Description"`
	Duration    string      `json:"Duration"` // TimeSpan format
	Watched     *string     `json:"Watched"`  // null = unwatched
	WatchCount  int         `json:"WatchCount"`
	IsHidden    bool        `json:"IsHidden"`
	Size        int         `json:"Size"` // file count (0 = missing)
	Created     string      `json:"Created"`
	Updated     string      `json:"Updated"`

	// Included when ?includeDataFrom=AniDB
	AniDB *ShokoAniDBEpisode `json:"AniDB,omitempty"`
	TMDB  *EpisodePlacements `json:"TMDB,omitempty"`
}

type EpisodePlacements struct {
	Episodes []SeasonEpisode
}

// One AniDB episode can have several TMDB placements. Keep all of
// them so an ambiguous mapping never silently becomes a season number.
type SeasonEpisode struct {
	ShowID        int
	SeasonNumber  int
	EpisodeNumber int
	IsHidden      bool
}

// ShokoEpIDs contains episode cross-reference IDs.
type ShokoEpIDs struct {
	ID           int `json:"ID"`
	ParentSeries int `json:"ParentSeries"`
	AniDB        int `json:"AniDB"`
}

// ShokoAniDBEpisode contains AniDB episode metadata.
type ShokoAniDBEpisode struct {
	ID          int          `json:"ID"`
	AnimeID     int          `json:"AnimeID"`
	Type        string       `json:"Type"` // Episode, Special, etc.
	Number      int          `json:"EpisodeNumber"`
	Title       string       `json:"Title"`
	AirDate     *string      `json:"AirDate,omitempty"` // yyyy-MM-dd
	Description string       `json:"Description"`
	Rating      *ShokoRating `json:"Rating,omitempty"`
}

// ShokoDashboardStats contains collection statistics.
type ShokoDashboardStats struct {
	FileCount                   int     `json:"FileCount"`
	FileSize                    int64   `json:"FileSize"`
	SeriesCount                 int     `json:"SeriesCount"`
	GroupCount                  int     `json:"GroupCount"`
	FinishedSeries              int     `json:"FinishedSeries"`
	WatchedEpisodes             int     `json:"WatchedEpisodes"`
	WatchedHours                float64 `json:"WatchedHours"`
	PercentDuplicate            float64 `json:"PercentDuplicate"`
	MissingEpisodes             int     `json:"MissingEpisodes"`
	MissingEpisodesCollecting   int     `json:"MissingEpisodesCollecting"`
	UnrecognizedFiles           int     `json:"UnrecognizedFiles"`
	SeriesWithMissingLinks      int     `json:"SeriesWithMissingLinks"`
	EpisodesWithMultipleFiles   int     `json:"EpisodesWithMultipleFiles"`
	FilesWithDuplicateLocations int     `json:"FilesWithDuplicateLocations"`
}

// ShokoDashboardEpisode represents an episode in dashboard endpoints.
type ShokoDashboardEpisode struct {
	Title          string      `json:"Title"`
	Number         int         `json:"Number"`
	Type           string      `json:"Type"`
	AirDate        *string     `json:"AirDate,omitempty"`
	Duration       string      `json:"Duration,omitempty"`
	ResumePosition *string     `json:"ResumePosition,omitempty"`
	Watched        *string     `json:"Watched,omitempty"`
	SeriesTitle    string      `json:"SeriesTitle"`
	SeriesPoster   *ShokoImage `json:"SeriesPoster,omitempty"`
	Thumbnail      *ShokoImage `json:"Thumbnail,omitempty"`
	IDs            struct {
		ID           int  `json:"ID"`
		Series       int  `json:"Series"`
		ShokoFile    *int `json:"ShokoFile"`
		ShokoEpisode *int `json:"ShokoEpisode"`
		ShokoSeries  *int `json:"ShokoSeries"`
	} `json:"IDs"`
}
