import { expect, test } from 'bun:test'
import { alternateTitles, collectionIndex, coverage, filesForEpisodes, problem, titleMatches, unidentified } from '../src/lib/collection'
import { episodeCode, episodeGroups, episodeQuery, indexTransfers, placement } from '../src/lib/episodes'
import type { SeasonEpisode, SeriesSummary, ShokoEpisode, ShokoReview, ShokoSeries, Show, TorrentStatus } from '../src/lib/types'

const position = { ShowID: 8, SeasonNumber: 2, EpisodeNumber: 1 }

function episode(id: number, number: number, positions: SeasonEpisode[] = [], type = 'Episode') {
  return {
    IDs: { ID: id }, Size: id === 1 ? 1 : 0, AniDB: { Type: type, EpisodeNumber: number }, TMDB: { Episodes: positions },
  } as ShokoEpisode
}

test('seasonal and absolute numbers stay distinct, with fallback on ambiguous or hidden placements', () => {
  const multiple = [position, { ...position, EpisodeNumber: 2 }]
  expect(placement(multiple)).toBeUndefined()
  expect(placement([position, { ...position, ShowID: 12 }])).toBeUndefined()
  expect(placement([position, { ...position, EpisodeNumber: 2, IsHidden: true }])).toEqual(position)
  expect(placement([{ ...position, IsHidden: true }])).toBeUndefined()
  expect(episodeCode(episode(1, 21, [position]))).toBe('S02E01')
  expect(episodeCode(episode(1, 21, multiple))).toBe('E21')
  expect(episodeCode(episode(1, 1, [position], 'Special'))).toBe('Special 1')
})

test('season totals leave out hidden episodes and separate specials, credits, movies and unmapped episodes', () => {
  const eps = [
    episode(2, 22, [{ ...position, EpisodeNumber: 2 }]), episode(3, 1, [], 'Special'),
    { ...episode(4, 23, [position]), IsHidden: true }, episode(1, 21, [position]),
    episode(5, 24), episode(6, 1, [], 'Credits'), episode(7, 1, [{ ...position, SeasonNumber: 1 }]),
  ]
  const groups = episodeGroups(eps)
  expect(groups.map(g => [g.name, g.local, g.list.length])).toEqual([
    ['Season 1', 0, 1], ['Season 2', 1, 2], ['Other episodes', 0, 1], ['Specials', 0, 1], ['Credits', 0, 1],
  ])
  expect(groups[1]!.list.map(ep => ep.IDs.ID)).toEqual([1, 2])
  expect(episodeGroups([episode(5, 1), { ...episode(2, 2, [position]), IsHidden: true }])[0]!.name).toBe('Episodes')
  expect(episodeGroups([episode(1, 1)], true)[0]!.name).toBe('Movie')
  expect(coverage(3, 0)).toBe(0)
  expect(coverage(11, 10)).toBe(100)
  expect(coverage(1, 4)).toBe(25)
})

test('Nyaa queries use the available numbering system and never give films a made-up episode', () => {
  const ep = episode(1, 21, [position])
  expect(episodeQuery('Harbor', ep, false).query.q).toBe('Harbor S02E01')
  expect(episodeQuery('Harbor', episode(2, 21), false).query.q).toBe('Harbor 21')
  expect(episodeQuery('Harbor', episode(3, 1, [position], 'Special'), false).query.q).toBe('Harbor Special 1')
  expect(episodeQuery('Harbor', ep, true).query.q).toBe('Harbor')
})

test('transfers disambiguate explicit seasons and retain absolute release numbers', () => {
  const s1 = { name: 'Harbor.S01E01.mkv' } as TorrentStatus
  const s2 = { name: 'Harbor S02E01.mkv' } as TorrentStatus
  const absolute = { name: '[Group] Harbor - 21.mkv' } as TorrentStatus
  expect(indexTransfers([{ name: 'Harbor S02E01-S02E12.mkv' } as TorrentStatus])('Harbor', 21, '', position)).toBeUndefined()
  expect(indexTransfers([s1])('Harbor', 1, '', position)).toBeUndefined()
  expect(indexTransfers([s1])('Harbor', 1)).toBe(s1)
  expect(indexTransfers([s1, s2])('Harbor', 21, '', position)).toBe(s2)
  expect(indexTransfers([absolute])('Harbor', 21, '', position)).toBe(absolute)
  expect(indexTransfers([absolute])('Harbor', 1, '', position)).toBeUndefined()
})

const folder: Show = {
  path: '/media/Blue', name: 'Blue', looseFiles: [], episodes: 3,
  seasons: [{ number: 2, path: '/media/Blue/Season 2', episodes: 2, files: [] }],
}
const file: ShokoReview = {
  id: 1, locations: 1, path: folder.path + '/Season 2/Blue - 24.mkv', status: 'recognized',
  matches: [{ name: 'Blue II', series: 2, episode: 50 }, { name: 'Blue II', series: 2, episode: 51 }],
}

test('season choices group library files but never fabricate a Shoko episode assignment', () => {
  const unrecognized: ShokoReview = { ...file, path: '/media/Blue/Season 2/pack/show-01.mkv', status: 'unrecognized', matches: [] }
  const duplicate: ShokoReview = { ...file, path: '/media/other.mkv', duplicates: [file.path] }
  const check: ShokoReview = { ...file, path: '/media/Blue/maybe.mkv', status: 'unverified' }
  const index = collectionIndex([folder], {
    [folder.path]: { shokoId: 1, name: 'Blue', source: 'manual' },
    [folder.seasons[0]!.path]: { shokoId: 2, name: 'Blue II', source: 'manual' },
  }, [file, unrecognized, duplicate, check])
  expect(index.foldersBySeries.get(2)).toEqual([folder])
  expect(index.filesBySeries.get(1)).toEqual([check])
  expect(index.filesByFolder.get(folder.path)).toEqual([file, unrecognized, check])
  const rows = index.filesBySeries.get(2)!
  expect(rows).toEqual([file, unrecognized, duplicate, check])
  const byEpisode = filesForEpisodes(2, rows)
  expect(byEpisode.get(50)).toEqual([file, duplicate])
  expect(byEpisode.get(51)).toEqual([file, duplicate])
  expect(byEpisode.size).toBe(2)
  expect(filesForEpisodes(1, rows).size).toBe(0)
  expect(rows.filter(unidentified)).toEqual([unrecognized, check])
  expect(rows.filter(problem)).toEqual([unrecognized, duplicate, check])
  expect(problem({ ...file, linkStatus: 'missing-source' })).toBe(true)
  expect(problem({ ...file, filenameSeason: 1 })).toBe(true)
  expect(problem({ ...file, filenameSeason: 1, seasonConfirmed: true })).toBe(false)
})

test('alternate titles prefer official names, avoid repeats and are searchable', () => {
  const series = { Name: 'Rain', AniDB: { Title: 'Ame', Titles: [
    { Name: 'Rain', Language: 'en', Type: 'Main' }, { Name: '雨天', Language: 'ja', Type: 'Synonym' },
    { Name: '雨', Language: 'ja', Type: 'Official' }, { Name: 'Ame', Language: 'x-jat', Type: 'Main' },
  ] } } as ShokoSeries
  expect(alternateTitles(series)).toEqual([{ name: 'Ame', label: 'Romaji' }, { name: '雨', label: 'Japanese' }])
  const title = { name: 'Rain', aliases: ['Ame', '雨'] } as SeriesSummary
  expect(titleMatches(title, '雨')).toBe(true)
  expect(titleMatches(title, 'ame')).toBe(true)
  expect(titleMatches(title, 'wind')).toBe(false)
})
