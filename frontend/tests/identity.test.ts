import { expect, test } from 'bun:test'
import { identify, parseIdentity, matchingSeries, seriesTarget, queryTarget } from '../src/lib/identity'
import { indexTransfers } from '../src/lib/episodes'
import type { SeriesSummary, TorrentStatus } from '../src/lib/types'

const show: SeriesSummary = {
  id: 8,
  name: 'Little Bay',
  title: 'Komina',
  aliases: ['小さな湾'],
  total: 14,
  local: 8,
  missing: 6,
  watched: 3,
}
const p = { ShowID: 1, SeasonNumber: 2, EpisodeNumber: 3 }
const target = seriesTarget(show, { number: 15, type: 'Episode', placements: [p] })

test('season placement and actual absolute number both work without guessing offsets', () => {
  for (const name of [
    '[Wave] Little Bay S02E03 [1080p]',
    'Little.Bay.S02E03.1080p.mkv',
    'Komina Season 2 - 03v2 [720p]',
    '[A] 小さな湾 - 15 (WEB-DL)',
    'Little Bay 2nd Season - 03 [1080p]',
    'Little Bay - 015v2 [HEVC]',
  ]) {
    expect(identify(name, target).kind, name).toBe('match')
  }
  expect(identify('Little Bay S01E03', target).kind).toBe('wrong')
  expect(identify('Little Bay S02E15', target).kind).toBe('wrong')
  expect(identify('Little Bay - 03', target).kind).toBe('ambiguous')
  expect(identify('Little Bay - 16', target).kind).toBe('wrong')
  expect(identify('Little Bay Cruise S02E03', target).kind).toBe('wrong')
  expect(identify('Little Bay Special 15', target).kind).toBe('wrong')
})

test('incomplete placement evidence never guesses a later season', () => {
  const multiple = seriesTarget(show, { number: 15, placements: [p, { ...p, EpisodeNumber: 4 }] })
  expect(identify('Little Bay S02E03', multiple).kind).toBe('ambiguous')
  expect(identify('Little Bay - 15', multiple).kind).toBe('match')
  const later = seriesTarget(show, { number: 3, placements: [p] })
  expect(identify('Little Bay - 03', later).kind).toBe('ambiguous')
  expect(identify('Little Bay S02E03', seriesTarget(show, { number: 3 })).kind).toBe('ambiguous')
  expect(identify('Little Bay - 15', queryTarget('Little Bay S02E03')).kind).toBe('ambiguous')
  expect(identify('Little Bay S02E03', queryTarget('Little Bay S02E03')).kind).toBe('match')
})

test('packs and unclear titles never masquerade as an individual episode', () => {
  for (const suffix of [
    'S02E03-12',
    'S02E03~E05',
    'S02E03+04',
    'S02E03E04',
    'S02E03 & S02E04',
    '[01–12]',
    'S02 Complete',
    'Season 2 [BD]',
    '- 01 - 15 [1080p]',
    'Batch [1080p]',
    'S01-S03',
  ]) {
    expect(identify('Little Bay ' + suffix, target).kind, suffix).toBe('pack')
  }
  for (const suffix of ['[2026]', '- 15.5 [WEB]', '- 1080p', '[HEVC]', '15 [BD]', '- 15 (Special)']) {
    expect(identify('Little Bay ' + suffix, target).kind, suffix).not.toBe('match')
  }
  expect(identify('Little Bay S01E01-12', target).kind).toBe('wrong')
  expect(identify('Little Bay Special 3', seriesTarget(show, { type: 'Special', number: 3 })).kind).toBe('match')
  expect(identify('Little Bay - 03', seriesTarget(show, { type: 'Special', number: 3 })).kind).toBe('wrong')
  expect(identify('Little Bay [BD 1080p]', seriesTarget({ ...show, type: 'Movie' })).kind).toBe('match')
  expect(identify('Little Bay S01E01', seriesTarget({ ...show, type: 'Movie' })).kind).toBe('wrong')
})

test('an editable query binds to just one exact series and does not confuse a year or numbered title with an episode', () => {
  expect(matchingSeries('Komina S02E03', [show])).toEqual([show])
  expect(matchingSeries('Little Bay 15', [show])).toEqual([show])
  expect(matchingSeries('Little Bay 15', [show, { ...show, id: 9 }])).toHaveLength(2)
  expect(matchingSeries('Bay', [show])).toHaveLength(0)
  expect(queryTarget('Little Bay 2026').number).toBeUndefined()
  expect(queryTarget('Little Bay 1080p').number).toBeUndefined()
  expect(queryTarget('District 13', { ...show, name: 'District 13' }).number).toBeUndefined()
  expect(queryTarget('District 13 - 05', { ...show, name: 'District 13' }).number).toBe(5)
  expect(parseIdentity('86 - 05 [WEB]').name).toBe('86')
})

test('a later season without a distinct absolute number needs explicit evidence in transfer status', () => {
  const item = { name: '[Wave] Little Bay - 03 [1080p]', hash: 'a' } as TorrentStatus
  const find = indexTransfers([item])
  expect(find('Little Bay', 3, undefined, p)).toBeUndefined()
  expect(find('Little Bay', 3)).toBe(item)
  expect(indexTransfers([{ ...item, name: 'Little Bay S02E03+04' }])('Little Bay', 3, undefined, p)).toBeUndefined()
})

test('an ambiguous mapping or missing Shoko number cannot be promoted by an unrelated season or a credit', () => {
  expect(identify('Little Bay S02E03 NCOP', target).kind).not.toBe('match')
  expect(identify('Little Bay S02E03 - 04', target).kind).not.toBe('match')
  expect(identify('Little Bay S02E03 [Season 1]', target).kind).not.toBe('match')
  expect(identify('Little Bay S02E03 - Preview', target).kind).not.toBe('match')
  expect(identify('Little Bay Special 3', seriesTarget(show, { type: 'Credits', number: 3 })).kind).not.toBe('match')
  expect(identify('Little Bay S02E03', seriesTarget(show, { type: 'Episode' })).kind).toBe('ambiguous')
})

test('explicit seasons disambiguate catalog aliases and never inherit preferences from a different season', () => {
  const sequel = { ...show, id: 9, name: 'Little Bay Season 2', aliases: ['Little Bay'], title: undefined }
  const third = { ...show, id: 10, name: 'Little Bay 3rd Season', aliases: [], title: undefined }
  expect(matchingSeries('Little Bay S02E03', [show, sequel, third])).toEqual([sequel])
  expect(matchingSeries('Little Bay S03E02', [show, sequel, third])).toEqual([third])
  expect(matchingSeries('Little Bay S02E03', [third])).toHaveLength(0)
  expect(matchingSeries('Little Bay - 03', [show, sequel])).toEqual([show, sequel])
  expect(identify('Little Bay S01E03', seriesTarget(sequel)).kind).toBe('wrong')
})

test('credits, previews and conflicting seasons do not appear as regular episode downloads', () => {
  for (const name of ['Little Bay S02E03 NCOP', 'Little Bay Season 1 S02E03', 'Little Bay S02E03 (Preview)']) {
    expect(indexTransfers([{ name, hash: 'd' } as TorrentStatus])('Little Bay', 15, undefined, p), name).toBeUndefined()
  }
})

test('a year in the Shoko name can stand in for a verified later season only within that series', () => {
  const third = { ...show, name: 'Oshi no Ko (2026)', title: undefined, aliases: [] }
  const ref = { number: 1, type: 'Episode', placements: [{ ...p, SeasonNumber: 3, EpisodeNumber: 1 }] }
  const episode = seriesTarget(third, ref)
  expect(episode.name).toBe(third.name)
  for (const suffix of ['S03E01', 'S3 - 01', '3rd Season - 01', 'Season 3 - 01', '(2026) S03E01']) {
    expect(identify('[Wave] Oshi no Ko ' + suffix + ' [1080p]', episode).kind, suffix).toBe('match')
  }
  for (const suffix of ['S02E01', 'S03E02', '(2023) S03E01', '2nd Season S03E01', 'S03E01-12', '- 01', '- 25']) {
    expect(identify('Oshi no Ko ' + suffix, episode).kind, suffix).not.toBe('match')
  }
  expect(identify('Oshi no Ko - 25', seriesTarget(third, { ...ref, number: 25 })).kind).toBe('match')
  expect(identify('Oshi no Ko S03E01', seriesTarget(third, { number: 1 })).kind).toBe('ambiguous')
  expect(
    identify('Oshi no Ko S03E01', seriesTarget(third, { ...ref, placements: [...ref.placements, p] })).kind
  ).not.toBe('match')
  expect(
    identify(
      'Oshi no Ko S01E01',
      seriesTarget(third, { ...ref, placements: [{ ...ref.placements[0]!, SeasonNumber: 1 }] })
    ).kind
  ).not.toBe('match')
  expect(identify('Oshi no Ko', seriesTarget({ ...third, type: 'Movie' })).kind).not.toBe('match')
  const original = { ...third, id: 1, name: 'Oshi no Ko' }
  expect(matchingSeries('Oshi no Ko', [original, third])).toEqual([original])
  expect(matchingSeries('Oshi no Ko (2026) S03E01', [original, third])).toEqual([third])
})

test('a year-specific library entry sees only transfers from its own season', () => {
  const active = { name: '[Wave] Little Bay S02E03 [1080p]', hash: 'a' } as TorrentStatus
  const find = indexTransfers([active])
  expect(find('Little Bay (2026)', 3, undefined, p)).toBe(active)
  expect(find('Little Bay (2026)', 3, undefined, { ...p, SeasonNumber: 3 })).toBeUndefined()
  expect(find('Little Bay (2026)', 3)).toBeUndefined()
  const otherYear = { ...active, name: 'Little Bay (2024) S02E03' }
  expect(indexTransfers([otherYear])('Little Bay (2026)', 3, undefined, p)).toBeUndefined()
})
