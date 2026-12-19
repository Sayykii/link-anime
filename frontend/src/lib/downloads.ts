import type { DownloadItem } from './types'

export function needsLink(item: DownloadItem) {
  return item.videoCount > item.linkedCount
}

export function linkStatus(item: DownloadItem) {
  if (!item.videoCount) return item.excludedVideos ? 'No videos in supported folders' : 'No videos'
  if (!item.linkedCount) return 'Unlinked'
  if (needsLink(item)) return `Partial · ${item.linkedCount}/${item.videoCount}`
  return 'Linked'
}

export function groupDownloads(items: DownloadItem[]) {
  const groups = new Map<string, { name: string; items: DownloadItem[] }>()
  for (const item of items) {
    const { name, season, isEpisode } = item.parsed
    const groupable = !item.isDir && name && (isEpisode || season !== null)
    const key = groupable ? 'show:' + name.toLowerCase() : 'file:' + item.path
    const group = groups.get(key) ?? { name: name || item.name, items: [] }
    group.items.push(item)
    groups.set(key, group)
  }
  return [...groups.values()]
}
