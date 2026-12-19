import type { DownloadItem, Show, ReleaseMapping, LinkRequest } from '@/lib/types'

/**
 * One source in a link batch, together with the destination the user has
 * chosen (or that was prefilled from the release name).
 */
export interface BatchRow {
  source: DownloadItem
  type: 'series' | 'movie'
  name: string
  season: number
  match?: 'Saved' | 'Library' | 'Filename' | 'Manual' | 'Ambiguous'
  remember?: boolean
  seasonMap?: Record<number, number>
  /** Parser output, kept so "use detected values" can restore it. */
  detectedType: 'series' | 'movie'
  detectedName: string
  detectedSeason: number | null
  /** Season numbers detected from subdirectories; empty for flat sources. */
  multiSeasons: number[]
}

export type BatchRowStatus = 'ready' | 'needs-name' | 'multi-season' | 'already-linked' | 'partial'

/**
 * Series is the anime-biased default. A single loose video without episode
 * or season markers is assumed to be a movie.
 */
export function inferType(source: DownloadItem, detectedSeason: number | null, isEpisode: boolean): 'series' | 'movie' {
  const hasSeasonDirs = (source.seasons?.length ?? 0) > 0
  if (!isEpisode && !source.isDir && source.videoCount === 1 && detectedSeason === null && !hasSeasonDirs) {
    return 'movie'
  }
  return 'series'
}

/** The directory a row will link into. Mirrors internal/linker/linker.go. */
export function rowDestination(row: BatchRow, mediaDir: string, moviesDir: string, shows: Show[] = []): string {
  if (row.type === 'movie') return `${moviesDir}/${row.name}`
  // A season pack is linked into the show root; the season field does not apply.
  if (row.multiSeasons.length) return `${mediaDir}/${row.name}`
  const defaultPath = `${mediaDir}/${row.name}/Season ${row.season}`
  const seasons = shows.find(show => show.name === row.name)?.seasons ?? []
  const matches = seasons.filter(season => season.number === row.season)
  return matches.find(season => season.path === defaultPath)?.path ?? matches[0]?.path ?? defaultPath
}

export function rowStatus(row: BatchRow): BatchRowStatus {
  if (!row.name.trim()) return 'needs-name'
  if (row.source.linked) return row.source.linkedCount < row.source.videoCount ? 'partial' : 'already-linked'
  if (row.type === 'series' && row.multiSeasons.length) return 'multi-season'
  return 'ready'
}

function normalize(value: string) {
  return value.normalize('NFKC').toLowerCase().replace(/[^\p{L}\p{N}]+/gu, '')
}

function withoutYear(name: string) {
  return name.replace(/\s*\((?:19|20)\d{2}\)$/, '')
}

function releaseKind(item: DownloadItem) {
  return item.seasons.length ? 'pack' : inferType(item, item.parsed.season, item.parsed.isEpisode)
}

export function sameRelease(a: DownloadItem, b: DownloadItem) {
  return releaseKind(a) === releaseKind(b) && a.parsed.name.toLowerCase() === b.parsed.name.toLowerCase() && a.parsed.season === b.parsed.season
}

export function mappingFor(source: DownloadItem, saved: ReleaseMapping[]) {
  return saved.find(m => m.sourceKind === releaseKind(source) && m.title === source.parsed.name.toLowerCase() && m.sourceSeason === (source.parsed.season ?? -1))
}

export function suggestDestination(source: DownloadItem, shows: Show[], movies: string[], saved: ReleaseMapping[]): BatchRow {
  const { name, season, isEpisode } = source.parsed
  const type = inferType(source, season, isEpisode)
  const row: BatchRow = {
    source, type, name: name || source.name, season: season ?? 1, multiSeasons: source.seasons,
    detectedType: type, detectedName: name || source.name, detectedSeason: season, match: 'Filename',
  }
  const remembered = mappingFor(source, saved)
  if (remembered) {
    return { ...row, type: remembered.type, name: remembered.name, season: remembered.season,
      seasonMap: { ...remembered.seasonMap }, match: 'Saved' }
  }

  // Never pick a sequel by a partial title. Prefer an exact folder name,
  // then punctuation variants, then an unambiguous year-qualified title.
  const key = normalize(name)
  if (!key) return row
  const titles = type === 'series' ? shows.map(s => s.name) : movies
  let matches = titles.filter(title => title === name)
  if (!matches.length) matches = titles.filter(title => normalize(title) === key)
  if (!matches.length && withoutYear(name) === name) matches = titles.filter(title => normalize(withoutYear(title)) === key)
  if (matches.length > 1) return { ...row, match: 'Ambiguous' }
  if (!matches.length) return row

  row.name = matches[0]!
  row.match = 'Library'
  if (type === 'series' && season == null && !source.seasons.length) {
    const seasons = shows.find(s => s.name === row.name)?.seasons.filter(s => s.number > 0) ?? []
    if (seasons.length === 1) row.season = seasons[0]!.number
  }
  return row
}

export function requestFor(row: BatchRow): LinkRequest {
  const pack = row.type === 'series' && row.multiSeasons.length > 0
  return {
    source: row.source.name, name: row.name, type: row.type, dryRun: false,
    season: row.type === 'series' && !pack ? row.season : 0,
    seasonMap: pack ? row.seasonMap : undefined, remember: !!row.remember,
  }
}
