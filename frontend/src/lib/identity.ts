import type { SeasonEpisode, SeriesSummary } from './types'

export interface EpisodeRef {
  number?: number
  type?: string
  placements?: SeasonEpisode[]
}

export interface Target {
  name: string
  aliases: string[]
  number?: number
  season?: number
  seasonal?: number
  type?: string
  movie?: boolean
  multiple?: boolean
  unknownEpisode?: boolean
}

export type MatchKind = 'match' | 'series' | 'pack' | 'ambiguous' | 'wrong'
export interface IdentityMatch {
  kind: MatchKind
  reason: string
}

export function titleKey(name: string) {
  return name
    .normalize('NFKC')
    .toLowerCase()
    .replace(/[^\p{L}\p{N}]+/gu, '')
}

type SeriesTitle = Pick<SeriesSummary, 'name' | 'title' | 'type' | 'aliases'>

function names(s: SeriesTitle) {
  return [...new Set([s.name, s.title, ...(s.aliases ?? [])].filter((n): n is string => !!n))]
}

const seasonMarker = /(?:^|\s)(?:s(?:eason)?\s*(\d{1,2})|(\d{1,2})(?:st|nd|rd|th)\s+season)(?=\s|$|e\d|[-+~–—])/i

// A year distinguishes catalog entries. Only use the shorter title in
// the scope of a later season, never as a global alias for the original.
export function titleWithoutYear(name: string) {
  const base = name.match(/^(.+?)\s+\((?:19|20)\d{2}\)$/)?.[1]
  return base && !seasonMarker.test(base) ? base : undefined
}

export function episodeSearchTitle(name: string, season?: number) {
  if (!season) return name
  const marker = name.match(seasonMarker)
  if (marker && Number(marker[1] ?? marker[2]) === season) return name.slice(0, marker.index).trim() || name
  return season > 1 ? (titleWithoutYear(name) ?? name) : name
}

const episodeMarker =
  /(?:^|\s)(?:s(\d{1,2})\s*e|e(?:p(?:isode)?)?\s*|[-–—]\s*|(?:special|sp|ova|oad)\s*)(\d{1,4})(?:v\d+)?(?=$|[\s\[\]()+&~–—-]|e\d)/gi
const seasonsPack = /\bs\d+\s*[-+~–—&]\s*s\d+/i
const packMarker =
  /\b(?:batch|complete|box set)\b|(?:^|[\s[(]|e)\d{1,4}(?:v\d+)?(?:[-~–—+&]\s*(?:s\d+)?(?:ep?|s)?|e)\s*\d{1,4}(?!\d|[pi]\b)/i
const extra = /\b(?:ncop|nced|op|ed|pv|trailer|creditless|credits|preview)(?:\s*\d+)?\b/i
const special = /\b(?:specials?|sp|ova|oad)(?=\b|\d)/i
const tech =
  /\s+(?:\d{3,4}[pi]|4k|BD(?:rip|remux|1080p)?|blu[ -]?ray|web(?:[ -]?dl|rip)?|HEVC|AVC|[xh]26[45]|AV1|dual audio|batch|complete)\b.*/i
const bare = /\s+(\d{1,4})(?:v\d+)?$/i
function episodeNumber(raw?: string) {
  const n = Number(raw)
  return n > 0 && (n < 1900 || n > 2099) ? n : undefined
}

// Read explicit episode markers before quality. Bare numbers can be part
// of a title, so only an editable query may use one to express intent.
export function parseIdentity(title: string, query = false) {
  const raw = title
    .normalize('NFKC')
    .replace(/\.(mkv|mp4|avi|m4v|webm|ts)$/i, '')
    .replace(/^\s*(?:\[[^\]]+\]\s*)+/, '')
    .replace(/_/g, ' ')
    .replace(/(?<!\d)\.|\.(?!\d)|\.(?=\d{3,4}[pi]\b)/g, ' ')
    .replace(/\s+/g, ' ')
    .trim()
  const markers = [...raw.matchAll(episodeMarker)]
  const first = markers[0]
  const season = raw.match(seasonMarker)
  const seasonNo = first?.[1] ?? season?.[1] ?? season?.[2]
  const seasons = seasonsPack.test(raw)
  const conflicting =
    !!seasonNo &&
    [...raw.matchAll(/\b(?:(?:season\s*|s)(\d{1,2})(?=e\d|\b)|(\d{1,2})(?:st|nd|rd|th)\s+season\b)/gi)].some(
      (match) => Number(match[1] ?? match[2]) !== Number(seasonNo)
    )
  const range =
    first && /^\s*[-–—~+&]\s*(?:s\d+)?(?:ep?)?\d+(?!\d|[pi]\b)/i.test(raw.slice(first.index! + first[0].length))
  const pack = seasons || !!range || packMarker.test(raw) || markers.length > 1 || (!!season && !first && !query)
  const kind = raw.match(special)
  const start = Math.min(
    first?.index ?? raw.length,
    season?.index ?? raw.length,
    kind?.index ?? raw.length,
    raw.match(packMarker)?.index ?? raw.length
  )
  let name = raw
    .slice(0, start)
    .replace(/\s*(?:\[|\((?!(?:19|20)\d{2}\))).*$/, '')
    .replace(tech, '')
    .replace(/\s*[-–—]+\s*$/, '')
    .trim()
  const suffix = query && !first && !season && name.match(bare)
  if (suffix && episodeNumber(suffix[1])) name = name.slice(0, suffix.index).trim()
  return {
    name,
    pack,
    conflicting,
    special: !!kind,
    extra: extra.test(raw),
    season: seasonNo && !seasons ? Number(seasonNo) : undefined,
    number: pack ? undefined : episodeNumber(first?.[2] ?? (suffix ? suffix[1] : undefined)),
  }
}

export function matchingSeries(query: string, catalog: SeriesSummary[]) {
  const exact = titleKey(query)
  const parsed = parseIdentity(query, true)
  const key = titleKey(parsed.name)
  const strong = catalog.filter((s) => names(s).some((n) => titleKey(n) === exact))
  if (strong.length) return strong
  if (!key) return []
  const hits: SeriesSummary[] = []
  const seasonal: SeriesSummary[] = []
  for (const show of catalog) {
    let matches = false
    const seasons = new Set<number>()
    for (const name of names(show)) {
      const marker = name.match(seasonMarker)
      if (marker) seasons.add(Number(marker[1] ?? marker[2]))
      if (titleKey(marker ? name.slice(0, marker.index) : name) === key) matches = true
    }
    if (!matches) continue
    if (parsed.season == null || !seasons.size) hits.push(show)
    else if (seasons.has(parsed.season)) seasonal.push(show)
  }
  return seasonal.length ? seasonal : hits
}

export function seriesTarget(s: SeriesTitle, ref?: EpisodeRef): Target {
  const positions = (ref?.placements ?? []).filter((p) => !p.IsHidden && p.SeasonNumber >= 0 && p.EpisodeNumber > 0)
  const pos = placement(positions)
  const regular = !ref?.type || ref.type === 'Episode'
  return {
    name: s.name,
    aliases: names(s),
    number: ref?.number,
    type: ref?.type,
    movie: s.type === 'Movie' && regular,
    unknownEpisode: !!ref && ref.number == null && !pos,
    season: regular ? pos?.SeasonNumber : undefined,
    seasonal: regular ? pos?.EpisodeNumber : undefined,
    multiple: positions.length > 0 && !pos,
  }
}

export function queryTarget(query: string, s?: SeriesSummary): Target {
  if (s && names(s).some((n) => titleKey(n) === titleKey(query))) return seriesTarget(s)
  const parsed = parseIdentity(query, true)
  const base = s ? seriesTarget(s) : { name: parsed.name, aliases: [parsed.name] }
  return {
    ...base,
    season: parsed.season,
    seasonal: parsed.season != null ? parsed.number : undefined,
    number: parsed.season == null ? parsed.number : undefined,
    type: parsed.special ? 'Special' : undefined,
  }
}

export function identify(title: string, target: Target): IdentityMatch {
  const item = parseIdentity(title)
  const key = titleKey(item.name)
  const names = target.aliases.map((alias) => {
    const season = alias.match(seasonMarker)
    return {
      key: titleKey(season ? alias.slice(0, season.index) : alias),
      season: season ? Number(season[1] ?? season[2]) : undefined,
    }
  })
  const hit = names.find((n) => n.key && n.key === key)
  const season = target.season ?? hit?.season
  const unclear = (reason: string): IdentityMatch => ({ kind: 'ambiguous', reason })
  const wrong = (reason: string): IdentityMatch => ({ kind: 'wrong', reason })
  const base = !target.movie && !item.special && titleWithoutYear(target.name)
  if (base && key && titleKey(base) === key) {
    // Even an exact season alias cannot verify an episode's placement.
    if (!target.season || (!hit && target.season === 1) || target.multiple)
      return unclear('Season placement unverified')
  } else if (!hit) {
    if (!item.name || !target.name || (!item.number && !item.pack)) return unclear('Check the title and episode number')
    return wrong('Different title or unlisted alias')
  }
  if (item.season != null && season != null && season !== item.season) return wrong('Different season')
  if (item.conflicting && !item.pack) return unclear('Conflicting season numbers')
  if (item.extra) return unclear('Possible credit, trailer or bonus video')
  if (item.pack) return { kind: 'pack', reason: 'Season or multi-episode pack. Check the full contents.' }
  if (target.type && !['Special', 'Episode'].includes(target.type)) return unclear('Verify the Shoko episode type')
  if (item.special !== !!(target.type && target.type !== 'Episode')) return wrong('Different episode type')
  if (target.movie)
    return item.number ? wrong('Episode instead of film') : { kind: 'match', reason: 'Film title matches' }
  if (target.unknownEpisode) return unclear('No verified episode number')
  if (target.number == null && target.seasonal == null) {
    if (season != null && item.season == null) return unclear('Season not specified')
    return item.number ? { kind: 'series', reason: 'Series title matches' } : unclear('No clear episode number')
  }
  if (!item.number) return unclear('No clear episode number')
  if (item.season != null) {
    if (target.multiple || (season == null && item.season !== 1)) return unclear('Season placement unverified')
    if (item.number !== (target.seasonal ?? target.number)) return wrong('Different episode')
    return { kind: 'match', reason: 'Season and episode match' }
  }
  if (
    target.number == null ||
    (season != null && season > 1 && (target.seasonal == null || target.seasonal === item.number))
  ) {
    return unclear('No season specified. Check absolute numbering.')
  }
  if (item.number !== target.number) return wrong('Different episode')
  return {
    kind: 'match',
    reason:
      target.seasonal && target.seasonal !== target.number
        ? 'Absolute episode number matches'
        : 'Episode number matches',
  }
}

// A single AniDB episode can span several TMDB episodes. Never choose the
// first placement arbitrarily or infer a season offset from the absolute ID.
export function placement(positions?: SeasonEpisode[]) {
  const visible = (positions ?? []).filter((p) => !p.IsHidden && p.SeasonNumber >= 0 && p.EpisodeNumber > 0)
  const first = visible[0]
  if (
    !first ||
    visible.some(
      (p) =>
        p.ShowID !== first.ShowID || p.SeasonNumber !== first.SeasonNumber || p.EpisodeNumber !== first.EpisodeNumber
    )
  )
    return
  return first
}
