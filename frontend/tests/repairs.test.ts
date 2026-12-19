import { expect, test } from 'bun:test'
import { episodeLabel, findings, matchesQuery, needsReview } from '../src/lib/repairs'
import type { CheckedFile, HealthReport, ShokoReview } from '../src/lib/types'

const file: CheckedFile = {
  id: 1, batchId: 'original', historyId: 1, status: 'linked', filePath: '/shows/Blue/Season 1/Blue.S02E01.mkv',
  sourcePath: '/downloads/original.mkv', mediaType: 'series', name: 'Blue', season: 1,
}
const match: ShokoReview = {
  id: 42, batch: 'original', path: file.filePath, locations: 1, status: 'recognized',
  matches: [{ series: 2, episode: 501, name: 'Blue', number: 31, title: 'Shore' }],
}
function health(...files: CheckedFile[]): HealthReport {
  return { checked: files.length, files, repairs: [], issues: [] }
}

test('recovery requires matching physical files and existing links prevent a second restore', () => {
  const cases: [Partial<CheckedFile>, string[]][] = [
    [{ status: 'missing-source' }, []],
    [{ status: 'missing-source', candidates: ['/downloads/new.mkv'] }, ['reconnect']],
    [{ status: 'missing-link', otherLinks: ['/shows/Blue/Season 2/new.mkv'] }, ['archive']],
    [{ status: 'missing-link' }, ['restore', 'archive']],
    [{ status: 'missing-link', sourcePath: '' }, ['archive']],
    [{ status: 'missing-both' }, ['archive']],
    [{ status: 'replaced' }, []],
  ]
  for (const [changes, actions] of cases) {
    const { review } = findings(health({ ...file, ...changes }), [])
    expect(review[0]!.actions).toEqual(actions)
  }
})

test('season cues and duplicate assignments share one row without inferring an error from absolute numbering', () => {
  expect(findings(health(file), [match]).review).toHaveLength(0)
  const duplicate = { ...match, duplicates: ['/shows/Blue/alternate.mkv'] }
  const { review } = findings(health({ ...file, filenameSeason: 2 }), [duplicate])
  expect(review).toHaveLength(1)
  expect(review[0]!.labels).toEqual(['Check season', 'Duplicate episode'])
  expect(needsReview(duplicate)).toBe(true)
  expect(episodeLabel(duplicate.matches[0]!)).toBe('Blue · Episode 31 · Shore')
  for (const q of ['alternate', 'SHORE', 'original']) expect(matchesQuery(review[0]!, q)).toBe(true)
})

test('keeping two releases clears only the duplicate reminder', () => {
  const reviewed = { ...match, reviewed: true, duplicates: ['/shows/Blue/alternate.mkv'] }
  expect(needsReview(reviewed)).toBe(false)
  expect(findings(health(file), [reviewed]).review).toHaveLength(0)
  const { review } = findings(health({ ...file, filenameSeason: 2 }), [reviewed])
  expect(review[0]!.labels).toEqual(['Check season'])
  expect(needsReview({ ...reviewed, status: 'different' })).toBe(true)
})

test('separate unmanaged videos from stale paths and include Shoko-only files', () => {
  const report = health({ ...file, status: 'missing-both' })
  report.issues = [
    { path: file.filePath, batchId: file.batchId, kind: 'missing-both' },
    { path: '/shows/extra.mkv', kind: 'untracked' },
    { path: '/shows/other', kind: 'unreadable' },
  ]
  const { outside, review } = findings(report, [
    { ...match, id: 0, status: 'missing-local', matches: [] },
    { ...match, id: 15, batch: undefined, path: 'Blue.S02E01.mkv', status: 'unrecognized', matches: [] },
  ])
  expect(outside.map(r => r.path)).toEqual(['/shows/extra.mkv'])
  expect(review.map(r => r.labels)).toEqual([['Both paths missing'], ['No episode match'], ['Unreadable directory']])
  expect(review[1]!.actions).toEqual([])
})

test('a confirmed season clears only the filename warning', () => {
  const result = findings(health({ ...file, filenameSeason: 2 }), [
    { ...match, seasonConfirmed: true, duplicates: ['/media/other.mkv'] },
  ])
  expect(result.review[0]!.labels).toEqual(['Duplicate episode'])
})
