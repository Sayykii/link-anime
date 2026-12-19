export interface BackupCounts {
  history: number
  links: number
  rules: number
  matches: number
  folders: number
  mappings: number
  profiles: number
  choices: number
}

export const backupKinds = {
  manual: 'Manual',
  scheduled: 'Scheduled',
  safety: 'Safety',
  rollback: 'Rollback',
  migration: 'Migration',
  invalid: 'Unreadable',
}

export interface Manifest {
  id: string
  kind: keyof typeof backupKinds
  created: string
  version: string
  schema: number
  reason: string
  counts: BackupCounts
  sha256: string
}

export interface Backup extends Manifest {
  bytes: number
  problem?: string
}

export interface Policy {
  mode: 'off' | 'daily' | 'weekly' | 'custom'
  days: number[]
  at: string
  daily: number
  weekly: number
  safety: number
  next?: string
}

export interface RestorePreview {
  token: string
  kind: 'local' | 'upload' | 'configuration'
  expires: string
  source: Manifest
  current: BackupCounts
  settings: PortableSettings
  active: PortableSettings
}

export interface PortableSettings {
  mediaDir: string
  moviesDir: string
  downloadDir: string
  qbitCategory: string
  shokoWebUrl: string
}

export interface RecoveryEvent {
  id: number
  created: string
  kind: RestorePreview['kind']
  source: string
  safetyId: string
  status: 'checking' | 'complete' | 'warning'
  detail: string
}

export interface BackupOverview {
  backups: Backup[]
  events: RecoveryEvent[]
  policy: Policy
  version: string
  schema: number
  directory: string
  zone: string
  paused: boolean
  problem?: string
}

export const week = [
  { id: 1, label: 'Monday' }, { id: 2, label: 'Tuesday' }, { id: 3, label: 'Wednesday' },
  { id: 4, label: 'Thursday' }, { id: 5, label: 'Friday' }, { id: 6, label: 'Saturday' }, { id: 0, label: 'Sunday' },
]

export const recordLabels: Record<keyof BackupCounts, string> = {
  history: 'History entries', links: 'Link records', rules: 'RSS rules', matches: 'RSS matches',
  folders: 'Shoko folders', mappings: 'Link destinations', profiles: 'Quality profiles', choices: 'Release choices',
}

export function previewRows(p: RestorePreview) {
  return (Object.keys(recordLabels) as (keyof BackupCounts)[])
    .filter(k => p.kind !== 'configuration' || !['history', 'links', 'matches'].includes(k))
    .map(k => ({ label: recordLabels[k], current: p.current[k], incoming: p.source.counts[k] }))
}

export function policyDays(p: Policy) {
  if (p.mode === 'off') return []
  if (p.mode === 'daily') return week.map(day => day.id)
  return p.days
}

export function validatePolicy(p: Policy) {
  if (!/^([01]\d|2[0-3]):[0-5]\d$/.test(p.at)) return 'Choose a valid server time.'
  if (new Set(p.days).size !== p.days.length || p.days.some(day => !Number.isInteger(day) || day < 0 || day > 6)) return 'Choose valid weekdays.'
  if (p.mode === 'custom' && !p.days.length) return 'Choose at least one weekday.'
  if (p.mode === 'weekly' && p.days.length !== 1) return 'Choose one weekday.'
  if (!Number.isInteger(p.daily) || p.daily < 1 || p.daily > 365) return 'Keep between 1 and 365 recent copies.'
  if (!Number.isInteger(p.weekly) || p.weekly < 0 || p.weekly > 104) return 'Keep between 0 and 104 older weeks.'
  if (!Number.isInteger(p.safety) || p.safety < 1 || p.safety > 100) return 'Keep between 1 and 100 safety copies.'
  return ''
}

export function backupDate(iso: string, zone: string, short = false) {
  const d = new Date(iso)
  const options: Intl.DateTimeFormatOptions = {
    day: 'numeric', month: 'short', year: short ? undefined : 'numeric', weekday: short ? 'short' : undefined,
    hour: '2-digit', minute: '2-digit', second: short ? undefined : '2-digit', hourCycle: 'h23',
  }
  try {
    return d.toLocaleString('en-GB', { ...options, timeZone: zone })
  } catch {
    // Older clients may not recognize the server's IANA zone.
    return d.toLocaleString('en-GB', { ...options, timeZone: 'UTC' }) + ' UTC'
  }
}

export function backupFileKind(name: string) {
  if (/\.json$/i.test(name)) return 'configuration'
  if (/\.zip$/i.test(name)) return 'backup'
  throw new Error('Choose a link-anime backup ZIP or configuration JSON.')
}
