import { needsLink } from './downloads'
import { parseIdentity } from './identity'
import { basename } from './release'
import type { QualityEpisode } from './quality'
import type { DownloadItem, RSSMatch, ShokoReview, TorrentStatus } from './types'

export type ReviewKind = 'approval' | 'ambiguous' | 'upgrade' | 'link'
export interface ReviewItem {
  kind: ReviewKind
  id: string
  title: string
  detail: string
  match?: RSSMatch
  entry?: QualityEpisode
  file?: ShokoReview
  download?: DownloadItem
}

export function readyToLink(items: DownloadItem[], transfers: TorrentStatus[]) {
  const active = new Set<string>()
  for (const t of transfers) {
    if (t.progress >= 1 && /^(uploading|stalledUP|forcedUP|pausedUP|stoppedUP|queuedUP)$/.test(t.state)) continue
    active.add(t.name)
    if (t.releaseTitle) active.add(t.releaseTitle)
  }
  return items.filter((item) => needsLink(item) && !active.has(item.name))
}

export function pendingReview(match: RSSMatch): ReviewItem {
  const parsed = parseIdentity(match.title)
  return {
    kind: match.ambiguous || parsed.pack ? 'ambiguous' : 'approval',
    id: 'rss/' + match.id,
    title: match.title,
    detail: [match.ruleName, match.reason].filter(Boolean).join(' · '),
    match,
  }
}

export function downloadId(item: DownloadItem) {
  return ['link', item.path, item.size, item.videoCount, item.linkedCount].join('/')
}

// Reminders refer to the current evidence. A replacement file, different
// selection, or newly unmet preference should reopen the review.
export function reviewItems(
  pending: RSSMatch[],
  ready: DownloadItem[],
  files: ShokoReview[],
  episodes: QualityEpisode[]
) {
  const items = pending.filter((m) => m.status === 'pending').map(pendingReview)
  for (const download of ready) {
    const n = download.videoCount - download.linkedCount
    items.push({
      id: downloadId(download),
      kind: 'link',
      download,
      title: download.name,
      detail: n === 1 ? 'One video awaiting a library link' : n + ' videos awaiting library links',
    })
  }
  for (const file of files) {
    if (file.status !== 'ambiguous') continue
    items.push({
      id: ['ambiguous', file.id, file.path, file.revision].join('/'),
      kind: 'ambiguous',
      title: basename(file.path),
      detail: 'Shoko found more than one possible match.',
      file,
    })
  }
  for (const entry of episodes) {
    if (!entry.upgrade) continue
    const detail = entry.best.fit.reasons.join(' · ')
    const versions = entry.versions.map((v) => v.file.id).sort((a, b) => a - b)
    const id = ['upgrade', entry.key, versions.join(','), entry.ref.keep, entry.best.file.id, detail].join('/')
    items.push({ id, kind: 'upgrade', entry, title: entry.name + ' · ' + entry.label, detail })
  }
  return items
}

export function hidden(until?: number, now = Date.now() / 1000) {
  return until === -1 || (until ?? 0) > now
}

export function visibleItems(
  items: ReviewItem[],
  marks: Record<string, number>,
  showHidden: boolean,
  now = Date.now() / 1000
) {
  return items.filter((item) => hidden(marks[item.id], now) === showHidden)
}
