import { expect, test } from 'bun:test'
import { reviewItems, visibleItems, readyToLink } from '../src/lib/inbox'
import { defaultProfile, qualityEpisodes } from '../src/lib/quality'
import type { DownloadItem, RSSMatch, ShokoReview, TorrentStatus } from '../src/lib/types'

const first = {
  id: 1,
  title: 'Rain - 03',
  reason: 'Requires your approval',
  ruleName: 'Rain',
  status: 'pending',
} as RSSMatch
const second = { ...first, id: 2, title: 'Rain - 01-12', reason: 'Check episode number or batch' }
const file = {
  path: '/media/Rain - 01.mkv',
  id: 5,
  status: 'recognized',
  locations: 1,
  quality: { height: 720 },
  matches: [{ series: 2, episode: 3, number: 1, name: 'Rain' }],
} as ShokoReview
const download = {
  path: '/downloads/Rain - 04.mkv',
  name: 'Rain - 04.mkv',
  videoCount: 1,
  linkedCount: 0,
  size: 640000,
} as DownloadItem
const ambiguous: ShokoReview = { ...file, id: 7, path: '/media/Rain.mkv', status: 'ambiguous' }
const rows = reviewItems(
  [first, second, { ...first, id: 3, status: 'queued' }],
  [download],
  [file, ambiguous],
  qualityEpisodes([file, ambiguous], [], {})
)

test('review items are actionable and do not duplicate pending matches or count uncertain upgrades', () => {
  expect(rows.map((r) => r.kind).sort()).toEqual(['ambiguous', 'ambiguous', 'approval', 'link', 'upgrade'])
  expect(rows.find((r) => r.id === 'rss/2')!.match?.id).toBe(2)
  expect(rows.find((r) => r.kind === 'upgrade')!.entry?.ref.episode).toBe(3)
  expect(reviewItems([], [], [], qualityEpisodes([{ ...file, quality: {} }], [], {}))).toHaveLength(0)
})

test('a snooze expires and hiding a reminder does not hide a changed file set or new shortfall', () => {
  const upgrade = rows.find((r) => r.kind === 'upgrade')!
  const marks = { 'rss/1': 101, 'rss/2': -1, [upgrade.id]: -1 }
  expect(visibleItems(rows, marks, false, 100).length).toBe(2)
  expect(visibleItems(rows, marks, true, 100).length).toBe(3)
  expect(visibleItems(rows, marks, false, 101).length).toBe(3)
  const next = qualityEpisodes([{ ...file, id: 9 }], [], {})
  const stricter = qualityEpisodes([file], [], { 0: { ...defaultProfile, minimum: 2160 } })
  for (const episodes of [next, stricter])
    expect(visibleItems(reviewItems([], [], [], episodes), marks, false, 100)).toHaveLength(1)
  expect(first.status).toBe('pending')
})

test('completed unlinked downloads appear once, including partial links, while active or failed transfers stay out', () => {
  const active = { name: download.name, progress: 0.98, state: 'downloading' } as TorrentStatus
  expect(readyToLink([download], [active])).toHaveLength(0)
  expect(readyToLink([download], [{ ...active, progress: 1, state: 'checkingUP' }])).toHaveLength(0)
  expect(readyToLink([download], [{ ...active, progress: 1, state: 'missingFiles' }])).toHaveLength(0)
  const done = { ...active, progress: 1, state: 'uploading' }
  expect(readyToLink([download], [done])).toEqual([download])
  expect(readyToLink([{ ...download, linkedCount: 1 }], [done])).toHaveLength(0)
  expect(readyToLink([{ ...download, videoCount: 2, linkedCount: 1 }], [])).toHaveLength(1)
})
