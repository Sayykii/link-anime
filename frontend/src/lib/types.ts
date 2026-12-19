// API types matching Go backend models

export interface Show {
  name: string
  path: string
  looseFiles: string[]
  seasons: Season[]
  episodes: number
}

export interface Season {
  number: number
  path: string
  episodes: number
  files: string[]
}

export interface Movie {
  filenames: string[]
  name: string
  path: string
  files: number
}

export interface DownloadItem {
  name: string
  path: string
  isDir: boolean
  videoCount: number
  excludedVideos: number
  size: number
  linked: boolean
  linkedCount: number
  parsed: ParseResult
  /** Season numbers detected from subdirectories; empty for flat sources. */
  seasons: number[]
}

export interface LinkRequest {
  seasonMap?: Record<number, number>
  remember?: boolean
  source: string
  type: 'series' | 'movie'
  name: string
  season: number
  dryRun: boolean
}

export interface LinkResult {
  details?: FilePlan[]
  conflicts: number
  error?: string
  linked: number
  skipped: number
  failed: number
  size: number
  destDir: string
  files: string[]
}

export interface HistoryEntry {
  batchId: string
  undone: number
  id: number
  timestamp: string
  mediaType: string
  showName: string
  season?: number
  fileCount: number
  totalSize: number
  destPath: string
  source: string
}

export interface ParseResult {
  isEpisode: boolean
  name: string
  season: number | null
}

export interface LibraryStats {
  shows: number
  seasons: number
  episodes: number
  movies: number
  size: number
}

export interface Settings {
  qbitUrl: string
  qbitUser: string
  qbitPass: string
  qbitCategory: string
  shokoUrl: string
  shokoWebUrl?: string
  shokoApiKey: string
  notifyUrl: string
  downloadDir: string
  mediaDir: string
  moviesDir: string
}

export interface TorrentStatus {
  releaseTitle?: string
  name: string
  hash: string
  state: string
  progress: number
  dlSpeed: number
  ulSpeed: number
  size: number
  eta: number
  ratio: number
}

export type TransferMatches = Record<string, Pick<TorrentStatus, 'state' | 'progress'>>

export interface NyaaResult {
  infoHash?: string
  title: string
  magnet: string
  size: string
  seeders: number
  leechers: number
}

export interface WSMessage {
  type: string
  data?: unknown
}

export interface LinkProgress {
  revision?: string
  file: string
  status: 'linked' | 'skipped' | 'failed'
  current: number
  total: number
}

export interface RSSRule {
  approval: boolean
  id: number
  name: string
  query: string
  showName: string
  season: number
  mediaType: 'series' | 'movie'
  minSeeders: number
  resolution: string
  filter: string    // "", "noremakes", "trusted"
  category: string  // nyaa category: "1_2", "1_0", etc.
  groups: string    // comma-separated release group allowlist
  autoLink: boolean
  enabled: boolean
  lastCheck?: string
  createdAt: string
  matchCount: number
}

export interface RSSMatch {
  ambiguous?: boolean
  id: number
  ruleId: number
  title: string
  hash: string
  torrentName: string
  matched: string
  reason: string
  infoHash: string
  status: 'legacy' | 'pending' | 'queued' | 'downloading' | 'complete' | 'linked' | 'skipped' | 'dismissed' | 'failed' | 'transfer_failed' | 'link_failed'
  ruleName: string
}

export interface FileSafetyInfo {
  path: string
  nlink: number
  safe: boolean
}

export interface UnlinkPreview {
  revision?: string
  safeFiles: FileSafetyInfo[] | null
  unsafeFiles: FileSafetyInfo[] | null
  totalFiles: number
}

export interface TorrentProgress {
  torrents: TorrentStatus[]
  completed?: TorrentStatus[]
}

// --- Shoko types ---

export interface ShokoImage {
  UID: string
  PrimaryUID: string
  Type: string
  Source: string
  ResourceID: string
  Available: boolean
  Preferred: boolean
  Width?: number
  Height?: number
}

export interface ShokoEpisodeTypeCounts {
  Unknown: number
  Episodes: number
  Specials: number
  Credits: number
  Trailers: number
  Parodies: number
  Others: number
}

export interface ShokoSizes {
  Local: ShokoEpisodeTypeCounts
  Watched: ShokoEpisodeTypeCounts
  Total: ShokoEpisodeTypeCounts
  Missing: { Episodes: number; Specials: number }
}

export interface AnimeTitle {
  Name: string
  Language: string
  Type: string
  Default: boolean
  Preferred: boolean
}

export interface SeriesExtras {
  studios: string[]
  firstAirSeason?: string
  sourceMaterial?: string
  related: { ID: number; ShokoID?: number; Title: string; Relation: string; Type: string; Poster?: ShokoImage }[]
  unavailable?: string[]
  webUrl?: string
}

export interface SeasonEpisode {
  ShowID: number
  SeasonNumber: number
  EpisodeNumber: number
  IsHidden?: boolean
}

export interface ShokoAniDB {
  Titles?: AnimeTitle[]
  ID: number
  ShokoID?: number
  Type: string
  Title: string
  Description?: string
  AirDate?: string
  EndDate?: string
  Restricted?: boolean
  EpisodeCount?: number
  Rating?: { Value: number; MaxValue: number; Votes: number; Source: string; Type?: string }
}

export interface ShokoSeries {
  Name: string
  IDs: { ID: number; AniDB: number; MAL?: number[]; ParentGroup: number; TopLevelGroup: number }
  Images: { Posters?: ShokoImage[]; Backdrops?: ShokoImage[]; Banners?: ShokoImage[]; Logos?: ShokoImage[]; Discs?: ShokoImage[] }
  Sizes: ShokoSizes
  Size: number
  Description?: string
  AirsOn?: string[]
  Created: string
  Updated: string
  TMDB?: { Shows?: { Genres?: string[] }[]; Movies?: { Genres?: string[] }[] }
  AniDB?: ShokoAniDB
}

export interface ShokoEpisode {
  TMDB?: { Episodes?: SeasonEpisode[] }
  Name: string
  IDs: { ID: number; ParentSeries: number; AniDB: number }
  Images: { Posters?: ShokoImage[]; Backdrops?: ShokoImage[]; Banners?: ShokoImage[]; Logos?: ShokoImage[]; Discs?: ShokoImage[] }
  Description?: string
  Duration: string
  Watched: string | null
  WatchCount: number
  IsHidden: boolean
  Size: number // 0 = missing
  Created: string
  Updated: string
  AniDB?: {
    ID: number
    AnimeID: number
    Type: string
    EpisodeNumber: number
    Title: string
    AirDate?: string
    Description?: string
    Rating?: { Value: number; MaxValue: number; Votes: number; Source: string }
  }
}

export interface ShokoDashboardStats {
  FileCount: number
  FileSize: number
  SeriesCount: number
  GroupCount: number
  FinishedSeries: number
  WatchedEpisodes: number
  WatchedHours: number
  PercentDuplicate?: number
  MissingEpisodes: number
  MissingEpisodesCollecting: number
  UnrecognizedFiles: number
  SeriesWithMissingLinks?: number
  EpisodesWithMultipleFiles?: number
  FilesWithDuplicateLocations?: number
}

export interface ShokoDashboardEpisode {
  Title: string
  Number: number
  Type: string
  AirDate?: string
  Duration?: string
  ResumePosition?: string
  Watched?: string
  SeriesTitle: string
  SeriesPoster?: ShokoImage
  Thumbnail?: ShokoImage
  IDs: { ID: number; Series: number; ShokoFile?: number; ShokoEpisode?: number; ShokoSeries?: number }
}

export interface ShokoDashboard {
  unavailable: string[]
  stats: ShokoDashboardStats | null
  recentlyAdded: ShokoDashboardEpisode[] | null
  continueWatching: ShokoDashboardEpisode[] | null
  calendar: ShokoDashboardEpisode[] | null
}

export interface SeriesSummary {
  anidb?: number
  aliases?: string[]
  id: number
  name: string
  title?: string
  type?: string
  airDate?: string
  endDate?: string
  posterUrl?: string
  local: number
  total: number
  missing: number
  watched: number
  rating?: number
}

export interface FolderMatch {
  shokoId: number
  name: string
  posterUrl?: string
  source: 'manual' | 'files' | 'title'
}

export type LibraryFolder = Show | Movie

export interface FilePlan {
  source: string
  destination: string
  status: 'ready' | 'linked' | 'same' | 'conflict' | 'collision' | 'failed'
  reason?: string
  size: number
  season: number
}

export interface LinkBatch {
  id?: string
  revision: string
  results: LinkResult[]
}

export interface ReleaseMapping {
  sourceKind: 'movie' | 'series' | 'pack'
  title: string
  sourceSeason: number
  type: 'series' | 'movie'
  name: string
  season: number
  seasonMap?: Record<number, number>
}

export type FileState = 'missing-both' | 'linked' | 'undone' | 'missing-source' | 'missing-link' | 'mismatch' | 'replaced' | 'unverified'

export interface HistoryFile {
  id: number
  batchId: string
  historyId: number
  filePath: string
  sourcePath: string
  status: FileState
}

export interface CheckedFile extends HistoryFile {
  name: string
  mediaType: 'series' | 'movie'
  season: number
  filenameSeason?: number
  candidates?: string[]
  otherLinks?: string[]
}

export type RepairAction = 'restore' | 'archive' | 'move' | 'reconnect'

export interface RepairRequest {
  fileId: number
  action: RepairAction | 'undo'
  source?: string
  season?: number
  name?: string
  repairId?: number
  revision?: string
}

interface RepairChange {
  fileId: number
  action: RepairAction
  oldPath: string
  newPath: string
  oldSource: string
  newSource: string
}

export interface RepairPlan extends RepairChange {
  revision: string
  undo: boolean
  warning?: string
}

export interface RepairRecord extends RepairChange {
  id: number
  created: string
}

export interface HealthReport {
  files: CheckedFile[]
  repairs: RepairRecord[]
  checked: number
  issues: {
    kind: FileState | 'duplicate-season' | 'untracked' | 'unreadable'
    path: string
    related?: string
    batchId?: string
  }[]
}

export interface Decision extends NyaaResult {
  action: 'skip' | 'review' | 'queue'
  reason: string
}

export interface Activity {
  ref?: string
  matchId?: number
  matchStatus?: RSSMatch['status']
  id: number
  created: string
  kind: string
  title: string
  detail: string
  attention: boolean
  target: string
}

export interface Gap {
  placements?: SeasonEpisode[]
  id: number
  series: number
  title: string
  number: number
  date: string | null
}

export interface FileQuality {
  width?: number
  height?: number
  resolution?: string
  codec?: string
  bitDepth?: number
  bitRate?: number
  videoRate?: boolean
  audio?: string[]
  subtitles?: string[]
  audioTracks?: number
  subtitleTracks?: number
  unknownAudio?: boolean
  group?: string
  groupName?: string
  source?: string
  originalName?: string
  version?: number
  corrupted?: boolean
  deprecated?: boolean
  partial?: boolean
}

export interface QualityProfile {
  minimum: number
  groups: string[]
  codecs: string[]
  sources: string[]
  audio: string[]
  dual: boolean
}

export interface ReleaseChoice {
  series: number
  episode: number
  files: number[]
  keep: number | null
}

export interface ShokoReview {
  quality?: FileQuality
  reviewed?: boolean
  linkId?: number
  linkStatus?: FileState | 'untracked'
  source?: string
  size?: number
  expectedId?: number
  filenameSeason?: number
  seasonConfirmed?: boolean
  id: number
  path: string
  batch?: string
  status: 'unrecognized' | 'recognized' | 'different' | 'not-found' | 'missing-local' | 'ignored' | 'ambiguous' | 'size-mismatch' | 'unverified'
  matches: { series: number; episode: number; keep?: number; placements?: SeasonEpisode[]; name: string; type?: string; title?: string; number?: number }[]
  duplicates?: string[]
  expected?: string
  revision?: string
  locations: number
}

export interface ImportState {
  verification?: { pending: boolean; failed: boolean; message: string }
  state: string
  progress: number | null
  lastRunAt: string | null
}

export interface SeaPick {
  anilist: number
  nyaa?: number
  hash: string
  group: string
  best: boolean
  dual: boolean
  tags?: string[]
}
export interface GuideStatus {
  available: boolean
  updated: number
  stale: boolean
  failed: boolean
}
export interface Guides {
  anilist?: number
  series?: { picks: SeaPick[]; unmuxed: boolean; incomplete: boolean }
  sources: Record<string, GuideStatus>
  tiers: { web: Record<string, number> | null; bd: Record<string, number> | null; labels?: Record<string, string> | null }
  matches: Record<string, SeaPick[]>
  refreshing: boolean
}

export interface ReviewInbox {
  pending: RSSMatch[]
  marks: Record<string, number>
}
export type InboxAction = 'snooze' | 'dismiss' | 'restore'
