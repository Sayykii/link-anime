import { expect, test } from 'bun:test'
import { inferType, rowDestination, rowStatus, type BatchRow } from '../src/lib/batch'
import { groupDownloads, linkStatus, needsLink } from '../src/lib/downloads'
import { seriesStatus } from '../src/lib/library'
import type { DownloadItem, SeriesSummary, Show } from '../src/lib/types'

const episode: DownloadItem = {
  name: 'Frieren - 02.mkv', path: '/dl/Frieren - 02.mkv', isDir: false,
  videoCount: 1, excludedVideos: 0, size: 100, linked: false, linkedCount: 0, seasons: [],
  parsed: { name: 'Frieren', isEpisode: true, season: null },
}
const row: BatchRow = {
  source: episode, type: 'series', name: 'Frieren', season: 1, multiSeasons: [],
  detectedName: 'Frieren', detectedSeason: null, detectedType: 'series',
}

test('loose episodes default to series, standalone films to movie', () => {
  expect(inferType(episode, null, true)).toBe('series')
  expect(inferType(episode, 2, false)).toBe('series')
  expect(inferType(episode, null, false)).toBe('movie')
})

test('episode groups do not swallow folders or films with the same title', () => {
  const film = { ...episode, path: '/dl/Frieren.mkv', parsed: { ...episode.parsed, isEpisode: false } }
  const folder = { ...episode, path: '/dl/Frieren', isDir: true }
  const other = { ...episode, path: '/dl/Frieren - 03.mkv' }
  const groups = groupDownloads([episode, film, folder, other])
  expect(groups.map(g => g.items.length)).toEqual([2, 1, 1])
  expect(groups[0]?.items).toEqual([episode, other])
})

test('only partially linked folders stay in the queue, regardless of extras', () => {
  const pack = { ...episode, isDir: true, linked: true, linkedCount: 1, videoCount: 2, excludedVideos: 1 }
  expect(needsLink(pack)).toBe(true)
  expect(linkStatus(pack)).toBe('Partial · 1/2')
  expect(rowStatus({ ...row, source: pack })).toBe('partial')
  expect(needsLink({ ...pack, linkedCount: 2 })).toBe(false)
  expect(needsLink({ ...episode, videoCount: 0 })).toBe(false)
})

test('existing season spelling survives preview and canonical spelling wins ties', () => {
  const season = { number: 1, path: '/shows/Frieren/Season 01', episodes: 0, files: [] }
  const show: Show = { name: 'Frieren', path: '/shows/Frieren', seasons: [season], episodes: 0, looseFiles: [] }
  expect(rowDestination(row, '/shows', '/movies', [show])).toBe(season.path)
  show.seasons.push({ ...season, path: '/shows/Frieren/Season 1' })
  expect(rowDestination(row, '/shows', '/movies', [show])).toBe('/shows/Frieren/Season 1')
  expect(rowDestination({ ...row, type: 'movie' }, '/shows', '/movies', [show])).toBe('/movies/Frieren')
})

test('airing filters respect partial dates and unknown start dates', () => {
  const today = new Date(2026, 11, 5)
  const series: SeriesSummary = { id: 1, name: 'Show', local: 2, total: 3, missing: 1, watched: 0 }
  expect(seriesStatus(series, today)).toBe('unknown')
  expect(seriesStatus({ ...series, airDate: '2027' }, today)).toBe('unknown')
  expect(seriesStatus({ ...series, airDate: '2026-10', endDate: '2026-12' }, today)).toBe('airing')
  expect(seriesStatus({ ...series, airDate: '2025', endDate: '2026-11' }, today)).toBe('finished')
})
