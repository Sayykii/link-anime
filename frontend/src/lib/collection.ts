import { needsReview } from './repairs'
import type { FolderMatch, LibraryFolder, SeriesSummary, ShokoReview, ShokoSeries } from './types'

export function unidentified(file: ShokoReview) {
  return ['unrecognized', 'not-found', 'ambiguous', 'size-mismatch', 'unverified'].includes(file.status)
}

export function problem(file: ShokoReview) {
  return needsReview(file) || (file.filenameSeason != null && !file.seasonConfirmed) ||
    !!(file.linkStatus && !['linked', 'untracked'].includes(file.linkStatus))
}

function append<T, K>(map: Map<K, T[]>, key: K, value: T) {
  const values = map.get(key)
  if (values) values.push(value)
  else map.set(key, [value])
}

// A folder can hold several series and a multi-episode file can belong to
// several episodes. Only attach actual episode links using Shoko IDs.
export function collectionIndex(folders: LibraryFolder[], matches: Record<string, FolderMatch>, files: ShokoReview[]) {
  const foldersBySeries = new Map<number, LibraryFolder[]>()
  const filesBySeries = new Map<number, ShokoReview[]>()
  const filesByFolder = new Map<string, ShokoReview[]>()
  const directories = new Map<string, LibraryFolder>()
  const mapped = new Set<string>()
  for (const folder of folders) {
    const ids = new Set<number>()
    const paths = [folder.path, ...('seasons' in folder ? folder.seasons.map(s => s.path) : [])]
    for (const path of paths) {
      directories.set(path, folder)
      const id = matches[path]?.shokoId
      if (id) ids.add(id)
    }
    for (const id of ids) {
      mapped.add(folder.path)
      append(foldersBySeries, id, folder)
    }
  }

  for (const file of files) {
    let directory = file.path.slice(0, Math.max(0, file.path.lastIndexOf('/')))
    while (directory && !directories.has(directory)) {
      directory = directory.slice(0, Math.max(0, directory.lastIndexOf('/')))
    }
    const folder = directories.get(directory)
    const ids = new Set(file.matches.map(m => m.series))
    if (folder) {
      append(filesByFolder, folder.path, file)
      const match = matches[directory] ?? matches[folder.path]
      if (match?.shokoId) ids.add(match.shokoId)
    }
    if (file.expectedId) ids.add(file.expectedId)
    for (const id of ids) append(filesBySeries, id, file)
  }
  return { foldersBySeries, filesBySeries, filesByFolder, mapped }
}

export function filesForEpisodes(series: number, files: ShokoReview[]) {
  const byEpisode = new Map<number, ShokoReview[]>()
  for (const file of files) {
    if (file.status !== 'recognized' && file.status !== 'different') continue
    const ids = new Set(file.matches.filter(m => m.series === series).map(m => m.episode))
    for (const id of ids) append(byEpisode, id, file)
  }
  return byEpisode
}

export function titleMatches(series: SeriesSummary, term: string) {
  return [series.name, series.title, ...(series.aliases ?? [])].some(v => v?.toLowerCase().includes(term))
}

export function seriesType(type?: string) {
  return type === 'TVSeries' ? 'TV' : type?.replace(/([A-Z]+)([A-Z][a-z])/g, '$1 $2').replace(/([a-z])([A-Z])/g, '$1 $2') || 'Series'
}

export function coverage(local: number, total: number) {
  return total > 0 ? Math.min(100, Math.round(100 * local / total)) : 0
}

export function alternateTitles(series: ShokoSeries) {
  const seen = new Set([series.Name.trim().toLowerCase()])
  const alternatives: { label: string; name: string }[] = []
  function add(label: string, value?: string) {
    const name = value?.trim()
    if (!name || seen.has(name.toLowerCase())) return
    seen.add(name.toLowerCase())
    alternatives.push({ label, name })
  }
  const languages = { English: ['en', 'eng'], Romaji: ['x-jat', 'romaji'], Japanese: ['ja', 'jpn'] }
  for (const [label, codes] of Object.entries(languages)) {
    const matches = series.AniDB?.Titles?.filter(t => codes.includes(t.Language?.toLowerCase())) ?? []
    const choice = matches.find(t => /^(main|official)$/i.test(t.Type)) ?? matches.find(t => t.Preferred || t.Default) ?? matches[0]
    add(label, choice?.Name)
  }
  add('AniDB', series.AniDB?.Title)
  return alternatives
}

export function formattedAirDate(date?: string) {
  if (!date || date.length <= 4) return date
  const d = new Date(date)
  if (Number.isNaN(d.getTime())) return date
  return d.toLocaleDateString(undefined, {
    year: 'numeric', month: 'short', day: date.length === 7 ? undefined : 'numeric', timeZone: 'UTC',
  })
}

export function synopsis(text?: string) {
  return text?.replace(/<[^>]*>/g, '').replace(/`/g, "'").trim()
}
