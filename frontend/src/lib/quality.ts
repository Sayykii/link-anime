import type { QualityProfile, SeriesSummary, ShokoReview } from './types'
import { placement, seasonCode } from './episodes'
import { episodeSearchTitle } from './identity'
import { fileRelease, language, type Property, type Release } from './release'

export const defaultProfile: QualityProfile = {
  minimum: 1080, groups: [], codecs: [], sources: [], audio: [], dual: false,
}

function normalize(value: string) {
  return value.trim().toLowerCase()
}

export function preferences(profiles: Record<number, QualityProfile>, series: number) {
  return profiles[series] ?? profiles[0] ?? defaultProfile
}

// Unknown values are reported separately and never count as a failed rule.
// Codecs and sources are alternatives. All requested audio languages matter.
export function assess(release: Release, profile: QualityProfile) {
  const { lines, group, codec, source, audio, dual, media, inferred } = release
  const reasons: string[] = []
  const unknown: string[] = []
  const estimated = new Set<Property>()
  function mismatch(key: Property, reason: string) {
    reasons.push(reason)
    if (inferred.has(key)) estimated.add(key)
  }
  if (media.corrupted) reasons.push('Marked corrupted by Shoko')
  if (media.deprecated) reasons.push('Superseded release')
  if (profile.minimum) {
    if (!lines) unknown.push('resolution')
    else if (lines < profile.minimum) mismatch('resolution', lines + 'p below ' + profile.minimum + 'p')
  }
  function check(field: 'group' | 'source' | 'codec', wanted: string[], value?: string, alternate?: string) {
    if (!wanted.length) return 0
    const rank = wanted.findIndex(item => [value, alternate].some(v => v && normalize(item) === normalize(v)))
    if (rank >= 0) return rank
    if (!value || field === 'source' && value === 'WEB' && wanted.some(s => s.startsWith('WEB'))) unknown.push(field)
    else mismatch(field, value + ' · prefer ' + wanted.join(' or '))
    return wanted.length
  }
  const priority = check('group', profile.groups, group, media.groupName)
  check('codec', profile.codecs, codec)
  check('source', profile.sources, source, source?.startsWith('WEB') ? 'WEB' : undefined)
  const missing = profile.audio.filter(lang => !audio.some(a => normalize(a) === normalize(language(lang))))
  if (missing.length) {
    if (!audio.length || media.unknownAudio || inferred.has('audio')) unknown.push('audio')
    else mismatch('audio', 'Missing ' + missing.join(', ') + ' audio')
  }
  if (profile.dual && !dual) {
    if (dual === false) mismatch('audio', 'One audio language · prefer dual audio')
    else if (!unknown.includes('audio')) unknown.push('audio')
  }
  return { reasons, unknown, priority, inferred: estimated.size > 0 }
}

type Match = ShokoReview['matches'][number]
export interface Version {
  file: ShokoReview
  release: Release
  fit: ReturnType<typeof assess>
}
export interface QualityEpisode {
  key: string
  series: number
  name: string
  poster?: string
  ref: Match
  label: string
  query: string
  versions: Version[]
  best: Version
  profile: QualityProfile
  upgrade: boolean
}

export function releaseQuery(name: string, ref: Match, movie: boolean) {
  const pos = placement(ref.placements)
  const regular = !ref.type || ref.type === 'Episode'
  if (regular && movie) return { label: 'Film', query: name }
  if (ref.number == null) return { label: 'Episode #' + ref.episode, query: name }
  if (!regular) {
    const label = ref.type + ' ' + ref.number
    return { label, query: name + ' ' + label }
  }
  const code = pos ? seasonCode(pos) : String(ref.number).padStart(2, '0')
  return { label: pos ? code : 'E' + code, query: episodeSearchTitle(name, pos?.SeasonNumber) + ' ' + code }
}

function rank(a: Version, b: Version) {
  const x = a.fit, y = b.fit
  return (x.reasons.length + x.unknown.length) - (y.reasons.length + y.unknown.length)
    || x.reasons.length - y.reasons.length || x.priority - y.priority
    || a.file.id - b.file.id
}

export function qualityEpisodes(files: ShokoReview[], catalog: SeriesSummary[], profiles: Record<number, QualityProfile>) {
  const titles = new Map(catalog.map(s => [s.id, s]))
  const grouped = new Map<string, QualityEpisode>()
  for (const file of files) {
    if (file.status !== 'recognized' || !file.id) continue
    const release = fileRelease(file)
    for (const ref of file.matches) {
      const key = ref.series + '/' + ref.episode
      const profile = preferences(profiles, ref.series)
      const version = { file, release, fit: assess(release, profile) }
      const existing = grouped.get(key)
      if (existing) {
        if (!existing.versions.some(v => v.file.id === file.id)) existing.versions.push(version)
        continue
      }
      const title = titles.get(ref.series)
      const name = title?.name || ref.name || 'Series #' + ref.series
      grouped.set(key, {
        key, series: ref.series, ref, profile, name, poster: title?.posterUrl,
        ...releaseQuery(name, ref, title?.type === 'Movie'),
        versions: [version], best: version, upgrade: false,
      })
    }
  }
  for (const entry of grouped.values()) {
    entry.versions.sort(rank)
    const preferred = entry.versions.find(v => v.file.id === entry.ref.keep)
    entry.best = preferred ?? entry.versions[0]!
    // Only recommend a search if every version has a known shortfall.
    // A user-selected release can still be compared with the others.
    entry.upgrade = entry.versions.every(v => v.fit.reasons.length > 0)
  }
  const { compare } = new Intl.Collator(undefined, { numeric: true })
  return [...grouped.values()].sort((a, b) => compare(a.name, b.name) ||
    a.series - b.series || compare(a.label, b.label))
}

export function canUnlink(v: Version) {
  const f = v.file
  return f.linkStatus === 'linked' && !!f.linkId && !!f.revision && !!f.source && f.locations === 1 && f.matches.length === 1
}
