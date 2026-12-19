import { expect, test } from 'bun:test'
import { backupDate, backupFileKind, policyDays, previewRows, validatePolicy, type Policy, type RestorePreview } from '../src/lib/backups'

const daily: Policy = { mode: 'daily', at: '03:00', days: [], daily: 7, weekly: 4, safety: 12 }

test('backup calendar shows the selected days in Monday-first server order', () => {
  expect(policyDays(daily)).toEqual([1, 2, 3, 4, 5, 6, 0])
  expect(policyDays({ ...daily, mode: 'off', days: [4] })).toEqual([])
  expect(policyDays({ ...daily, mode: 'weekly', days: [0] })).toEqual([0])
  expect(policyDays({ ...daily, mode: 'custom', days: [1, 4] })).toEqual([1, 4])
  expect(backupDate('2026-01-05T01:00:00Z', 'Europe/Sofia', true)).toContain('03:00')
  expect(backupDate('2026-07-12T21:15:00Z', 'Europe/Sofia')).toContain('13 Jul 2026, 00:15')
  expect(backupDate('2026-01-05T01:00:42Z', 'Unknown/Zone')).toContain('01:00:42 UTC')
})

test('schedule rejects impossible dates, repeat days and unsafe retention', () => {
  expect(validatePolicy(daily)).toBe('')
  expect(validatePolicy({ ...daily, weekly: 0, safety: 1, daily: 1, mode: 'weekly', days: [0] })).toBe('')
  expect(validatePolicy({ ...daily, mode: 'custom', days: [2, 6, 0] })).toBe('')
  const invalid: Partial<Policy>[] = [
    { mode: 'weekly', days: [1, 2] }, { mode: 'custom' }, { days: [1, 1] }, { days: [7] },
    { at: '24:00' }, { at: '17:60' }, { at: '3:15' }, { daily: 0 }, { daily: 366 },
    { weekly: -1 }, { weekly: 105 }, { safety: 0 }, { safety: 101 }, { safety: 1.5 },
  ]
  for (const change of invalid) expect(validatePolicy({ ...daily, ...change })).not.toBe('')
})

test('file selection accepts only archives and portable settings', () => {
  expect(backupFileKind('backup.ZIP')).toBe('backup')
  expect(backupFileKind('settings.json')).toBe('configuration')
  for (const name of ['settings.json.bak', 'link-anime.db', 'backupzip', '']) {
    expect(() => backupFileKind(name)).toThrow()
  }
})

test('configuration previews leave history, links and RSS matches out of the comparison', () => {
  const counts = { history: 3, links: 2, rules: 1, matches: 4, folders: 5, mappings: 6, profiles: 7, choices: 8 }
  const settings = { downloadDir: '/in', mediaDir: '/shows', moviesDir: '/movies', qbitCategory: 'anime', shokoWebUrl: '' }
  const preview: RestorePreview = {
    kind: 'local', token: 'preview', expires: '', current: counts, settings, active: settings,
    source: { id: 'one', kind: 'manual', created: '', version: 'test', schema: 1, reason: 'test', sha256: '',
      counts: { ...counts, links: 0, rules: 2 } },
  }
  expect(previewRows(preview)).toHaveLength(8)
  expect(previewRows(preview)).toContainEqual({ label: 'Link records', current: 2, incoming: 0 })
  const portable = previewRows({ ...preview, kind: 'configuration' })
  expect(portable.map(row => row.label)).toEqual(['RSS rules', 'Shoko folders', 'Link destinations', 'Quality profiles', 'Release choices'])
  expect(portable[0]).toEqual({ label: 'RSS rules', current: 1, incoming: 2 })
})
