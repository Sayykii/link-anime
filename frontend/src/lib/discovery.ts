import { identify, parseIdentity, type Target } from './identity'
import { placement, transferLabel } from './episodes'
import { assess, type QualityEpisode } from './quality'
import { basename, detectTitle, type Release } from './release'
import type { EpisodeSlot } from './season'
import type { Guides, NyaaResult, QualityProfile, RSSMatch, TorrentStatus, TransferMatches } from './types'

export interface SearchContext {
  target: Target
  profile: QualityProfile
  guides?: Guides
  current?: QualityEpisode
  slots?: EpisodeSlot[]
  library?: QualityEpisode[]
  pending?: RSSMatch[]
  transfers?: TorrentStatus[]
  otherCategories?: TransferMatches
  submitted?: ReadonlySet<string>
  reservations?: ReadonlyMap<string, { title: string; label: string }>
  local?: string[]
  unchecked?: boolean
}

export function releaseHash(result: NyaaResult) {
  const id = result.infoHash || result.magnet.match(/[?&]xt=urn:btih:([\da-f]+)(?=&|$)/i)?.[1] || ''
  return /^(?:[a-f\d]{40}|[a-f\d]{64})$/i.test(id) ? id.toLowerCase() : ''
}

export function listingUrl(result: NyaaResult) {
  const match = result.magnet.match(/^https:\/\/nyaa\.si\/(?:download\/(\d+)\.torrent|view\/(\d+))(?:\?.*)?$/)
  return match ? 'https://nyaa.si/view/' + (match[1] ?? match[2]) : undefined
}

export function groupTier(release: Release, guides?: Guides) {
  const name = release.group?.trim().toLowerCase()
  if (!name || !guides) return
  const source = release.source?.startsWith('WEB')
    ? 'web'
    : release.source === 'Blu-ray' || release.source === 'DVD'
      ? 'bd'
      : undefined
  if (!source) return
  const number = guides.tiers[source]?.[name]
  if (typeof number === 'number' && number > 0) return { number, source: source.toUpperCase() }
}

function lookupTarget(ctx: SearchContext, entry: QualityEpisode): Target {
  const p = placement(entry.ref.placements)
  return {
    ...ctx.target,
    type: entry.ref.type,
    number: entry.ref.number,
    season: p?.SeasonNumber,
    seasonal: p?.EpisodeNumber,
    unknownEpisode: entry.ref.number == null && !p,
    multiple: !p && !!entry.ref.placements?.length,
  }
}

// Use numbers only to narrow the candidates. Every surviving title still
// has to pass the series, season, episode type and numbering checks.
function indexEvidence(ctx: SearchContext, results: NyaaResult[]) {
  function bucket<T>() {
    const byNumber = new Map<number, T[]>()
    const all: T[] = []
    function add(item: T, ...numbers: (number | undefined)[]) {
      if (ctx.target.movie) all.push(item)
      for (const n of new Set(numbers)) {
        if (!n) continue
        if (!byNumber.has(n)) byNumber.set(n, [])
        byNumber.get(n)!.push(item)
      }
    }
    function get(n?: number) {
      return byNumber.get(n ?? 0) ?? []
    }
    function forTarget(target: Target) {
      if (target.movie) return all
      if (target.number == null || target.number === target.seasonal) return get(target.seasonal)
      if (target.seasonal == null) return get(target.number)
      return [...get(target.number), ...get(target.seasonal)]
    }
    return { add, get, forTarget }
  }
  const slots = bucket<EpisodeSlot>()
  for (const slot of ctx.slots ?? []) slots.add(slot, slot.number, slot.target.number)
  const copies = bucket<QualityEpisode>()
  for (const entry of ctx.library ?? []) {
    copies.add(
      entry,
      entry.ref.number,
      ...(entry.ref.placements ?? []).filter((p) => !p.IsHidden).map((p) => p.EpisodeNumber)
    )
  }
  const transfers = bucket<TorrentStatus>()
  const byHash = new Map<string, TorrentStatus>()
  const byTitle = new Map<string, TorrentStatus>()
  for (const t of ctx.transfers ?? []) {
    byHash.set(t.hash.toLowerCase(), t)
    byTitle.set(t.name, t)
    if (t.releaseTitle) byTitle.set(t.releaseTitle, t)
    transfers.add(t, parseIdentity(t.releaseTitle || t.name).number)
  }
  const waiting = new Map<string, RSSMatch>()
  const pendingTitles = new Set<string>()
  for (const match of ctx.pending ?? []) {
    if (match.status !== 'pending') continue
    if (match.infoHash) waiting.set(match.infoHash.toLowerCase(), match)
    pendingTitles.add(match.title)
  }
  const downloads = bucket<string>()
  const names = new Map<string, string>()
  const listings = new Map<string, string>()
  const conflicts = new Set<string>()
  for (const { title } of ctx.reservations?.values() ?? [])
    names.set(title, 'Another release is already in the download queue')
  for (const name of ctx.local ?? []) names.set(name, 'Possible local download awaiting a link')
  for (const result of results) {
    const hash = releaseHash(result)
    if (hash) {
      if (listings.has(hash) && listings.get(hash) !== result.title) conflicts.add(hash)
      listings.set(hash, result.title)
    }
    if (ctx.submitted?.has(hash || result.magnet) || ctx.otherCategories?.[hash] || byHash.has(hash)) {
      names.set(result.title, 'Another release of this episode may already be in qBittorrent')
    }
    if (waiting.has(hash)) pendingTitles.add(result.title)
  }
  const approvals = bucket<string>()
  for (const title of pendingTitles) approvals.add(title, parseIdentity(title).number)
  for (const name of names.keys()) downloads.add(name, parseIdentity(name).number)
  return { slots, copies, transfers, byHash, byTitle, approvals, pendingTitles, waiting, downloads, names, conflicts }
}

type Evidence = ReturnType<typeof indexEvidence>

function compare(entry: QualityEpisode, candidate: Release, profile: QualityProfile, guides?: Guides) {
  const current = entry.best.release
  const before = assess(current, profile)
  const after = assess(candidate, profile)
  const gains: string[] = []
  const losses: string[] = []
  if (current.lines && candidate.lines && current.lines !== candidate.lines) {
    const change = current.lines + 'p to ' + candidate.lines + 'p'
    if (candidate.lines > current.lines) gains.push(change)
    else losses.push(change)
  }
  if (current.group && candidate.group) {
    if (before.priority > after.priority) gains.push('Higher on your group list')
    if (before.priority < after.priority) losses.push('Lower on your group list')
    const a = groupTier(current, guides),
      b = groupTier(candidate, guides)
    if (a && b && a.source === b.source && before.priority === after.priority && a.number !== b.number) {
      const change = a.source + ' tier ' + a.number + ' to ' + b.number
      if (a.number > b.number) gains.push(change)
      else losses.push(change)
    }
  }
  if (profile.codecs.length && current.codec && candidate.codec) {
    const prefers = (codec: string) => profile.codecs.some((c) => c.toLowerCase() === codec.toLowerCase())
    if (prefers(candidate.codec) !== prefers(current.codec)) {
      if (prefers(candidate.codec)) gains.push('Preferred codec')
      else losses.push('Outside codec preferences')
    }
  }
  if (
    profile.sources.length &&
    current.source &&
    candidate.source &&
    !before.unknown.includes('source') &&
    !after.unknown.includes('source')
  ) {
    const prefers = (source: string) =>
      profile.sources.some((s) => s === source || (s === 'WEB' && source.startsWith('WEB')))
    if (prefers(candidate.source) !== prefers(current.source)) {
      if (prefers(candidate.source)) gains.push('Preferred source')
      else losses.push('Outside source preferences')
    }
  }
  if (current.dual === false && candidate.dual && profile.dual) gains.push('Dual audio requested')
  if (before.reasons.length && !after.reasons.length && !after.unknown.length && !gains.length)
    gains.push('Meets previously missed preferences')
  if (after.reasons.length && !before.reasons.length && !before.unknown.length && !losses.length)
    losses.push('Misses a current preference')
  const kind = losses.length
    ? 'downgrade'
    : gains.length
      ? 'upgrade'
      : !candidate.lines || !current.lines || after.unknown.length
        ? 'unknown'
        : 'similar'
  return { kind, reasons: [...losses, ...gains] }
}

function episodeTarget(target: Target, single: ReturnType<typeof parseIdentity>) {
  if (target.movie || target.number != null || target.seasonal != null) return target
  return {
    ...target,
    number: single.season == null || single.season === 1 ? single.number : undefined,
    season: single.season,
    seasonal: single.season == null ? undefined : single.number,
  }
}

function evaluate(result: NyaaResult, ctx: SearchContext, index: Evidence, order: number) {
  const hash = releaseHash(result)
  const { guides, profile } = ctx
  const hits = hash ? guides?.matches[hash] : undefined
  const pick = guides?.anilist
    ? hits?.find((p) => p.anilist === guides.anilist)
    : hits?.length === 1
      ? hits[0]
      : undefined
  let identity = identify(result.title, ctx.target)
  if (hits?.length && !pick)
    identity = guides?.anilist
      ? { kind: 'wrong', reason: 'SeaDex lists a different anime for this upload' }
      : { kind: 'ambiguous', reason: 'SeaDex lists several anime in this upload' }
  const exact = identity.kind === 'match' || identity.kind === 'series'
  const release = detectTitle(result.title)
  if (pick?.dual) release.dual = true
  if (pick && !release.group) release.group = pick.group
  const tier = groupTier(release, guides)
  const fit = assess(release, profile)
  const parsed = parseIdentity(result.title)
  const possible = ctx.target.movie ? ctx.library : index.copies.get(parsed.number)
  let uncertain = false
  const existing =
    exact && !ctx.current
      ? possible?.filter((entry) => {
          const match = identify(result.title, lookupTarget(ctx, entry))
          if (match.kind === 'ambiguous') uncertain = true
          return match.kind === 'match'
        })
      : undefined
  const current = exact ? (ctx.current ?? (!uncertain && existing?.length === 1 ? existing[0] : undefined)) : undefined
  const positions =
    ctx.slots && exact && !ctx.target.movie && !parsed.special
      ? index.slots.get(parsed.number).filter((slot) => identify(result.title, slot.target).kind === 'match')
      : undefined
  const slot = positions?.length === 1 ? positions[0] : undefined
  const target = current ? lookupTarget(ctx, current) : (slot?.target ?? episodeTarget(ctx.target, parsed))
  const change = current ? compare(current, release, profile, guides) : undefined
  const queued = hash ? (index.byHash.get(hash) ?? ctx.otherCategories?.[hash]) : undefined
  const pending = index.waiting.get(hash)
  const held = ctx.reservations?.get(hash)
  const blocked = queued
    ? transferLabel(queued) + ' in qBittorrent'
    : held
      ? held.label
      : ctx.submitted?.has(hash || result.magnet)
        ? 'Submitted to qBittorrent'
        : pending
          ? 'Awaiting RSS approval'
          : !result.magnet
            ? 'No download link'
            : ''
  const warnings: string[] = []
  if (index.conflicts.has(hash)) warnings.push('Conflicting titles for the same torrent')
  if (positions && !slot) warnings.push('No unique Shoko episode. Check the numbering.')
  if (slot?.owned && !current) warnings.push('Already in Shoko. File details unavailable.')
  if (slot?.upcoming) warnings.push('Not yet aired')
  if (slot?.reason) warnings.push(slot.reason)
  if (!result.seeders) warnings.push('No seeders reported')
  if (result.infoHash && !hash) warnings.push('Invalid torrent identifier')
  if (uncertain) warnings.push('Possible Shoko copy. Check episode numbering.')
  else if (existing && existing.length > 1) warnings.push('Multiple possible episodes in Shoko')
  if (
    !pending &&
    (index.pendingTitles.has(result.title) ||
      (exact && index.approvals.forTarget(target).some((title) => identify(title, target).kind === 'match')))
  ) {
    warnings.push('Another release may be awaiting RSS approval')
  }
  if (!queued) {
    const candidates = index.transfers.forTarget(target)
    const related =
      index.byTitle.get(result.title) ??
      (exact && candidates.find((t) => identify(t.releaseTitle || t.name, target).kind === 'match'))
    if (related) warnings.push(transferLabel(related) + ' · possible duplicate')
    else if (!blocked && index.names.size) {
      const local = index.downloads.forTarget(target)
      const name = index.names.has(result.title)
        ? result.title
        : exact && local.find((n) => identify(n, target).kind === 'match')
      if (name) warnings.push(index.names.get(name)!)
    }
  }
  if (
    current?.versions.some((v) =>
      [v.file.quality?.originalName, v.file.path, v.file.source].some(
        (p) => p && basename(p).toLowerCase() === result.title.toLowerCase()
      )
    )
  )
    warnings.push('Same filename in Shoko')
  if (pick?.tags?.length) warnings.push('SeaDex · ' + pick.tags.join(', '))
  if (pick && guides?.series?.incomplete) warnings.push('SeaDex review incomplete')
  const suitable =
    exact &&
    !blocked &&
    !warnings.length &&
    !fit.reasons.length &&
    !fit.unknown.length &&
    (!current || change?.kind === 'upgrade') &&
    !ctx.unchecked
  // A lexicographic sort keeps independent decisions understandable: no
  // quantity of seeders can turn a wrong episode into a better match.
  const orderByPreference = [
    fit.priority,
    pick?.best ? 0 : pick ? 1 : 2,
    tier ? (tier.source === 'BD' ? 0 : 8) + tier.number : 15,
    -result.seeders,
    order,
  ]
  const rank = [
    { match: 0, series: 0, pack: 1, ambiguous: 2, wrong: 3 }[identity.kind],
    Number(!suitable),
    Number(!!blocked),
    Number(!result.seeders),
    Number(!!warnings.length),
    Number(change?.kind === 'downgrade'),
    fit.reasons.length,
    fit.unknown.length,
    ...orderByPreference,
  ]
  return {
    result,
    slot,
    hash,
    release,
    identity,
    current,
    fit,
    tier,
    pick,
    warnings,
    change,
    pending,
    blocked,
    suitable,
    rank,
    orderByPreference,
    order,
    recommended: false,
    explanation: '',
  }
}

export type Candidate = ReturnType<typeof evaluate>

// A season can contain hundreds of episodes. Build the transfer, RSS and
// library indexes just once, even when there are no results for a slot.
export function episodeDiscovery(results: NyaaResult[], context: SearchContext) {
  const index = indexEvidence(context, results)
  function existing(target: Target) {
    const matches = (title: string) => identify(title, target).kind === 'match'
    const transfer = index.transfers.forTarget(target).find((t) => matches(t.releaseTitle || t.name))
    if (transfer) return { status: 'transfer', reason: transferLabel(transfer) + ' in qBittorrent' } as const
    const download = index.downloads.forTarget(target).find(matches)
    if (download) {
      const local = context.local?.includes(download)
      return { status: local ? 'local' : 'transfer', reason: index.names.get(download)! } as const
    }
    if (index.approvals.forTarget(target).some(matches))
      return { status: 'pending', reason: 'Awaiting RSS approval' } as const
  }
  function rank(items: NyaaResult[], target: Target) {
    return discover(items, { ...context, target, current: undefined }, index)
  }
  return { existing, rank }
}

export function discover(results: NyaaResult[], context: SearchContext, index = indexEvidence(context, results)) {
  const rows = results.map((item, i) => evaluate(item, context, index, i))
  rows.sort((a, b) => {
    for (let i = 0; i < a.rank.length; i++) {
      const diff = a.rank[i]! - b.rank[i]!
      if (diff) return diff
    }
    return 0
  })
  const [best, next] = rows.filter((row) => row.suitable)
  if (best) {
    best.recommended = true
    // Eligible releases have already passed the same identity and safety
    // checks. Explain the first preference that separated the top two.
    const reasons = [
      'Higher on your group list',
      'Preferred SeaDex listing',
      'Higher source tier',
      'More seeders',
      'Tied on quality and seeders. Kept Nyaa order',
    ]
    const difference = next ? best.orderByPreference.findIndex((v, i) => v !== next.orderByPreference[i]) : -1
    best.explanation = reasons[difference] ?? 'Only eligible result'
  }
  return rows
}
