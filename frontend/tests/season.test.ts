import { expect, test } from 'bun:test'
import { fillGaps, mergeResults, seasonSearch } from '../src/lib/episodeSearch'
import { batchRequest } from '../src/lib/downloadQueue'
import { episodeSearch } from '../src/lib/episodes'
import { discover, type SearchContext } from '../src/lib/discovery'
import { queryTarget, seriesTarget } from '../src/lib/identity'
import { defaultProfile, releaseQuery } from '../src/lib/quality'
import {
  episodeRange,
  episodeSlots,
  planEpisodes,
  quickChoices,
  rangeChoices,
  sizeTotal,
  summarizeEpisodes,
  chooseEpisodes,
  gapQueries,
} from '../src/lib/season'
import type { NyaaResult, SeriesSummary, ShokoEpisode, TorrentStatus, RSSMatch } from '../src/lib/types'

const show: SeriesSummary = { id: 2, name: 'Rain', aliases: ['Ame'], local: 1, missing: 11, total: 12, watched: 0 }
const ctx: SearchContext = { target: seriesTarget(show), profile: defaultProfile }
function ep(n: number, season = 2, abs = n + 12, size = 0) {
  return {
    IDs: { ID: abs + 100, ParentSeries: 2, AniDB: abs },
    AniDB: { Type: 'Episode', EpisodeNumber: abs, AirDate: '2002-12-01' },
    Size: size,
    TMDB: { Episodes: season ? [{ ShowID: 1, SeasonNumber: season, EpisodeNumber: n }] : [] },
  } as ShokoEpisode
}
let next = 0
function hit(code: string, group = 'Wave', seeders = 5, quality = '1080p'): NyaaResult {
  next++
  return {
    title: '[' + group + '] Rain ' + code + ' [WEB ' + quality + ']',
    magnet: 'https://nyaa.si/download/' + next + '.torrent',
    infoHash: String(next).padStart(40, 'a'),
    size: '512 MiB',
    seeders,
    leechers: 0,
  }
}
const one = hit('S02E01'),
  two = hit('S02E02'),
  three = hit('S02E03')
const slots = episodeSlots(show, [ep(3), ep(1), ep(2)])
test('season positions are sorted, visible, unique and backed by real Shoko episode ids', () => {
  const hidden = { ...ep(4), IsHidden: true }
  const special = ep(5)
  special.AniDB!.Type = 'Special'
  const other = ep(6)
  other.IDs.ParentSeries = 9
  const multi = ep(7)
  multi.TMDB!.Episodes!.push(...ep(8).TMDB!.Episodes!)
  const list = episodeSlots(show, [ep(3), hidden, special, other, multi, ep(1), ep(1, 2, 99), ep(2), ep(44, 0, 44)])
  expect(list.filter((s) => s.season === 2).map((s) => s.number)).toEqual([1, 2, 3])
  expect(list.find((s) => s.number === 2)?.episode).toBe(114)
  expect(list.find((s) => s.number === 1)?.reason).toMatch(/multiple/i)
  expect(list.find((s) => s.number === 19)?.reason).toMatch(/placement/i)
  expect(list.find((s) => s.number === 44)?.season).toBeUndefined()
  expect(episodeSlots({ ...show, type: 'Movie' }, [ep(1)])).toHaveLength(0)
})
test('absolute and seasonal results compete for one slot, keeping consistent groups ahead of seed count', () => {
  const alt = hit('- 14', 'Orchid', 300)
  const plan = planEpisodes(slots, [alt, one, two, three, two], ctx)
  expect(plan.map((p) => p.status)).toEqual(['ready', 'ready', 'ready'])
  expect(plan[1]!.choices.map((c) => c.result)).toEqual([two, alt])
  const picked = chooseEpisodes(plan, 'Orchid', new Map([[slots[0]!.key, one.infoHash!]]))
  expect(picked.map((c) => c.row.result)).toEqual([one, alt])
  expect(chooseEpisodes(plan, 'Wave', new Map([[slots[0]!.key, '']])).map((c) => c.row.result)).toEqual([two, three])
  expect(chooseEpisodes(plan, '', new Map([[slots[0]!.key, 'disappeared']]))).toHaveLength(2)
})
test('quality profile, SeaDex picks and TRaSH tiers win before group coverage', () => {
  const alt = hit('S02E02', 'Orchid')
  const rows = [one, two, three, alt]
  const guides = { refreshing: false, sources: {}, tiers: { web: { orchid: 1, wave: 2 }, bd: {} }, matches: {} }
  const pick = (e: SearchContext) => planEpisodes(slots, rows, e)[1]!.choices[0]!.result
  expect(pick({ ...ctx, guides })).toBe(alt)
  expect(pick({ ...ctx, guides, profile: { ...defaultProfile, groups: ['Wave', 'Orchid'] } })).toBe(two)
  expect(
    pick({
      ...ctx,
      guides: {
        ...guides,
        anilist: 33,
        matches: { [two.infoHash!]: [{ hash: two.infoHash!, best: true, dual: false, anilist: 33, group: 'Wave' }] },
      },
    })
  ).toBe(two)
})
test('no fast path for ambiguity, wrong types, duplicates, unknown identifiers or missed preferences', () => {
  const results = [
    hit('- 01'),
    hit('S02E01-12'),
    hit('S02E01', 'Wave', 0),
    hit('S01E01'),
    hit('S02E01', 'Wave', 6, '720p'),
    hit('OVA 01'),
    { ...one, infoHash: '' },
    { ...one, magnet: 'https://example.org/a' },
  ]
  expect(quickChoices(discover(results, { ...ctx, slots }), { ...ctx, slots })).toHaveLength(0)
  const plan = planEpisodes(slots, results, ctx)
  expect(plan[0]!.status).toBe('review')
  expect(plan[0]!.choices).toHaveLength(0)
  expect(plan[0]!.review.length).toBeGreaterThan(0)
  expect(chooseEpisodes(plan, '', new Map())).toHaveLength(0)
  expect(planEpisodes(slots, [one], { ...ctx, unchecked: true })[0]!.choices).toHaveLength(0)
  expect(quickChoices(discover([one], { ...ctx, slots: [] }), { ...ctx, slots: [] })).toHaveLength(0)
  expect(quickChoices(discover([one], { ...ctx, slots }), { ...ctx, slots })[0]?.slot.episode).toBe(113)
})
test('existing, downloading, local, pending, hidden date and upcoming slots never trigger searches', () => {
  const upcoming = ep(5),
    undated = ep(6)
  upcoming.AniDB!.AirDate = '2999-01-01'
  undated.AniDB!.AirDate = '2021-08'
  const collection = episodeSlots(show, [ep(1, 2, 13, 1), ep(2), ep(3), ep(4), upcoming, undated, ep(7)])
  const plan = planEpisodes(collection, [one, two], {
    ...ctx,
    transfers: [
      {
        name: 'hash',
        hash: 'c'.repeat(40),
        releaseTitle: '[Alt] Ame - 14',
        state: 'downloading',
        progress: 0.2,
      } as TorrentStatus,
    ],
    local: ['[Alt] Rain S02E03.mkv'],
    pending: [{ status: 'pending', title: 'Rain S02E04' } as RSSMatch],
  })
  expect(plan.map((p) => p.status)).toEqual(['owned', 'transfer', 'local', 'pending', 'upcoming', 'review', 'missing'])
  expect(gapQueries(plan)).toEqual(['Rain S02E07', 'Rain 19'])
  expect(gapQueries(planEpisodes(slots, [one, two, three], ctx))).toEqual([])
})
test('ranges respect filters, rank once per episode, and never cross seasons', () => {
  const alt = hit('S02E02', 'Orchid', 44)
  const scope = { ...ctx, slots: [...slots, ...episodeSlots(show, [ep(3, 1, 3)])] }
  const list = quickChoices(discover([one, two, three, alt, hit('S01E03')], scope), scope)
  expect(rangeChoices(list, 2, 2, 3).map((c) => c.row.result)).toEqual([alt, three])
  expect(
    rangeChoices(
      list.filter((c) => c.row.result !== alt),
      2,
      2,
      3
    ).map((c) => c.row.result)
  ).toEqual([two, three])
  expect(rangeChoices(list, 2, 3, 1)).toHaveLength(0)
})
test('untracked searches require an explicit bounded range and never infer later seasons from a bare number', () => {
  const base = queryTarget('Rain')
  const range = episodeRange(base, 2, 1, 3)
  expect(episodeRange(base, 2, 0, 5)).toHaveLength(0)
  expect(episodeRange(base, 2, 1, 101)).toHaveLength(0)
  expect(planEpisodes(range, [hit('- 01'), two], ctx).map((p) => p.status)).toEqual(['review', 'ready', 'missing'])
  expect(quickChoices(discover([one, two, hit('- 01')], ctx), ctx)).toHaveLength(3)
  expect(quickChoices(discover([two], { ...ctx, target: queryTarget('Rain S02E01') }), ctx)).toHaveLength(0)
})
test('size estimates and compact ranges keep unknown sizes honest', () => {
  expect(sizeTotal(['1 GiB', '512 MiB', '?'])).toBe('1.50 GiB + 1 unknown')
  expect(sizeTotal(['1000 KB', '1 MB'])).toBe('1.91 MiB')
  expect(sizeTotal(['??'])).toBe('Size unknown')
  expect(summarizeEpisodes([6, 3, 4, 5, 8, 2, 4, 10, 11, 12])).toBe('02–06, 08, 10–12')
})

test('gap search rechecks coverage between calls, merges by hash, and leaves original results intact', async () => {
  let results = [one]
  const requests: string[] = []
  const seen = new Set<string>()
  const gaps = () => gapQueries(planEpisodes(slots, results, ctx))
  await fillGaps(
    gaps,
    seen,
    async (q) => {
      requests.push(q)
      results = mergeResults(results, [one, two, three, hit('S03E03'), hit('S02E03-12')], slots)
    },
    new AbortController().signal,
    0
  )
  expect(requests).toEqual(['Rain S02E02'])
  expect(results).toEqual([one, two, three])
  expect(gaps()).toHaveLength(0)
})
test('targeted searches are bounded, resumable, stop on a failure, and honor cancellation', async () => {
  const queries = Array.from({ length: 50 }, (_, i) => 'query ' + i)
  const seen = new Set<string>()
  const controller = new AbortController()
  await fillGaps(
    () => queries,
    seen,
    async () => {},
    controller.signal,
    0
  )
  expect(seen.size).toBe(24)
  await expect(
    fillGaps(
      () => queries,
      seen,
      async () => {
        throw new Error('offline')
      },
      controller.signal,
      0
    )
  ).rejects.toThrow('offline')
  expect(seen.size).toBe(24)
  const issued: string[] = []
  await fillGaps(
    () => queries,
    seen,
    async (q) => {
      issued.push(q)
      controller.abort()
    },
    controller.signal,
    0
  )
  expect(issued).toEqual(['query 24'])
})

test('search ranking uses Shoko positions and file counts even without a detailed inspection record', () => {
  const past = { ...ctx, slots: episodeSlots(show, [ep(1, 2, 13, 1), ep(2), ep(3)]) }
  const foreign = hit('S03E03', 'Wave', 100)
  const rows = discover([one, two, foreign], past)
  expect(rows[0]!.result).toBe(two)
  expect(rows.find((r) => r.result === one)!.warnings.join(' ')).toMatch(/in Shoko/i)
  expect(rows.filter((r) => r.suitable)).toHaveLength(1)
  const transfers = [
    { hash: 'b'.repeat(40), state: 'downloading', progress: 0.02, name: '[A] Rain - 14' } as TorrentStatus,
  ]
  expect(discover([two], { ...past, transfers })[0]!.suitable).toBeFalse()
})

test('two full-season groups stay consistent despite alternating per-episode seeder counts', () => {
  const mixed = [
    hit('S02E01', 'Wave', 1),
    hit('S02E02', 'Wave', 45),
    hit('S02E03', 'Wave', 40),
    hit('S02E01', 'Orchid', 8),
    hit('S02E02', 'Orchid', 4),
    hit('S02E03', 'Orchid', 4),
  ]
  const plan = planEpisodes(slots, mixed, ctx)
  expect(chooseEpisodes(plan, '', new Map()).map((c) => c.row.release.group)).toEqual(['Wave', 'Wave', 'Wave'])
  expect(plan[0]!.choices[0]!.recommended).toBeTrue()
  expect(plan[0]!.choices[0]!.explanation).toMatch(/season/i)
})
test('untracked season one and bare listings do not produce two selections for the same episode', () => {
  const results = [hit('- 01'), hit('S01E01', 'Orchid')]
  const choices = quickChoices(discover(results, ctx), ctx)
  expect(new Set(choices.map((c) => c.slot.key)).size).toBe(1)
})
test('duplicate hashes cannot cover two positions, and a pending exact hash prevents further hunting', () => {
  const same = { ...two, infoHash: one.infoHash }
  const plan = planEpisodes(slots, [one, same, three], {
    ...ctx,
    pending: [{ status: 'pending', infoHash: three.infoHash, title: 'Renamed file' } as RSSMatch],
  })
  expect(chooseEpisodes(plan, '', new Map())).toHaveLength(0)
  expect(plan[2]!.status).toBe('pending')
  expect(gapQueries(plan)).not.toContain('Rain S02E03')
})
test('a later season can use a verified absolute fallback without putting two seasons in one query', () => {
  const sequel = { ...show, name: 'Rain Season 2' }
  const missing = planEpisodes(episodeSlots(sequel, [ep(3), ep(4, 2, 4)]), [], { ...ctx, target: seriesTarget(sequel) })
  expect(gapQueries(missing)).toEqual(['Rain S02E03', 'Rain S02E04', 'Rain 15'])
})
test('only a verified later season can replace a year in a default series search', () => {
  const sequel = { ...show, name: 'Rain (2026)' }
  const target = seriesTarget(sequel)
  const slots = episodeSlots(sequel, [ep(1, 3), ep(2, 3)])
  const search = seasonSearch(target, slots)
  expect(search?.primary).toBe('Rain S03')
  expect(search?.alternatives).toEqual(['Rain 3rd Season', 'Rain Season 3', 'Rain'])
  expect(seasonSearch(slots[0]!.target)?.primary).toBe('Rain S03E01')
  expect(seasonSearch(slots[0]!.target)?.alternatives).toContain('Rain 3rd Season 01')
  expect(seasonSearch(target, [...slots, ...episodeSlots(sequel, [ep(3, 2)])])?.primary).toBeUndefined()
  expect(seasonSearch(target, [...slots, ...episodeSlots(sequel, [ep(3, 2)])], 2)?.primary).toBe('Rain S02')
  expect(seasonSearch(target, slots, 4)?.primary).toBeUndefined()
  expect(seasonSearch(target, episodeSlots(sequel, [ep(1, 3), ep(2, 0)]))?.primary).toBeUndefined()
  expect(seasonSearch(target, episodeSlots(sequel, [ep(1, 1)]))?.primary).toBeUndefined()
  expect(seasonSearch(target, [])?.alternatives).toEqual(['Rain'])
  expect(seasonSearch(seriesTarget({ ...sequel, aliases: ['Rain 3rd Season'] }), [])?.alternatives).toContain(
    'Rain 3rd Season'
  )
  expect(seasonSearch(seriesTarget({ ...sequel, type: 'Movie' }), slots)).toBeUndefined()
  expect(seasonSearch(seriesTarget(sequel, { type: 'Special', number: 1 }), slots)).toBeUndefined()
  for (const name of ['Rain', 'Rain 2026', 'Rain (Part 2)', 'Rain (2026) Final', 'Rain Season 2 (2026)']) {
    expect(seasonSearch(seriesTarget({ name }), slots), name).toBeUndefined()
  }
})
test('year-labeled seasons search by placement across Library, upgrade and Smart season without changing queue IDs', () => {
  const sequel = { ...show, name: 'Rain (2026)', aliases: [] }
  const episodes = [ep(1, 3, 1, 1), ep(2, 3, 2), ep(3, 3, 3), ep(4, 3, 28)]
  const slots = episodeSlots(sequel, episodes)
  const position = episodes[2]!.TMDB!.Episodes![0]!
  const ref = { series: sequel.id, episode: 103, number: 3, type: 'Episode', placements: [position] }
  expect(episodeSearch(sequel.name, 3, position).query.q).toBe('Rain S03E03')
  expect(releaseQuery(sequel.name, ref, false)).toEqual({ label: 'S03E03', query: 'Rain S03E03' })
  expect(releaseQuery(sequel.name, ref, true).query).toBe(sequel.name)
  expect(episodeSearch(sequel.name, 3).query.q).toBe('Rain (2026) 03')
  expect(episodeSearch(sequel.name, 3, { ...position, SeasonNumber: 1 }).query.q).toBe('Rain (2026) S01E03')
  const data = {
    ...ctx,
    target: queryTarget('Rain S03', sequel),
    slots,
    transfers: [
      { name: 'Rain 3rd Season - 02', hash: 'b'.repeat(40), state: 'downloading', progress: 0.1 } as TorrentStatus,
    ],
  }
  const results = [hit('S03E01'), hit('S03E02'), hit('S02E03'), hit('S03E03'), hit('- 04')]
  const plan = planEpisodes(slots, results, data)
  expect(plan.map((item) => item.status)).toEqual(['owned', 'transfer', 'ready', 'review'])
  expect(gapQueries(planEpisodes(slots, [], data))).toEqual(['Rain S03E03', 'Rain S03E04', 'Rain 28'])
  const quick = quickChoices(discover(results, data), data)
  expect(quick.map((c) => c.slot.episode)).toEqual([103])
  const batch = batchRequest(quick)
  expect([batch.name, batch.series, batch.items[0]?.season, batch.items[0]?.episode]).toEqual([
    'Rain (2026)',
    2,
    3,
    103,
  ])
})
test('a manually entered season or alias can guide searches but cannot supply a missing Shoko placement', () => {
  const result = hit('S03E01')
  for (const aliases of [[], ['Rain'], ['Rain 3rd Season']]) {
    const sequel = { ...show, name: 'Rain (2026)', aliases }
    const slots = episodeSlots(sequel, [ep(1, 0, 1), ep(2, 0, 2)])
    const data = { ...ctx, target: queryTarget('Rain S03', sequel), slots }
    const plan = planEpisodes(slots, [result], data)
    expect(quickChoices(discover([result], data), data)).toHaveLength(0)
    expect(plan.map((item) => item.status)).toEqual(['review', 'missing'])
    expect(chooseEpisodes(plan, '', new Map())).toHaveLength(0)
    expect(gapQueries(plan, '', 'Rain S03')).toEqual(['Rain S03E01', 'Rain S03E02'])
    expect(gapQueries(plan, '', 'Rain 3rd Season')).toEqual(['Rain S03E01', 'Rain S03E02'])
    expect(gapQueries(plan, '', 'Different show S03')).toEqual(['Rain (2026) 01', 'Rain (2026) 02'])
  }
})
test('a first-season result respects a bare episode already in transfers without a catalog match', () => {
  const first = hit('S01E01')
  const data = {
    ...ctx,
    transfers: [{ hash: 'b'.repeat(40), state: 'downloading', progress: 0.02, name: '[A] Rain - 01' } as TorrentStatus],
  }
  expect(quickChoices(discover([first], data), data)).toHaveLength(0)
})
test('undated episodes expose matching releases for individual review without selecting or searching automatically', () => {
  const uncertain = ep(1)
  uncertain.AniDB!.AirDate = '2025-03'
  const list = episodeSlots(show, [uncertain])
  const plan = planEpisodes(list, [one], { ...ctx, slots: list })
  expect(plan[0]?.status).toBe('review')
  expect(plan[0]?.review[0]?.hash).toBe(one.infoHash)
  expect(plan[0]?.choices).toHaveLength(0)
  expect(gapQueries(plan)).toHaveLength(0)
})
