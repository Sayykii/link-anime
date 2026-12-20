import { queueLimit, sizeTotal, type Choice } from './season'

interface DownloadItem {
  title: string
  infoHash: string
  size: string
  number: number
  season?: number
  episode?: number
}
export interface DownloadRequest {
  id: string
  name: string
  series?: number
  items: (DownloadItem & { magnet: string })[]
}
type Status = 'queued' | 'sending' | 'added' | 'skipped' | 'failed' | 'unknown'
export interface DownloadBatch extends Omit<DownloadRequest, 'items'> {
  attempt: number
  created: string
  updated: string
  running: boolean
  items: (DownloadItem & { status: Status; message?: string })[]
}

export function batchRequest(choices: Choice[]): DownloadRequest {
  const first = choices[0]?.slot
  const hashes = new Set(choices.map((c) => c.row.hash))
  const positions = new Set(choices.map((c) => c.slot.key))
  if (
    !first ||
    choices.length > queueLimit ||
    hashes.size !== choices.length ||
    positions.size !== choices.length ||
    choices.some(
      (c) =>
        c.slot.series !== first.series || c.slot.target.name !== first.target.name || !c.row.hash || !c.row.suitable
    )
  )
    throw new Error('Choose up to 100 different episodes of the same series.')
  // Also works on self-hosted HTTP origins where randomUUID is unavailable.
  const id = Array.from(crypto.getRandomValues(new Uint8Array(16)), (b) => b.toString(16).padStart(2, '0')).join('')
  return {
    id,
    name: first.target.name,
    series: first.series,
    items: choices.map(({ slot, row }) => ({
      number: slot.number,
      season: slot.season,
      episode: slot.episode,
      title: row.result.title,
      magnet: row.result.magnet,
      infoHash: row.hash,
      size: row.result.size,
    })),
  }
}

export function batchStats(batch: DownloadBatch) {
  const count = { added: 0, skipped: 0, failed: 0, unknown: 0, done: 0 }
  const sizes: string[] = []
  for (const item of batch.items) {
    if (item.status === 'queued' || item.status === 'sending') continue
    count.done++
    count[item.status]++
    if (item.status === 'added') sizes.push(item.size)
  }
  return {
    ...count,
    total: batch.items.length,
    size: sizeTotal(batch.items.map((i) => i.size)),
    addedSize: sizeTotal(sizes),
  }
}

export function reservations(batches: DownloadBatch[], now: number) {
  const result = new Map<string, { title: string; label: string }>()
  for (const batch of batches) {
    for (const item of batch.items) {
      if (item.status === 'failed' || item.status === 'skipped' || result.has(item.infoHash)) continue
      if ((item.status === 'added' || item.status === 'unknown') && now - Date.parse(batch.updated) > 90_000) continue
      const label = {
        queued: 'Queued',
        sending: 'Submitting to qBittorrent',
        added: 'Submitted to qBittorrent',
        unknown: 'Check qBittorrent before adding again',
      }[item.status]
      result.set(item.infoHash, { title: item.title, label })
    }
  }
  return result
}
