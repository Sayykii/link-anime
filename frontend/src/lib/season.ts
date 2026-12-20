import { episodeDiscovery, releaseHash, type Candidate, type SearchContext } from './discovery'
import { episodeState } from './episodes'
import {
  episodeSearchTitle,
  identify,
  parseIdentity,
  seriesTarget,
  titleKey,
  titleWithoutYear,
  type Target,
} from './identity'
import type { NyaaResult, SeriesSummary, ShokoEpisode } from './types'

export const queueLimit = 100
export const padded = (n: number) => String(n).padStart(2, '0')
export interface EpisodeSlot {
  key: string
  number: number
  season?: number
  episode?: number
  series?: number
  target: Target
  owned?: boolean
  upcoming?: boolean
  reason?: string
}

export function code(slot: Pick<EpisodeSlot, 'season' | 'number'>) {
  return (slot.season ? 'S' + padded(slot.season) : '') + 'E' + padded(slot.number)
}

export function episodeSlots(show: SeriesSummary, episodes: ShokoEpisode[]) {
  if (show.type === 'Movie') return []
  const slots = new Map<string, EpisodeSlot>()
  for (const ep of episodes) {
    const meta = ep.AniDB
    if (ep.IsHidden || ep.IDs.ParentSeries !== show.id || !ep.IDs.ID || meta?.Type !== 'Episode') continue
    const target = seriesTarget(show, { number: meta.EpisodeNumber, type: meta.Type, placements: ep.TMDB?.Episodes })
    const number = target.seasonal ?? target.number
    if (!number || target.season === 0) continue
    const key = (target.season ?? 0) + '/' + number
    const other = slots.get(key)
    if (other) {
      other.reason = 'Multiple Shoko episodes share this number'
      continue
    }
    const state = episodeState(meta.AirDate)
    slots.set(key, {
      key,
      number,
      season: target.season,
      target,
      series: show.id,
      episode: ep.IDs.ID,
      owned: ep.Size > 0,
      upcoming: state === 'Upcoming',
      reason: target.multiple ? 'Check the season placements' : state === 'Undated' ? 'Unknown air date' : undefined,
    })
  }
  return [...slots.values()].sort((a, b) => (a.season ?? Infinity) - (b.season ?? Infinity) || a.number - b.number)
}

export function validRange(first: number, last: number) {
  return (
    Number.isInteger(first) &&
    Number.isInteger(last) &&
    first > 0 &&
    last <= 9999 &&
    last >= first &&
    last - first < queueLimit
  )
}

// Without Shoko we can only use numbers the user explicitly requested.
// In particular an unnumbered season must never imply an absolute offset.
export function episodeRange(base: Target, season: number | undefined, first: number, last: number): EpisodeSlot[] {
  if (!validRange(first, last) || (season != null && (!Number.isInteger(season) || season < 1 || season > 99)))
    return []
  return Array.from({ length: last - first + 1 }, (_, i) => {
    const number = first + i
    return {
      key: (season ?? 1) + '/' + number,
      number,
      season,
      target: {
        name: base.name,
        aliases: base.aliases,
        season,
        seasonal: season ? number : undefined,
        number: season && season > 1 ? undefined : number,
        type: 'Episode',
      },
    }
  })
}

export interface Choice {
  slot: EpisodeSlot
  row: Candidate
}
export interface EpisodePlan {
  slot: EpisodeSlot
  status: 'owned' | 'transfer' | 'pending' | 'local' | 'upcoming' | 'missing' | 'ready' | 'review'
  reason: string
  choices: Candidate[]
  review: Candidate[]
}

function fast(row: Candidate) {
  const link = row.result.magnet
  return (
    row.suitable &&
    !row.current &&
    !!row.hash &&
    row.result.seeders > 0 &&
    (/^https:\/\/nyaa\.si\/download\/[1-9]\d*\.torrent$/.test(link) ||
      (/^magnet:\?/i.test(link) && releaseHash({ ...row.result, infoHash: '' }) === row.hash))
  )
}

function numbers(slot: EpisodeSlot) {
  return new Set([slot.number, slot.target.number].filter((n): n is number => !!n))
}

export function quickChoices(rows: Candidate[], context: SearchContext) {
  const available: Choice[] = []
  const seen = new Set<string>()
  for (const row of rows) {
    if (!fast(row) || seen.has(row.hash)) continue
    const { number, season, special } = parseIdentity(row.result.title)
    if (!number || special || season === 0) continue
    const slot = row.slot ?? (!context.slots ? episodeRange(context.target, season, number, number)[0] : undefined)
    if (!slot || identify(row.result.title, slot.target).kind !== 'match') continue
    seen.add(row.hash)
    available.push({ slot, row })
  }
  return available
}

// The discovery list is in preference order. Only take the first eligible
// release per position, regardless of how the user sorted the visible rows.
export function rangeChoices(list: Choice[], season: number | undefined, first: number, last: number) {
  if (!validRange(first, last)) return []
  const picked = new Map<number, Choice>()
  for (const choice of list) {
    const { slot } = choice
    if (slot.season === season && slot.number >= first && slot.number <= last && !picked.has(slot.number))
      picked.set(slot.number, choice)
  }
  return [...picked.values()].sort((a, b) => a.slot.number - b.slot.number)
}

export const groupName = (row: Candidate) => row.release.group?.trim() || 'Unknown group'
const groupKey = (row: Candidate) => groupName(row).toLowerCase()

// Saved preferences and verified guide evidence outrank consistency. Among
// equivalent candidates prefer groups covering more of the season. Count a
// group once per slot, even if it published several encodes of that episode.
function preferConsistency(plan: EpisodePlan[]) {
  const coverage = new Map<string, { count: number; seeds: number; first: number }>()
  for (const item of plan) {
    const strongest = new Map<string, number>()
    for (const row of item.choices) {
      if (!row.release.group) continue
      const key = groupKey(row)
      strongest.set(key, Math.max(strongest.get(key) ?? 0, row.result.seeders))
    }
    for (const [group, seeds] of strongest) {
      const stat = coverage.get(group) ?? { count: 0, seeds: 0, first: coverage.size }
      stat.count++
      stat.seeds += seeds
      coverage.set(group, stat)
    }
  }
  for (const item of plan) {
    const original = item.choices[0]
    item.choices.sort((a, b) => {
      for (let i = 0; i < 3; i++) {
        const d = a.orderByPreference[i]! - b.orderByPreference[i]!
        if (d) return d
      }
      const x = coverage.get(groupKey(a)),
        y = coverage.get(groupKey(b))
      const difference = (y?.count ?? 0) - (x?.count ?? 0)
      if (difference || !x || !y || x.count < 2) return difference
      return y.seeds - x.seeds || x.first - y.first
    })
    const best = item.choices[0]
    if (original && best && best !== original) {
      original.recommended = false
      best.recommended = true
      best.explanation = 'Keeps this season with one group when possible'
    }
  }
}

export function planEpisodes(slots: EpisodeSlot[], results: NyaaResult[], context: SearchContext): EpisodePlan[] {
  const index = episodeDiscovery(results, context)
  const byNumber = new Map<number, NyaaResult[]>()
  const seen = new Set<string>()
  for (const item of results) {
    const { number } = parseIdentity(item.title)
    const key = releaseHash(item) || item.magnet
    if (!number || (key && seen.has(key))) continue
    seen.add(key)
    if (!byNumber.has(number)) byNumber.set(number, [])
    byNumber.get(number)!.push(item)
  }
  const plan = slots.map((slot): EpisodePlan => {
    const base = { slot, choices: [], review: [] }
    if (slot.owned) return { ...base, status: 'owned', reason: 'In library' }
    if (slot.upcoming) return { ...base, status: 'upcoming', reason: 'Not yet aired' }
    const existing = index.existing(slot.target)
    if (existing) return { ...base, ...existing }
    const candidates = [...numbers(slot)].flatMap((n) => byNumber.get(n) ?? [])
    const matches = index
      .rank(candidates, slot.target)
      .filter((r) => r.identity.kind === 'match' || r.identity.kind === 'ambiguous')
    if (matches.some((r) => r.current)) return { ...base, status: 'owned', reason: 'In library' }
    if (slot.reason) return { ...base, status: 'review', reason: slot.reason, review: matches }
    if (!matches.length) return { ...base, status: 'missing', reason: 'No matching release' }
    const choices = matches.filter((r) => r.identity.kind === 'match' && fast(r))
    const review = matches.filter((r) => !choices.includes(r))
    const top = review[0]
    const reason =
      top &&
      (top.blocked ||
        (top.identity.kind === 'ambiguous' && top.identity.reason) ||
        top.warnings[0] ||
        top.fit.reasons[0] ||
        (top.fit.unknown.length && 'Unknown ' + top.fit.unknown.join(', ')))
    return {
      slot,
      choices,
      review,
      status: choices.length ? 'ready' : 'review',
      reason: choices.length ? '' : reason || 'Verify this release',
    }
  })
  preferConsistency(plan)
  return plan
}

export function chooseEpisodes(plan: EpisodePlan[], group: string, overrides: ReadonlyMap<string, string>) {
  const chosen: Choice[] = []
  const seen = new Set<string>()
  for (const { slot, choices } of plan) {
    const override = overrides.get(slot.key)
    const row = choices.find((c) =>
      override != null ? c.hash === override : !group || groupKey(c) === group.toLowerCase()
    )
    if (row && !seen.has(row.hash)) {
      chosen.push({ slot, row })
      seen.add(row.hash)
    }
  }
  return chosen
}

export function gapQueries(plan: EpisodePlan[], group = '', searched?: string) {
  const hint = searched ? parseIdentity(searched, true) : undefined
  const primary: string[] = []
  const fallback: string[] = []
  for (const { slot, status, choices } of plan) {
    const unavailable = status === 'ready' && group && !choices.some((c) => groupKey(c) === group.toLowerCase())
    if (slot.reason || (status !== 'missing' && status !== 'review' && !unavailable)) continue
    // A season the user searched for may guide another lookup, but it
    // must never change the placement used to approve the result.
    let season = slot.season
    if (!season && hint?.season && !hint.conflicting && !hint.pack && !hint.special) {
      const base = titleWithoutYear(slot.target.name)
      if (base && titleKey(hint.name) === titleKey(base)) season = hint.season
    }
    const name = episodeSearchTitle(slot.target.name, season)
    primary.push(name + ' ' + (season ? code({ season, number: slot.number }) : padded(slot.number)))
    // Try all explicit positions first. Only try an absolute number supplied
    // by Shoko when the season search found no candidate at all.
    const n = slot.target.number
    if (status === 'missing' && slot.episode && slot.season && n && (slot.season === 1 || n !== slot.number))
      fallback.push(name + ' ' + padded(n))
  }
  return [...primary, ...fallback]
}

export function summarizeEpisodes(values: number[]) {
  const list = [...new Set(values)].sort((a, b) => a - b)
  const labels: string[] = []
  for (let i = 0; i < list.length; i++) {
    const start = list[i]!
    while (list[i + 1] === list[i]! + 1) i++
    labels.push(padded(start) + (start === list[i] ? '' : '–' + padded(list[i]!)))
  }
  return labels.join(', ')
}

export function sizeTotal(sizes: string[]) {
  let total = 0,
    unknown = 0
  for (const size of sizes) {
    const m = size.trim().match(/^(\d+(?:\.\d+)?)\s*([kmgt]?)(i?)b$/i)
    if (!m || !Number(m[1])) {
      unknown++
      continue
    }
    const power = ' kmgt'.indexOf(m[2]!.toLowerCase())
    total += Number(m[1]) * (m[3] ? 1024 : 1000) ** power
  }
  if (!total) return 'Size unknown'
  const unit = Math.max(0, Math.min(4, Math.floor(Math.log2(total) / 10)))
  return (
    (total / 1024 ** unit).toFixed(unit ? 2 : 0) +
    ' ' +
    ['B', 'KiB', 'MiB', 'GiB', 'TiB'][unit] +
    (unknown ? ' + ' + unknown + ' unknown' : '')
  )
}
