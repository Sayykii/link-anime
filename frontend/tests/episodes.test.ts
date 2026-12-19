import { expect, test } from 'bun:test'
import { episodeSearch, episodeState, indexTransfers, transferLabel } from '../src/lib/episodes'
import type { TorrentStatus } from '../src/lib/types'

const today = new Date(2026, 11, 19, 0, 0)
const torrent: TorrentStatus = { name: '[Team] Harbor - 03v2 [1080p].mkv', progress: 0.456, state: 'downloading', hash: 'a', eta: 0, ratio: 0, size: 12, dlSpeed: 10, ulSpeed: 0 }

test('a missing episode needs an actual air date, including today in local time', () => {
  expect(episodeState('2026-12-19', today)).toBe('Missing')
  expect(episodeState('2026-12-20', today)).toBe('Upcoming')
  for (const date of [undefined, null, '', '2020', '2020-12', '2024-02-31', 'bad-date']) {
    expect(episodeState(date, today)).toBe('Undated')
  }
})

test('links to an editable search and identifies exact series and episode transfers', () => {
  expect(episodeSearch('Harbor', 3)).toEqual({ path: '/downloads', query: { tab: 'nyaa', q: 'Harbor 03' } })
  const find = indexTransfers([torrent, { ...torrent, name: 'Little.Bay.S02E03.mkv' }, { ...torrent, name: 'Other - 01-12 [BD]' }])
  expect(find('Harbor', 3)).toBe(torrent)
  const renamed = { ...torrent, name: 'Renamed.mkv', releaseTitle: torrent.name }
  expect(indexTransfers([renamed])('Harbor', 3)).toBe(renamed)
  expect(find('English title', 3, 'Harbor')).toBe(torrent)
  expect(find('Harbor', 30)).toBeUndefined()
  expect(find('Harbor II', 3)).toBeUndefined()
  expect(find('Little Bay', 3)).toBeUndefined()
  expect(find('Little Bay Season 2', 3)).toBeDefined()
  expect(find('Other', 1)).toBeUndefined()
})

test('completion, paused and stalled states are distinct', () => {
  expect(transferLabel(torrent)).toBe('Downloading 45%')
  expect(transferLabel({ ...torrent, state: 'stoppedDL' })).toBe('Paused 45%')
  expect(transferLabel({ ...torrent, state: 'stalledDL' })).toBe('Stalled 45%')
  expect(transferLabel({ ...torrent, state: 'missingFiles', progress: 1 })).toBe('Check download')
  expect(transferLabel({ ...torrent, state: 'uploading', progress: 1 })).toBe('Downloaded')
})
