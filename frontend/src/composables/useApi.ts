import { read, request } from '@/lib/transport'
import type { DownloadBatch, DownloadRequest } from '@/lib/downloadQueue'
import type { FeedStatus, SystemReport, Task, TaskKind } from '@/lib/system'
import { type Backup, type BackupOverview, type Policy, type RecoveryEvent, type RestorePreview } from '@/lib/backups'
import type { Guides, TransferMatches, ReviewInbox, InboxAction, QualityProfile, ReleaseChoice, SeriesExtras, Decision, Activity, Gap, ShokoReview, ImportState, LinkBatch, HistoryFile, HealthReport, RepairRequest, RepairPlan, ReleaseMapping, SeriesSummary, FolderMatch, LinkRequest, LinkResult, LibraryStats, Show, Movie, DownloadItem, HistoryEntry, ParseResult, Settings, TorrentStatus, NyaaResult, RSSRule, RSSMatch, UnlinkPreview, ShokoSeries, ShokoEpisode, ShokoDashboard } from '@/lib/types'

export { ApiError } from '@/lib/transport'

function releasePreview({ id, linkId, path, source, revision }: ShokoReview) {
  return { id, linkId, path, source, revision }
}

export function useApi() {
  return {
    tasks: () => request<Task[]>('GET', '/tasks'),
    startTask: (kind: TaskKind, target?: string) => request<Task>('POST', '/tasks', { kind, target }),
    cancelTask: (id: string) => request<Task>('POST', '/tasks/' + id + '/cancel'),
    retryTask: (id: string) => request<Task>('POST', '/tasks/' + id + '/retry'),
    systemHealth: () => request<SystemReport>('GET', '/system/health'),
    rssStatus: () => request<FeedStatus>('GET', '/rss/status'),
    backups: () => request<BackupOverview>('GET', '/recovery'),
    createBackup: () => request<Backup>('POST', '/recovery/backup'),
    saveBackupPolicy: (policy: Policy) => request<boolean>('PUT', '/recovery/schedule', policy),
    verifyBackup: (id?: string) => request<boolean>('POST', id ? '/recovery/' + id + '/verify' : '/recovery/verify'),
    deleteBackup: (id: string) => request<boolean>('DELETE', '/recovery/' + id),
    previewBackup: (id: string) => request<RestorePreview>('POST', '/recovery/' + id + '/preview'),
    previewUpload: (file: File) => request<RestorePreview>('POST', '/recovery/preview', file),
    cancelRestore: (token: string) => request<boolean>('POST', '/recovery/cancel', { token }),
    restore: (token: string) => request<RecoveryEvent>('POST', '/recovery/restore', { token, confirm: true }),
    checkRecovery: () => request<boolean>('POST', '/recovery/check'),
    resumeRSS: () => request<boolean>('POST', '/recovery/resume', { confirm: true }),

    // Auth
    login: (password: string) => request<{ ok: boolean }>('POST', '/auth/login', { password }),
    logout: () => request<{ ok: boolean }>('POST', '/auth/logout'),
    checkAuth: () => request<{ authenticated: boolean }>('GET', '/auth/check'),

    // Library
    getShows: (refresh = false) => read<Show[]>('/library/shows?summary=true&refresh=' + refresh),
    getMovies: (refresh = false) => read<Movie[]>('/library/movies?summary=true&refresh=' + refresh),
    folder: (folder: Movie | Show) => read<Movie | Show>('/library/folder?kind=' +
      ('seasons' in folder ? 'shows' : 'movies') + '&path=' + encodeURIComponent(folder.path)),
    getStats: () => read<LibraryStats>('/library/stats'),

    // Downloads
    getDownloads: () => request<DownloadItem[]>('GET', '/downloads'),
    downloadSnapshot: (refresh = false) => read<DownloadItem[]>('/downloads?refresh=' + refresh),
    parseRelease: (name: string) => request<ParseResult>('GET', `/downloads/parse?name=${encodeURIComponent(name)}`),

    // Link operations
    link: (req: LinkRequest) => request<LinkResult>('POST', '/link', req),
    linkPreview: (req: LinkRequest) => request<LinkResult>('POST', '/link/preview', req),
    unlinkPreview: (path: string) => request<UnlinkPreview>('GET', `/link/unlink/preview?path=${encodeURIComponent(path)}`),
    unlink: (path: string, force = false, revision?: string) => request<LinkResult>('DELETE', '/link/unlink', { path, force, revision }),
    undoPreview: () => request<{ preview: UnlinkPreview; entry: HistoryEntry }>('GET', '/link/undo/preview'),
    undo: (force = false) => request<{ result: LinkResult; entry: HistoryEntry }>('POST', '/link/undo', { force }),

    previewBatch: (items: LinkRequest[]) => request<LinkBatch>('POST', '/link/batch/preview', { items }),
    executeBatch: (items: LinkRequest[], revision: string) => request<LinkBatch>('POST', '/link/batch', { items, revision }),
    mappings: () => request<ReleaseMapping[]>('GET', '/link/mappings'),
    forgetMapping: ({ title, sourceSeason, sourceKind }: ReleaseMapping) => request<{ ok: boolean }>('DELETE', '/link/mappings', { title, sourceSeason, sourceKind }),

    // Linked sources (reliable detection based on actual file paths)
    getLinkedSources: () => request<Record<string, { id: number; mediaType: string; showName: string; season?: number }>>('GET', '/link/linked-sources'),

    // Configured link roots for destination previews
    getLinkDirs: () => request<{ downloadDir: string; mediaDir: string; moviesDir: string }>('GET', '/link/dirs'),

    // History
    getHistory: (limit = 50) => request<HistoryEntry[]>('GET', `/history?limit=${limit}`),

    historyBatches: (limit: number) => request<HistoryEntry[]>('GET', `/history/batches?limit=${limit}`),
    batchFiles: (id: string) => request<HistoryFile[]>('GET', `/history/batches/${encodeURIComponent(id)}`),
    undoBatch: (id: string, fileIds: number[]) =>
      request<LinkResult>('POST', `/history/batches/${encodeURIComponent(id)}/undo`, { fileIds }),
    previewRepair: (input: RepairRequest) => request<RepairPlan>('POST', '/library/repairs/preview', input),
    applyRepair: (input: RepairRequest) => request<RepairPlan>('POST', '/library/repairs/apply', input),
    health: () => request<HealthReport>('GET', '/library/health'),

    // Settings
    getSettings: () => request<Settings>('GET', '/settings'),
    updateSettings: (settings: Settings) => request<{ ok: boolean }>('PUT', '/settings', settings),
    changePassword: (current: string, newPass: string) => request<{ ok: boolean }>('POST', '/settings/password', { current, new: newPass }),

    // API Key
    getAPIKey: () => request<{ apiKey: string }>('GET', '/apikey'),
    generateAPIKey: () => request<{ apiKey: string }>('POST', '/apikey'),
    deleteAPIKey: () => request<{ ok: boolean }>('DELETE', '/apikey'),

    // qBittorrent
    getQbitTorrents: (category?: string) => request<TorrentStatus[]>('GET', `/qbit/torrents${category ? `?category=${encodeURIComponent(category)}` : ''}`),
    addQbitTorrent: (magnet: string, category?: string, infoHash?: string, title?: string) => request<{ ok: boolean }>('POST', '/qbit/add', { magnet, category, infoHash, title }),
    deleteQbitTorrent: (hash: string, deleteFiles = false) => request<{ ok: boolean }>('DELETE', '/qbit/delete', { hash, deleteFiles }),
    testQbit: ({ qbitUrl, qbitUser, qbitPass }: Settings) => request<{ ok: boolean }>('POST', '/qbit/test', { qbitUrl, qbitUser, qbitPass }),

    // Discovery
    downloadQueue: () => request<DownloadBatch[]>('GET', '/discovery/queue'),
    queueDownloads: (input: DownloadRequest) => request<DownloadBatch>('POST', '/discovery/queue', input),
    retryDownloads: (id: string, attempt: number) => request<DownloadBatch>('POST', '/discovery/queue/retry', { id, attempt }),
    discoveryTransfers: (hashes: string[]) => request<TransferMatches>('POST', '/discovery/transfers', hashes),
    guides: (hashes: string[], anidb?: number, refresh = false) =>
      request<Guides>('POST', '/discovery/guides', { hashes, anidb, refresh }),
    inbox: () => request<ReviewInbox>('GET', '/discovery/inbox'),
    markReview: (id: string, action: InboxAction) => request<number>('PUT', '/discovery/inbox', { id, action }),
    searchNyaa: (q: string, filter?: string) => request<NyaaResult[]>('GET', `/nyaa/search?q=${encodeURIComponent(q)}${filter ? `&filter=${filter}` : ''}`),

    // Shoko
    shokoScan: () => request<{ ok: boolean }>('POST', '/shoko/scan'),
    testShoko: ({ shokoUrl, shokoApiKey }: Settings) => request<{ version: string }>('POST', '/shoko/test', { shokoUrl, shokoApiKey }),
    shokoDashboard: () => request<ShokoDashboard>('GET', '/shoko/dashboard'),
    shokoSeries: (page = 1, pageSize = 50) => request<{ series: ShokoSeries[]; total: number }>('GET', `/shoko/series?page=${page}&pageSize=${pageSize}`),
    shokoSeriesSearch: (q: string) => request<ShokoSeries[]>('GET', `/shoko/series/search?q=${encodeURIComponent(q)}`),
    shokoSeriesDetail: (id: number, refresh = false) => read<ShokoSeries>('/shoko/series/' + id + '?cached=true&refresh=' + refresh),
    seriesExtras: (id: number, refresh = false) => request<SeriesExtras>('GET', '/shoko/series/' + id + '/extras?refresh=' + refresh),
    episodeSnapshot: (id: number, refresh = false) => read<ShokoEpisode[]>('/shoko/series/' + id +
      '/episodes?includeMissing=true&allTypes=true&cached=true&refresh=' + refresh),
    catalogSnapshot: (refresh = false) => read<SeriesSummary[]>('/shoko/catalog?cached=true&refresh=' + refresh),
    qualityProfiles: () => request<Record<number, QualityProfile>>('GET', '/library/quality/profiles'),
    saveQualityProfile: (series: number, profile: QualityProfile | null) =>
      request<QualityProfile | null>('PUT', '/library/quality/profiles/' + series, profile),
    chooseRelease: (choice: ReleaseChoice) => request<boolean>('PUT', '/library/quality/choice', choice),
    unlinkRelease: (series: number, episode: number, keep: ShokoReview, remove: ShokoReview) =>
      request<boolean>('POST', '/library/quality/unlink', {
        series, episode, keep: releasePreview(keep), remove: releasePreview(remove),
      }),
    inspection: (refresh = false, series?: number) => request<ShokoReview[]>('GET', '/library/inspection?refresh=' + refresh + (series ? '&series=' + series : '')),
    shokoSeriesEpisodes: (id: number, includeMissing = true) => request<ShokoEpisode[]>('GET', `/shoko/series/${id}/episodes?includeMissing=${includeMissing}&allTypes=true`),
    catalog: (refresh = false) => request<SeriesSummary[]>('GET', '/shoko/catalog?refresh=' + refresh),
    folderMatches: (refresh = false) => request<{ matches: Record<string, FolderMatch>; fileLookupFailed: boolean }>('GET', '/shoko/folder-map?byPath=true&refresh=' + refresh),
    saveFolderMatch: (path: string, shokoId: number | null) => request<{ ok: boolean }>('PUT', '/shoko/folder-map', { path, shokoId }),
    shokoFolderMap: () => request<Record<string, { shokoId: number; name: string; posterUrl?: string }>>('GET', '/shoko/folder-map'),

    activity: (attention = false, kind = '', before = 0, limit = 50) =>
      request<Activity[]>('GET', `/activity?attention=${attention}&kind=${kind}&before=${before}&limit=${limit}`),
    dismiss: (id: number) => request<boolean>('POST', '/activity/dismiss', { id }),
    gaps: (refresh = false) => request<Gap[]>('GET', '/shoko/gaps?refresh=' + refresh),
    review: (refresh = false) => request<ShokoReview[]>('GET', '/shoko/review?refresh=' + refresh),
    importStatus: () => request<ImportState>('GET', '/shoko/import'),
    importFiles: () => request<boolean>('POST', '/shoko/import'),
    correct: (file: ShokoReview, action: 'assign' | 'rescan', series?: number, episode?: number) =>
      request<boolean>('POST', '/shoko/correct', { id: file.id, revision: file.revision, action, series, episode }),
    control: (hash: string, action: 'pause' | 'resume') => request<boolean>('POST', '/qbit/control', { hash, action }),
    actOnMatch: ({ id, status }: Pick<RSSMatch, 'id' | 'status'>, action: 'approve' | 'retry' | 'dismiss') =>
      request<boolean>('POST', '/rss/matches/action', { id, status, action }),

    // RSS Rules
    testRSSRule: (rule: Partial<RSSRule>) => request<Decision[]>('POST', '/rss/rules/test', rule),
    listRSSRules: () => request<RSSRule[]>('GET', '/rss/rules'),
    getRSSRule: (id: number) => request<RSSRule>('GET', `/rss/rule?id=${id}`),
    createRSSRule: (rule: Omit<RSSRule, 'id' | 'createdAt' | 'lastCheck' | 'matchCount'>) => request<RSSRule>('POST', '/rss/rules', rule),
    updateRSSRule: (rule: RSSRule) => request<RSSRule>('PUT', '/rss/rules', rule),
    deleteRSSRule: (id: number) => request<{ ok: boolean }>('DELETE', '/rss/rules', { id }),
    toggleRSSRule: (id: number, enabled: boolean) => request<{ ok: boolean }>('POST', '/rss/rules/toggle', { id, enabled }),
    listRSSMatches: (ruleId?: number, limit?: number) => request<RSSMatch[]>('GET', `/rss/matches?${ruleId ? `ruleId=${ruleId}&` : ''}${limit ? `limit=${limit}` : ''}`),
    clearRSSMatches: (ruleId: number) => request<{ ok: boolean }>('DELETE', '/rss/matches', { ruleId }),
    rssPollNow: () => request<{ ok: boolean }>('POST', '/rss/poll'),
  }
}
