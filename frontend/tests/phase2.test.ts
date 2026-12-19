import { expect, test } from 'bun:test'
import { mappingFor, requestFor, sameRelease, suggestDestination } from '../src/lib/batch'
import { groupHistory } from '../src/lib/history'
import type { DownloadItem, HistoryEntry, ReleaseMapping, Show } from '../src/lib/types'

const episode: DownloadItem = {
  name: 'New.Show - 04.mkv', path: '/dl/New.Show - 04.mkv', isDir: false,
  videoCount: 1, excludedVideos: 0, size: 100, linked: false, linkedCount: 0, seasons: [],
  parsed: { name: 'New.Show', isEpisode: true, season: null },
}
function show(name: string, seasons = [0, 3]): Show {
  const path = '/shows/' + name
  return { name, path, episodes: 0, looseFiles: [],
    seasons: seasons.map(number => ({ number, path: path + '/Season ' + number, episodes: 0, files: [] })) }
}

test('match punctuation and a unique year suffix, never a partial title or competing years', () => {
  const library = [show('New Show (2023)'), show('New Show II')]
  expect(suggestDestination(episode, library, [], [])).toMatchObject({ name: 'New Show (2023)', season: 3, match: 'Library' })
  expect(suggestDestination(episode, [show('New Show II')], [], []).match).toBe('Filename')
  library.push(show('New Show (2024)'))
  expect(suggestDestination(episode, library, [], []).match).toBe('Ambiguous')
  library.push(show('New Show'))
  expect(suggestDestination(episode, library, [], []).name).toBe('New Show')
  library.push(show('New.Show'))
  expect(suggestDestination(episode, library, [], []).name).toBe('New.Show')
})

test('explicit seasons including specials win over the only regular season on disk', () => {
  for (const season of [0, 1, 4]) {
    const source = { ...episode, parsed: { ...episode.parsed, season } }
    expect(suggestDestination(source, [show('New Show')], [], []).season).toBe(season)
  }
})

test('remembered choices are scoped to the release kind and original season', () => {
  const choices: ReleaseMapping[] = [{ title: 'new.show', sourceSeason: -1, sourceKind: 'series', name: 'Saved', season: 5, type: 'series' }]
  expect(suggestDestination(episode, [show('New Show')], [], choices)).toMatchObject({ name: 'Saved', season: 5, match: 'Saved' })
  for (const other of [
    { ...episode, parsed: { ...episode.parsed, season: 0 } },
    { ...episode, parsed: { ...episode.parsed, isEpisode: false } },
    { ...episode, isDir: true, seasons: [1, 2] },
  ]) {
    expect(sameRelease(episode, other)).toBe(false)
    expect(mappingFor(other, choices)).toBeUndefined()
  }
})

test('manual pack edits are sent without modifying saved destinations or leaking into movies', () => {
  const pack = { ...episode, isDir: true, seasons: [1, 2] }
  const saved: ReleaseMapping = { title: 'new.show', sourceKind: 'pack', sourceSeason: -1, name: 'Pack', season: 0, type: 'series', seasonMap: { 2: 5 } }
  const row = suggestDestination(pack, [], [], [saved])
  row.seasonMap![2] = 4
  row.name = 'Corrected'
  row.remember = true
  expect(requestFor(row)).toMatchObject({ name: 'Corrected', season: 0, seasonMap: { 2: 4 }, remember: true })
  expect(saved.seasonMap).toEqual({ 2: 5 })
  expect(requestFor({ ...row, type: 'movie' }).seasonMap).toBeUndefined()
})

test('history groups only matching batch IDs and counts each pack source once', () => {
  const entry: HistoryEntry = {
    id: 1, batchId: 'batch', timestamp: '2026-01-01', showName: 'First', mediaType: 'series', season: 2,
    fileCount: 3, undone: 0, source: 'pack', destPath: '/shows/First', totalSize: 10,
  }
  const groups = groupHistory([entry, { ...entry, id: 2, season: 1, undone: 2 },
    { ...entry, id: 3, source: 'film', showName: 'Second', mediaType: 'movie', season: undefined },
    { ...entry, id: 4, batchId: 'legacy-4' }, { ...entry, id: 5, batchId: 'legacy-5' }])
  expect(groups.map(g => g.id)).toEqual(['batch', 'legacy-4', 'legacy-5'])
  expect(groups[0]).toMatchObject({ title: 'First, Second', seasons: [1, 2], sources: 2, files: 9, undone: 2, size: 30 })
})
