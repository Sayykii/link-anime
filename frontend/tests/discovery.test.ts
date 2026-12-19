import { expect, test } from 'bun:test'
import { discover, groupTier, releaseHash, listingUrl } from '../src/lib/discovery'
import { seriesTarget } from '../src/lib/identity'
import { detectTitle } from '../src/lib/release'
import { defaultProfile, qualityEpisodes } from '../src/lib/quality'
import type { Guides, NyaaResult, SeriesSummary, ShokoReview, TorrentStatus, RSSMatch } from '../src/lib/types'

const show: SeriesSummary = { id: 2, name: 'Rain', local: 1, missing: 0, total: 1, watched: 0 }
const ref = {
  series: 2,
  episode: 11,
  number: 15,
  name: 'Rain',
  placements: [{ ShowID: 1, SeasonNumber: 2, EpisodeNumber: 3 }],
}
const preferred: ShokoReview = {
  id: 3,
  path: '[Blue] Rain - 15.mkv',
  quality: { height: 720, codec: 'H264' },
  matches: [ref],
  locations: 1,
  status: 'recognized',
}
const current = qualityEpisodes([preferred], [show], {})[0]!
const target = seriesTarget(show, ref)
const a = 'a'.repeat(40),
  b = 'b'.repeat(40),
  c = 'c'.repeat(40)
const sea = { hash: a, anilist: 37, group: 'Poppy', best: true, dual: true }
const guides: Guides = {
  anilist: 37,
  refreshing: false,
  sources: {},
  matches: { [a]: [sea], [b]: [{ ...sea, hash: b, best: false }], [c]: [{ ...sea, hash: c, anilist: 22 }] },
  tiers: { web: { orchid: 1, poppy: 2 }, bd: { orchid: 4 } },
}
const ctx = { target, profile: defaultProfile, guides }
function item(title: string, infoHash = '', seeders = 5): NyaaResult {
  return { title, infoHash, magnet: 'https://nyaa.si/download/123.torrent', size: '500 MiB', seeders, leechers: 2 }
}
const best = item('[Poppy] Rain S02E03 [WEB 1080p HEVC]', a.toUpperCase())
const alt = item('[Poppy] Rain - 15 [1080p WEB]', b)
const tier = item('[Orchid] Rain S02E03 [1080p WEB]', '', 50)
const other = item('[Other] Rain - 15 [1080p WEB]', '', 2000)

test('ranking keeps identity, season packs, availability and a conflicting SeaDex title ahead of quality scoring', () => {
  const rows = discover(
    [
      item('Rain S01E03 [2160p]', a, 500),
      item('Rain S02E03-E15 [1080p]', b, 80),
      item('Rain - 03 [1080p]', a),
      item('Rain S02E03 [1080p]', c),
      { ...best, seeders: 0 },
      other,
    ],
    ctx
  )
  expect(rows[0]!.result).toBe(other)
  expect(rows.filter((x) => x.recommended)).toHaveLength(1)
  expect(rows.find((x) => x.result.infoHash === c)!.identity.kind).toBe('wrong')
  expect(rows.find((x) => !x.result.seeders)!.warnings.join(' ')).toContain('seeder')
  expect(
    discover(
      rows.slice(1).map((x) => x.result),
      ctx
    ).some((x) => x.recommended)
  ).toBeFalse()
})

test('verified pick, alternative, source tiers and manual preferences are separate signals', () => {
  const results = [other, tier, alt, best]
  const rows = discover(results, ctx)
  expect(rows.map((r) => r.result)).toEqual([best, alt, tier, other])
  expect(rows[0]!.pick?.best).toBeTrue()
  expect(rows[0]!.release.dual).toBeTrue()
  expect(rows[1]!.pick?.best).toBeFalse()
  expect(rows[2]!.pick).toBeUndefined()
  expect(rows[2]!.tier?.number).toBe(1)
  expect(rows[3]!.tier).toBeUndefined()
  const custom = discover(results, { ...ctx, profile: { ...defaultProfile, groups: ['Orchid', 'Poppy'] } })
  expect(custom[0]!.result).toBe(tier)
  expect(discover([item('[Poppy] Rain S02E03 [WEB 1080p]')], ctx)[0]!.pick).toBeUndefined()
  expect(discover([item('Rain S02E03 [720p]', a)], ctx)[0]!.recommended).toBeFalse()
  expect(discover([item('Rain S02E03')], ctx)[0]!.recommended).toBeFalse()
  expect(discover([best], { ...ctx, profile: { ...defaultProfile, audio: ['English'] } })[0]!.fit.unknown).toContain(
    'audio'
  )
})

test('guide lookups tolerate offline providers, require literal groups and never guess sources', () => {
  expect(groupTier(detectTitle('[Orchid] Rain [BluRay 1080p]'), guides)?.number).toBe(4)
  expect(groupTier(detectTitle('[ORCHID] Rain [WEB-DL 1080p]'), guides)?.number).toBe(1)
  expect(groupTier(detectTitle('[Orchid] Rain [1080p]'), guides)).toBeUndefined()
  expect(groupTier(detectTitle('[New-Orchid] Rain [WEB]'), guides)).toBeUndefined()
  expect(groupTier(detectTitle('[Orchid] Rain [WEB]'), { ...guides, tiers: { bd: null, web: null } })).toBeUndefined()
  expect(discover([best], { ...ctx, guides: undefined })[0]!.recommended).toBeTrue()
  expect(releaseHash({ ...best, infoHash: '', magnet: 'magnet:?xt=urn:btih:' + a })).toBe(a)
  expect(releaseHash({ ...best, infoHash: 'bad' })).toBe('')
})

test('same torrent is blocked, related episodes are warnings, and pending RSS decisions remain separate', () => {
  const exact = { hash: a, name: 'Renamed', state: 'uploading', progress: 1 } as TorrentStatus
  const related = { hash: c, name: 'Rain S02E03 [720p]', state: 'downloading', progress: 0.12 } as TorrentStatus
  const rows = discover([best, alt, tier], {
    ...ctx,
    transfers: [exact, related],
    pending: [{ infoHash: b, status: 'pending', title: alt.title, id: 42 } as RSSMatch],
  })
  expect(rows.find((x) => x.result === best)!.blocked).toContain('Downloaded')
  expect(rows.find((x) => x.result === alt)!.pending?.id).toBe(42)
  expect(rows.find((x) => x.result === tier)!.blocked).toBeFalsy()
  expect(rows.find((x) => x.result === tier)!.warnings.join(' ')).toContain('Downloading')
  expect(rows.some((x) => x.recommended)).toBeFalse()
  expect(discover([best], { ...ctx, transfers: [{ ...related, name: 'Rain S01E03' }] })[0]!.recommended).toBeTrue()
})

test('only a comparable episode can have a known upgrade, downgrade, or same filename hint', () => {
  const rows = discover(
    [best, item('Rain S02E03 [480p]'), item('Rain - 15'), item('Rain S01E03 [2160p]'), item(preferred.path)],
    { ...ctx, current }
  )
  expect(rows[0]!.change?.kind).toBe('upgrade')
  expect(rows[0]!.change?.reasons.join(' ')).toContain('720p')
  expect(rows.find((x) => x.result.title.includes('480p'))!.change?.kind).toBe('downgrade')
  expect(rows.find((x) => x.result.title === 'Rain - 15')!.change?.kind).toBe('unknown')
  expect(rows.find((x) => x.result.title.includes('S01E'))!.change).toBeUndefined()
  expect(rows.find((x) => x.result.title === preferred.path)!.warnings.join(' ')).toContain('filename')
  const broad = discover([best], { ...ctx, target: seriesTarget(show), library: [current] })
  expect(broad[0]!.current?.best.file.id).toBe(3)
  expect(
    discover([item('Rain - 15 [720p]')], { ...ctx, current, profile: { ...defaultProfile, minimum: 720 } })[0]!
      .recommended
  ).toBeFalse()
})

test('broad searches keep ambiguous existing copies out of recommendations and preserve cross-number transfer warnings', () => {
  const another = { ...current, key: '2/12', ref: { ...current.ref, episode: 12 } }
  const wide = { ...ctx, target: seriesTarget(show), library: [current, another] }
  const conflict = discover([best], wide)[0]!
  expect(conflict.current).toBeUndefined()
  expect(conflict.recommended).toBeFalse()
  expect(conflict.warnings.join(' ')).toContain('Shoko')
  const absolute = { hash: c, name: '[Poppy] Rain - 15 [720p]', progress: 0.2, state: 'downloading' } as TorrentStatus
  expect(discover([best], { ...wide, library: [current], transfers: [absolute] })[0]!.warnings.join(' ')).toContain(
    'Downloading'
  )
  expect(
    discover([best], {
      ...ctx,
      pending: [{ status: 'pending', title: absolute.name, infoHash: c } as RSSMatch],
    })[0]!.warnings.join(' ')
  ).toContain('approval')
})

test('personal source and codec preferences beat a higher resolution and a source tier when comparing upgrades', () => {
  const profile = { ...defaultProfile, minimum: 720, codecs: ['H.264'], sources: ['WEB'] }
  const v = { ...preferred, quality: { height: 720, codec: 'H264', source: 'Web' } }
  const entry = qualityEpisodes([v], [show], { 0: profile })[0]!
  const mixed = item('[Orchid] Rain - 15 [BD 1080p HEVC]')
  const row = discover([mixed], { ...ctx, profile, current: entry })[0]!
  expect(row.change?.kind).toBe('downgrade')
  expect(row.recommended).toBeFalse()
  expect(row.change?.reasons.join(' ')).toContain('source')
})

test('checking is distinct from downloaded, and a pending review does not give a new upload a best-match label', () => {
  const checking = { name: best.title, hash: a, progress: 1, state: 'checkingUP' } as TorrentStatus
  expect(discover([best], { ...ctx, transfers: [checking] })[0]!.blocked).toContain('Checking')
  const pending = { status: 'pending', title: best.title, infoHash: a } as RSSMatch
  expect(discover([tier], { ...ctx, pending: [pending] })[0]!.recommended).toBeFalse()
})

test('a possible later season or a split placement keeps a broad match in manual review', () => {
  const hidden = { ...current, ref: { ...current.ref, number: 3 } }
  const same = item('Rain - 03 [1080p WEB]')
  const cross = item('Rain S02E03 [1080p WEB]')
  const split = {
    ...current,
    ref: { ...ref, placements: [...ref.placements, { ...ref.placements[0]!, EpisodeNumber: 4 }] },
  }
  const context = { ...ctx, target: seriesTarget(show) }
  const candidate = discover([same], { ...context, library: [hidden] })[0]!
  expect(candidate.recommended).toBeFalse()
  expect(candidate.warnings.join(' ')).toContain('Shoko')
  expect(discover([cross], { ...context, library: [split] })[0]!.recommended).toBeFalse()
  expect(discover([item('Rain S01E03 [1080p]')], { ...context, library: [hidden] })[0]!.recommended).toBeTrue()
})

test('literal scene suffixes preserve the whole group after a technical tag', () => {
  const scene = detectTitle('Rain.S02E03.1080p.WEB-DL.H.264-Orchid.mkv')
  expect(groupTier(scene, guides)?.number).toBe(1)
  expect(detectTitle('Rain.S02E03.1080p.WEB-DL').group).toBeUndefined()
  expect(detectTitle('Rain - 15 -Orchid').group).toBeUndefined()
  expect(detectTitle('Rain.15.1080p.WEB-DL.HEVC-Blue-Orchid').group).toBe('Blue-Orchid')
  expect(groupTier(detectTitle('Rain.15.1080p.WEB-DL.HEVC-Blue-Orchid'), guides)).toBeUndefined()
  expect(detectTitle('[Orchid] Rain.15.1080p.WEB-DL.x264-Poppy.mkv').group).toBe('Orchid')
})

test('other categories and local submissions block repeat downloads before the live list catches up', () => {
  const submitted = new Set([a])
  const otherCategories = { [b]: { state: 'uploading', progress: 1 } }
  const next = item('Rain S02E04 [1080p]')
  const rows = discover([best, alt, tier, next], { ...ctx, target: seriesTarget(show), submitted, otherCategories })
  expect(rows.find((r) => r.result === best)!.blocked).toContain('Submitted')
  expect(rows.find((r) => r.result === alt)!.blocked).toContain('Downloaded')
  expect(rows.find((r) => r.result === tier)!.recommended).toBeFalse()
  expect(rows.find((r) => r.result === next)!.recommended).toBeTrue()
  expect(rows.filter((r) => r.recommended)).toHaveLength(1)
})

test('local downloads awaiting links warn without silently blocking or extending to the wrong season', () => {
  const local = ['[Other] Rain - 15 (720p).mkv']
  const result = discover([best], { ...ctx, local })[0]!
  expect(result.warnings.join(' ')).toContain('local download')
  expect(result.recommended).toBeFalse()
  expect(result.blocked).toBeFalsy()
  expect(discover([best], { ...ctx, local: ['Rain S01E03 (1080p).mkv'] })[0]!.recommended).toBeTrue()
})

test('review opens the Nyaa listing and never renders the download or a non-Nyaa URL as the details link', () => {
  expect(listingUrl(best)).toBe('https://nyaa.si/view/123')
  expect(listingUrl({ ...best, magnet: 'https://nyaa.si/view/158' })).toBe('https://nyaa.si/view/158')
  for (const magnet of [
    'https://nyaa.si.evil.invalid/download/123.torrent',
    'https://nyaa.si/download/123.torrent/bad',
    'javascript:foo',
    'magnet:?xt=urn:btih:' + a,
  ]) {
    expect(listingUrl({ ...best, magnet })).toBeUndefined()
  }
})

test('the first deciding factor explains a recommendation and ties keep Nyaa order', () => {
  const personal = { ...ctx, profile: { ...defaultProfile, groups: ['Orchid', 'Poppy'] } }
  expect(discover([best, tier], personal)[0]!.explanation).toContain('group list')
  expect(discover([best, alt], ctx)[0]!.explanation).toContain('SeaDex')
  expect(discover([tier, other], ctx)[0]!.explanation).toContain('tier')
  expect(discover([other, { ...other, seeders: 1000 }], ctx)[0]!.explanation).toContain('seeders')
  expect(discover([best, best], ctx)[0]!.explanation).toContain('Nyaa order')
})

test('pending approvals use both episode numbers and include movie titles or identical pack names without a hash', () => {
  const film = item('[Blue] Rain [BD 1080p]')
  const movie = seriesTarget({ ...show, type: 'Movie' })
  const waiting = (title: string) => ({ title, status: 'pending', infoHash: '' }) as RSSMatch
  const pending = [waiting('[Other] Rain [1080p]')]
  expect(discover([film], { ...ctx, target: movie, pending })[0]!.warnings.join(' ')).toContain('approval')
  const pack = item('Rain S02 [BD 1080p]')
  expect(discover([pack], { ...ctx, pending: [waiting(pack.title)] })[0]!.warnings.join(' ')).toContain('approval')
  expect(discover([best], { ...ctx, pending: [waiting('Rain - 15 [1080p]')] })[0]!.recommended).toBeFalse()
  expect(discover([best], { ...ctx, pending: [waiting('Rain S01E03 [1080p]')] })[0]!.recommended).toBeTrue()
})
