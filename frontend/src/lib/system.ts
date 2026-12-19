export type TaskKind = 'scan' | 'rescan' | 'sync' | 'backup' | 'integrity' | 'verify'
export type JobKind = TaskKind | 'safety' | 'scheduled' | 'recovery'
export interface Task {
  id: string
  kind: JobKind
  target?: string
  automatic?: boolean
  status: 'queued' | 'running' | 'completed' | 'cancelled' | 'failed'
  created: string
  started?: string
  finished?: string
  stage: string
  done: number
  total: number
  message?: string
  backupId?: string
  cancellable: boolean
  retryable: boolean
}

export const taskNames: Record<JobKind, string> = {
  scan: 'Scan for changes', rescan: 'Full library rescan', sync: 'Sync Shoko metadata',
  backup: 'Manual backup', integrity: 'Database integrity check', verify: 'Backup verification',
  safety: 'Safety backup', scheduled: 'Scheduled backup', recovery: 'Recovery checks',
}

export function isActive(task: Task) {
  return task.status === 'running' || task.status === 'queued'
}

export function orderedTasks(tasks: Task[]) {
  // A queued task can be newer than the running one. Put active work
  // first, then show the queue in the order the server will take it.
  return tasks.filter(isActive).sort((a, b) => {
    if (a.status !== b.status) return a.status === 'running' ? -1 : 1
    return Date.parse(a.created) - Date.parse(b.created)
  })
}

export function duration(seconds: number) {
  if (!Number.isFinite(seconds)) return 'Unknown'
  if (seconds > 0 && seconds < 1) return '<1s'
  const s = Math.max(0, Math.floor(seconds))
  if (s >= 86400) return `${Math.floor(s / 86400)}d ${Math.floor(s % 86400 / 3600)}h`
  if (s >= 3600) return `${Math.floor(s / 3600)}h ${Math.floor(s % 3600 / 60)}m`
  if (s >= 60) return `${Math.floor(s / 60)}m ${s % 60}s`
  return s + 's'
}

export function elapsed(task: Task, now: number) {
  const start = Date.parse(task.started ?? task.created)
  return duration(((task.finished ? Date.parse(task.finished) : now) - start) / 1000)
}

export function percent(done: number, total: number) {
  return total > 0 ? Math.max(0, Math.min(100, Math.round(100 * done / total))) : 0
}

export function shortDate(value: string) {
  return new Date(value).toLocaleString(undefined, { month: 'short', day: 'numeric', hour: 'numeric', minute: '2-digit' })
}

export interface FeedStatus {
  status: 'ok' | 'idle' | 'overdue' | 'waiting' | 'paused' | 'unavailable'
  paused: boolean
  enabled: number
  rules: number
  lastCheck?: string
}

export function feedLabel(feed: FeedStatus) {
  if (feed.paused) return 'Paused after recovery'
  switch (feed.status) {
    case 'ok': return feed.enabled + (feed.enabled === 1 ? ' active rule' : ' active rules')
    case 'idle': return 'No active rules'
    case 'overdue': return 'Check overdue'
    case 'waiting': return 'Awaiting first check'
    default: return 'Unavailable'
  }
}

export interface ServiceStatus {
  status: 'ok' | 'unavailable' | 'unconfigured' | 'timeout'
  latency: number
}
export interface StorageStatus {
  kind: 'shows' | 'movies' | 'downloads' | 'data' | 'backups'
  status: 'ok' | 'low' | 'unavailable' | 'changed'
  free: number
  total: number
  indexed?: string
}

export interface SystemReport {
  version: string
  uptime: number
  checked: string
  shoko: ServiceStatus
  qbit: ServiceStatus
  storage: StorageStatus[]
  database: { status: 'ok' | 'unavailable'; schema: number; bytes: number }
  backups: { status: 'ok' | 'empty' | 'warning' | 'unavailable'; count: number; latest?: string; next?: string }
  rss: FeedStatus
}
