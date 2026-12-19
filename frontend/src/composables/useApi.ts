import { backupFileKind, type Backup, type BackupOverview, type Policy, type RecoveryEvent, type RestorePreview } from '@/lib/backups'
import type { QualityProfile, ReleaseChoice, SeriesExtras, Decision, Activity, Gap, ShokoReview, ImportState, LinkBatch, HistoryFile, HealthReport, RepairRequest, RepairPlan, ReleaseMapping, SeriesSummary, FolderMatch, LinkRequest, LinkResult, LibraryStats, Show, Movie, DownloadItem, HistoryEntry, ParseResult, Settings, TorrentStatus, NyaaResult, RSSRule, RSSMatch, UnlinkPreview, ShokoSeries, ShokoEpisode, ShokoDashboard } from '@/lib/types'

export class ApiError extends Error {
  status: number
  constructor(message: string, status: number) {
    super(message)
    this.status = status
  }
}

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  const opts: RequestInit = {
    method,
    headers: { 'Content-Type': 'application/json' },
    credentials: 'include',
  }
  if (typeof File !== 'undefined' && body instanceof File) {
    opts.headers = { 'Content-Type': backupFileKind(body.name) === 'configuration' ? 'application/json' : 'application/zip' }
    opts.body = body
  } else if (body !== undefined) {
    opts.body = JSON.stringify(body)
  }

  const resp = await fetch(`/api${path}`, opts)

  if (resp.status === 401) {
    // Redirect to login if unauthorized
    if (window.location.pathname !== '/login') {
      window.location.href = '/login'
    }
    throw new ApiError('Unauthorized', 401)
  }

  if (resp.status === 413) throw new ApiError('File too large. Check the upload limit on the server and proxy.', 413)
  const data = await resp.json()

  if (!resp.ok) {
    throw new ApiError(data.error || 'Request failed', resp.status)
  }

  return data as T
}

function releasePreview({ id, linkId, path, source, revision }: ShokoReview) {
  return { id, linkId, path, source, revision }
}

export function useApi() {
  return {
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
    rssPaused: () => request<boolean>('GET', '/recovery/paused'),
    resumeRSS: () => request<boolean>('POST', '/recovery/resume', { confirm: true }),

    // Auth
    login: (password: string) => request<{ ok: boolean }>('POST', '/auth/login', { password }),
    logout: () => request<{ ok: boolean }>('POST', '/auth/logout'),
    checkAuth: () => request<{ authenticated: boolean }>('GET', '/auth/check'),

    // Library
    getShows: () => request<Show[]>('GET', '/library/shows'),
    getMovies: () => request<Movie[]>('GET', '/library/movies'),
    getStats: () => request<LibraryStats>('GET', '/library/stats'),

    // Downloads
    getDownloads: () => request<DownloadItem[]>('GET', '/downloads'),
    parseRelease: (name: string) => request<ParseResult>('GET', `/downloads/parse?name=${encodeURIComponent(name)}`),

    // Link operations
    link: (req: LinkRequest) => request<LinkResult>('POST', '/link', req),
    linkPreview: (req: LinkRequest) => request<LinkResult>('POST', '/link/preview', req),
    unlinkPreview: (path: string) => request<UnlinkPreview>('GET', `/link/unlink/preview?path=${encodeURIComponent(path)}`),
    unlink: (path: string, force = false) => request<LinkResult>('DELETE', '/link/unlink', { path, force }),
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

    // Nyaa
    searchNyaa: (q: string, filter?: string) => request<NyaaResult[]>('GET', `/nyaa/search?q=${encodeURIComponent(q)}${filter ? `&filter=${filter}` : ''}`),

    // Shoko
    shokoScan: () => request<{ ok: boolean }>('POST', '/shoko/scan'),
    testShoko: ({ shokoUrl, shokoApiKey }: Settings) => request<{ version: string }>('POST', '/shoko/test', { shokoUrl, shokoApiKey }),
    shokoDashboard: () => request<ShokoDashboard>('GET', '/shoko/dashboard'),
    shokoSeries: (page = 1, pageSize = 50) => request<{ series: ShokoSeries[]; total: number }>('GET', `/shoko/series?page=${page}&pageSize=${pageSize}`),
    shokoSeriesSearch: (q: string) => request<ShokoSeries[]>('GET', `/shoko/series/search?q=${encodeURIComponent(q)}`),
    shokoSeriesDetail: (id: number) => request<ShokoSeries>('GET', `/shoko/series/${id}`),
    seriesExtras: (id: number) => request<SeriesExtras>('GET', `/shoko/series/${id}/extras`),
    qualityProfiles: () => request<Record<number, QualityProfile>>('GET', '/library/quality/profiles'),
    saveQualityProfile: (series: number, profile: QualityProfile | null) =>
      request<QualityProfile | null>('PUT', '/library/quality/profiles/' + series, profile),
    chooseRelease: (choice: ReleaseChoice) => request<boolean>('PUT', '/library/quality/choice', choice),
    unlinkRelease: (series: number, episode: number, keep: ShokoReview, remove: ShokoReview) =>
      request<boolean>('POST', '/library/quality/unlink', {
        series, episode, keep: releasePreview(keep), remove: releasePreview(remove),
      }),
    inspection: (refresh = false) => request<ShokoReview[]>('GET', '/library/inspection?refresh=' + refresh),
    shokoSeriesEpisodes: (id: number, includeMissing = true) => request<ShokoEpisode[]>('GET', `/shoko/series/${id}/episodes?includeMissing=${includeMissing}&allTypes=true`),
    catalog: (refresh = false) => request<SeriesSummary[]>('GET', '/shoko/catalog?refresh=' + refresh),
    folderMatches: (refresh = false) => request<{ matches: Record<string, FolderMatch>; fileLookupFailed: boolean }>('GET', '/shoko/folder-map?byPath=true&refresh=' + refresh),
    saveFolderMatch: (path: string, shokoId: number | null) => request<{ ok: boolean }>('PUT', '/shoko/folder-map', { path, shokoId }),
    shokoFolderMap: () => request<Record<string, { shokoId: number; name: string; posterUrl?: string }>>('GET', '/shoko/folder-map'),

    activity: (attention = false, kind = '', before = 0, limit = 50) =>
      request<Activity[]>('GET', `/activity?attention=${attention}&kind=${kind}&before=${before}&limit=${limit}`),
    dismiss: (id: number) => request<boolean>('POST', '/activity/dismiss', { id }),
    gaps: () => request<Gap[]>('GET', '/shoko/gaps'),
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
