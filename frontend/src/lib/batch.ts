import type { DownloadItem, Show } from '@/lib/types'

/**
 * One source in a link batch, together with the destination the user has
 * chosen (or that was prefilled from the release name).
 */
export interface BatchRow {
  source: DownloadItem
  type: 'series' | 'movie'
  name: string
  season: number
  /** Shoko series id, when the name was chosen from the existing-show list. */
  selectedShowId?: number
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

/** Human label for the season cell: a number, or a detected range. */
export function seasonLabel(row: BatchRow): string {
  if (!row.multiSeasons.length) return String(row.season)
  const min = Math.min(...row.multiSeasons)
  const max = Math.max(...row.multiSeasons)
  return min === max ? `S${min}` : `S${min}\u2013S${max}`
}

export function rowStatus(row: BatchRow): BatchRowStatus {
  if (!row.name.trim()) return 'needs-name'
  if (row.source.linked) return row.source.linkedCount < row.source.videoCount ? 'partial' : 'already-linked'
  if (row.type === 'series' && row.multiSeasons.length) return 'multi-season'
  return 'ready'
}

export function rowStatusLabel(status: BatchRowStatus): string {
  switch (status) {
    case 'needs-name': return 'Needs a name'
    case 'multi-season': return 'Season pack'
    case 'partial': return 'Partial'
    case 'already-linked': return 'Already linked'
    default: return 'Ready'
  }
}