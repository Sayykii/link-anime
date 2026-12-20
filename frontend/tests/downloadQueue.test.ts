import { expect, test } from 'bun:test'
import { batchRequest, batchStats, reservations, type DownloadBatch } from '../src/lib/downloadQueue'
import { discover } from '../src/lib/discovery'
import { queryTarget } from '../src/lib/identity'
import { defaultProfile } from '../src/lib/quality'
import { quickChoices } from '../src/lib/season'

const rows = Array.from({ length: 6 }, (_, i) => ({
  title: '[Wave] Rain - 0' + (i + 1) + ' [1080p]',
  infoHash: String(i).repeat(40),
  magnet: 'https://nyaa.si/download/' + (i + 1) + '.torrent',
  size: '512 MiB',
  seeders: 4,
  leechers: 0,
}))
const ctx = { profile: defaultProfile, target: queryTarget('Rain') }
const choices = quickChoices(discover(rows, ctx), ctx)

test('confirmation freezes the exact titles, identifiers and positions that were selected', () => {
  const request = batchRequest(choices)
  expect(request.id).toMatch(/^[a-f0-9]{32}$/)
  expect(request.items).toHaveLength(6)
  expect(request.items[0]).toMatchObject({
    title: rows[0]!.title,
    infoHash: rows[0]!.infoHash,
    number: 1,
    magnet: rows[0]!.magnet,
  })
  expect(() => batchRequest([choices[0]!, choices[0]!])).toThrow()
  expect(() => batchRequest([])).toThrow()
  expect(() => batchRequest([{ ...choices[0]!, slot: { ...choices[0]!.slot, series: 3 } }, choices[1]!])).toThrow()
})
const now = Date.now()
const request = batchRequest(choices)
const receipt: DownloadBatch = {
  ...request,
  updated: new Date(now).toISOString(),
  created: new Date(now).toISOString(),
  running: true,
  attempt: 1,
  items: request.items.map((item, i) => ({
    ...item,
    status: (['added', 'skipped', 'unknown', 'failed', 'sending', 'queued'] as const)[i]!,
    message: 'checking',
  })),
}
test('progress counts final outcomes separately and accounts for the submitted size', () => {
  expect(batchStats(receipt)).toMatchObject({
    added: 1,
    skipped: 1,
    failed: 1,
    unknown: 1,
    done: 4,
    total: 6,
    size: '3.00 GiB',
    addedSize: '512.00 MiB',
  })
})
test('queued or uncertain submissions suppress other fast paths while failed and skipped items are released', () => {
  const hold = reservations([receipt], now)
  expect([...hold.keys()]).toEqual([rows[0]!.infoHash, rows[2]!.infoHash, rows[4]!.infoHash, rows[5]!.infoHash])
  const copy = { ...rows[4]!, title: '[Orchid] Rain - 05 [1080p]', infoHash: 'a'.repeat(40) }
  const matches = discover([copy, rows[4]!], { ...ctx, reservations: hold })
  expect(matches.every((row) => !row.suitable)).toBeTrue()
  expect(matches.find((r) => r.hash === rows[4]!.infoHash)?.blocked).toMatch(/submitting/i)
  expect(reservations([receipt], now + 95_000).size).toBe(2)
})
