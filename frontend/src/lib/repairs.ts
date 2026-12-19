import { fileLabels } from './history'
import type { CheckedFile, HealthReport, RepairAction, RepairRecord, ShokoReview } from './types'

export const shokoLabels = {
  unrecognized: 'No episode match', 'not-found': 'Not found in Shoko', different: 'Check series',
  recognized: 'Recognized', ambiguous: 'Multiple files match', ignored: 'Ignored', 'missing-local': 'Library file unavailable',
  'size-mismatch': 'File size differs', unverified: 'Episode unverified',
}

export function needsReview(file: ShokoReview) {
  return file.status !== 'ignored' && (file.status !== 'recognized' || (!file.reviewed && !!file.duplicates?.length))
}

export function episodeLabel(match: ShokoReview['matches'][number]) {
  const name = match.name || 'Series #' + match.series
  const episode = match.number == null ? 'Shoko episode #' + match.episode : (match.type || 'Episode') + ' ' + match.number
  return [name, episode, match.title].filter(Boolean).join(' · ')
}

export const actionLabels = {
  reconnect: 'Reconnect source', move: 'Move link', archive: 'Archive record', restore: 'Restore link',
}

export type RepairSelection = { file: CheckedFile; action: RepairAction } | { record: RepairRecord }

export interface Finding {
  path: string
  file?: CheckedFile
  shoko?: ShokoReview
  labels: string[]
  note?: string
  related?: string
  actions: RepairAction[]
}

function shokoIssues(row: ShokoReview) {
  const labels = []
  if (needsReview(row) && row.status !== 'recognized') labels.push(shokoLabels[row.status])
  if (row.duplicates?.length && !row.reviewed) labels.push('Duplicate episode')
  return labels
}

function actions(file: CheckedFile): RepairAction[] {
  switch (file.status) {
    case 'linked': return ['move']
    case 'missing-link': return !file.sourcePath || file.otherLinks?.length ? ['archive'] : ['restore', 'archive']
    case 'missing-both': return ['archive']
    case 'missing-source':
    case 'mismatch': return file.candidates?.length ? ['reconnect'] : []
    default: return []
  }
}

function evidence(file: CheckedFile) {
  if (file.otherLinks?.length) return 'This download is already linked elsewhere. Archiving only hides the stale record.'
  if (file.candidates?.length) return 'Found an exact hardlink in Downloads. Reconnecting updates the saved path only.'
  if (file.status === 'missing-source' || file.status === 'mismatch') return 'No matching hardlink found in Downloads. Keep the library file until you locate the original.'
  if (file.status === 'missing-both') return 'Check your mounts before archiving this entry.'
  if (file.status === 'missing-link' && !file.sourcePath) return 'This older entry has no download path. Check your mounts before archiving.'
  if (file.status === 'missing-link') return 'Preview a restore from the recorded download or archive the entry.'
  if (file.status !== 'linked') return 'Ownership could not be verified. Check these files manually.'
}

// Keep independent local and Shoko evidence together, but don't join a
// Shoko-only relative path to a library file on the strength of its name.
export function findings(report: HealthReport | undefined, reviews: ShokoReview[]) {
  const byPath = new Map(reviews.filter(r => r.batch).map(r => [r.path, r]))
  const tracked: Finding[] = (report?.files ?? []).map(file => {
    const shoko = byPath.get(file.filePath)
    const labels: string[] = []
    if (file.status !== 'linked') labels.push(file.otherLinks?.length ? 'Linked elsewhere' : fileLabels[file.status])
    if (file.filenameSeason != null && !shoko?.seasonConfirmed) labels.push('Check season')
    if (shoko && (shoko.status !== 'missing-local' || file.status === 'linked')) labels.push(...shokoIssues(shoko))
    return { path: file.filePath, file, shoko, labels, actions: actions(file), note: evidence(file) }
  })
  const review = tracked.filter(row => row.labels.length)
  for (const shoko of reviews) {
    if (!shoko.batch || !report) {
      if (needsReview(shoko)) review.push({ path: shoko.path, shoko, labels: shokoIssues(shoko), actions: [] })
    }
  }
  const outside: Finding[] = []
  for (const issue of report?.issues ?? []) {
    if (issue.batchId) continue
    const row = { path: issue.path, labels: [fileLabels[issue.kind]], related: issue.related, actions: [] }
    if (issue.kind === 'untracked') outside.push(row)
    else review.push(row)
  }
  return { review, tracked, outside }
}

export function matchesQuery(row: Finding, query: string) {
  const q = query.trim().toLowerCase()
  return !q || [row.path, row.file?.sourcePath, row.shoko?.expected, row.related,
    ...row.file?.candidates ?? [], ...row.file?.otherLinks ?? [],
    ...row.shoko?.duplicates ?? [], ...row.shoko?.matches.map(episodeLabel) ?? [],
  ].some(v => v?.toLowerCase().includes(q))
}
