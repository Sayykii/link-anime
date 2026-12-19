import type { HistoryEntry } from './types'

export const fileLabels = {
  linked: 'Linked',
  undone: 'Removed',
  'missing-both': 'Both paths missing',
  'missing-source': 'Missing source',
  'missing-link': 'Missing library file',
  mismatch: 'Different files',
  replaced: 'Replaced library file',
  unverified: 'Unable to verify',
  untracked: 'Untracked video',
  'duplicate-season': 'Duplicate season',
  unreadable: 'Unreadable directory',
}

export function groupHistory(entries: HistoryEntry[]) {
  const groups = new Map<string, HistoryEntry[]>()
  for (const entry of entries) {
    const group = groups.get(entry.batchId)
    if (group) group.push(entry)
    else groups.set(entry.batchId, [entry])
  }
  return [...groups].map(([id, entries]) => {
    const titles = [...new Set(entries.map(e => e.showName))]
    const seasons = [...new Set(entries.map(e => e.season).filter(n => n != null))].sort((a, b) => a - b)
    const files = entries.reduce((sum, e) => sum + e.fileCount, 0)
    const undone = entries.reduce((sum, e) => sum + e.undone, 0)
    return {
      id, entries, files, undone, seasons, timestamp: entries[0]!.timestamp,
      title: titles.length === 1 ? titles[0]! : titles.slice(0, 2).join(', ') + (titles.length > 2 ? ' +' + (titles.length - 2) : ''),
      sources: new Set(entries.map(e => e.source)).size,
      size: entries.reduce((sum, e) => sum + e.totalSize, 0),
    }
  })
}
export type HistoryBatch = ReturnType<typeof groupHistory>[number]
