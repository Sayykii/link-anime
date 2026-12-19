import type { TorrentStatus } from './types'

export function episodeState(date?: string | null, today = new Date()) {
  if (!date || !/^\d{4}-\d\d-\d\d$/.test(date)) return 'Undated'
  const parsed = new Date(date + 'T00:00:00Z')
  if (!Number.isFinite(parsed.getTime()) || parsed.toISOString().slice(0, 10) !== date) return 'Undated'
  return parsed.getTime() > Date.UTC(today.getFullYear(), today.getMonth(), today.getDate()) ? 'Upcoming' : 'Missing'
}

function key(name: string, episode: number) {
  return name.normalize('NFKC').toLowerCase().replace(/[^\p{L}\p{N}]+/gu, '') + '/' + episode
}

// Only use exact normalized series titles with a single episode marker.
// A probable transfer is a hint and never authorizes or blocks a download.
export function indexTransfers(torrents: TorrentStatus[]) {
  const index = new Map<string, TorrentStatus>()
  for (const t of torrents) {
    const name = (t.releaseTitle || t.name).replace(/^\s*\[[^\]]+\]\s*/, '').replace(/[._]/g, ' ')
    const marker = name.match(/(?:^|\s)(?:S(\d+)\s*E|E(?:P|pisode)?\s*|[-–—]\s*)(\d+)(?:v\d+)?(?=\s|$|\[)/i)
    if (!marker || /^\s*[-~]\s*E?\d/i.test(name.slice(marker.index! + marker[0].length))) continue
    const base = name.slice(0, marker.index).trim()
    const n = Number(marker[2])
    if (!base || n < 1 || n >= 1900 && n <= 2099) continue
    if (marker[1] && Number(marker[1]) > 1) {
      index.set(key(base + ' Season ' + Number(marker[1]), n), t)
      index.set(key(base + ' S' + marker[1], n), t)
    } else index.set(key(base, n), t)
  }
  return (name: string, n: number, alias?: string) => index.get(key(name, n)) ?? (alias ? index.get(key(alias, n)) : undefined)
}

export function transferLabel(t: TorrentStatus) {
  if (/error|missingFiles/.test(t.state)) return 'Check download'
  if (t.progress >= 1) return 'Downloaded'
  const state = /paused|stopped/.test(t.state) ? 'Paused' : t.state === 'stalledDL' ? 'Stalled' : 'Downloading'
  return state + ' ' + Math.floor(t.progress * 100) + '%'
}

export function episodeSearch(title: string, number: number) {
  return { path: '/downloads', query: { tab: 'nyaa', q: title + ' ' + String(number).padStart(2, '0') } }
}
