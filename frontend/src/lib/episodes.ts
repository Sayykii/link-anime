import { episodeSearchTitle, placement, parseIdentity, titleKey, titleWithoutYear } from './identity'
export { placement } from './identity'
import type { TorrentStatus, SeasonEpisode, ShokoEpisode } from './types'

export function episodeState(date?: string | null, today = new Date()): 'Undated' | 'Upcoming' | 'Missing' {
  if (!date || !/^\d{4}-\d\d-\d\d$/.test(date)) return 'Undated'
  const parsed = new Date(date + 'T00:00:00Z')
  if (!Number.isFinite(parsed.getTime()) || parsed.toISOString().slice(0, 10) !== date) return 'Undated'
  return parsed.getTime() > Date.UTC(today.getFullYear(), today.getMonth(), today.getDate()) ? 'Upcoming' : 'Missing'
}

function key(name: string, episode: number) {
  return titleKey(name) + '/' + episode
}

// Only use exact normalized series titles with a single episode marker.
// A probable transfer is a hint and never authorizes or blocks a download.
export function indexTransfers(torrents: TorrentStatus[]) {
  const index = new Map<string, TorrentStatus>()
  const seasons = new Map<string, TorrentStatus>()
  for (const t of torrents) {
    const { name: base, number: n, season, pack, special, extra, conflicting } = parseIdentity(t.releaseTitle || t.name)
    if (!base || !n || pack || special || extra || conflicting) continue
    if (season != null) {
      seasons.set(key(base, n) + '/' + season, t)
      index.set(key(base + ' Season ' + season, n), t)
      index.set(key(base + ' S' + String(season).padStart(2, '0'), n), t)
    } else index.set(key(base, n), t)
  }
  return (name: string, n: number, alias?: string, position?: SeasonEpisode) => {
    const titles = [name, alias]
    if (position && position.SeasonNumber > 1) titles.push(titleWithoutYear(name), alias && titleWithoutYear(alias))
    for (const title of titles) {
      if (!title) continue
      if (position) {
        const seasonal = seasons.get(key(title, position.EpisodeNumber) + '/' + position.SeasonNumber)
        if (seasonal) return seasonal
        if (position.SeasonNumber > 1 && position.EpisodeNumber === n) continue
      }
      const torrent = index.get(key(title, n)) ?? (!position && seasons.get(key(title, n) + '/1'))
      if (torrent) return torrent
    }
  }
}

export function transferLabel(t: Pick<TorrentStatus,'state'|'progress'>) {
  if (/error|missingFiles/.test(t.state)) return 'Check download'
  if (/^checking/i.test(t.state)) return 'Checking download'
  if (t.state === 'moving') return 'Moving download'
  if (t.progress >= 1) return 'Downloaded'
  const state = /paused|stopped/.test(t.state) ? 'Paused' : t.state === 'stalledDL' ? 'Stalled' : 'Downloading'
  return state + ' ' + Math.floor(t.progress * 100) + '%'
}

export function episodeSearch(title: string, number: number, position?: SeasonEpisode) {
  const name = episodeSearchTitle(title, position?.SeasonNumber)
  return { path: '/downloads', query: { tab: 'nyaa', q: name + ' ' + (position ? seasonCode(position) : String(number).padStart(2, '0')) } }
}

export function seasonCode(p: SeasonEpisode) {
  return 'S' + String(p.SeasonNumber).padStart(2, '0') + 'E' + String(p.EpisodeNumber).padStart(2, '0')
}

export function episodeCode(ep: ShokoEpisode) {
  const a = ep.AniDB
  if (!a) return '#' + ep.IDs.ID
  const p = placement(ep.TMDB?.Episodes)
  if (p && a.Type === 'Episode') return seasonCode(p)
  if (a.Type && a.Type !== 'Episode') return a.Type + ' ' + a.EpisodeNumber
  return 'E' + String(a.EpisodeNumber).padStart(2, '0')
}

export function episodeTitle(ep: ShokoEpisode) {
  return ep.Name || ep.AniDB?.Title || episodeCode(ep)
}

export function episodeGroups(episodes: ShokoEpisode[], movie = false) {
  const groups = new Map<string, ShokoEpisode[]>()
  const hasSeason = episodes.some(ep => !ep.IsHidden && ep.AniDB?.Type === 'Episode' && placement(ep.TMDB?.Episodes))
  for (const ep of episodes) {
    if (ep.IsHidden) continue
    const type = ep.AniDB?.Type
    const p = placement(ep.TMDB?.Episodes)
    let name = movie ? 'Movie' : 'Episodes'
    if (type && type !== 'Episode') name = type === 'Special' ? 'Specials' : type
    else if (!movie && p) name = 'Season ' + p.SeasonNumber
    else if (!movie && hasSeason) name = 'Other episodes'
    const list = groups.get(name) ?? []
    list.push(ep)
    groups.set(name, list)
  }
  const rank = (name: string) => name.startsWith('Season ') || ['Movie', 'Episodes'].includes(name) ? 0
    : name === 'Other episodes' ? 1 : name === 'Specials' ? 2 : 3
  return [...groups].map(([name, list]) => {
    const order = (ep: ShokoEpisode) => (name.startsWith('Season ') && placement(ep.TMDB?.Episodes)?.EpisodeNumber) || ep.AniDB?.EpisodeNumber || ep.IDs.ID
    list.sort((a, b) => order(a) - order(b))
    const local = list.filter(ep => ep.Size > 0).length
    return { name, list, local }
  }).sort((a, b) => rank(a.name) - rank(b.name) || a.name.localeCompare(b.name, undefined, { numeric: true }))
}

export function episodeQuery(name: string, ep: ShokoEpisode, movie: boolean) {
  const a = ep.AniDB
  if (!a || (movie && a.Type === 'Episode')) return { path: '/downloads', query: { tab: 'nyaa', q: name } }
  if (a.Type !== 'Episode') return { path: '/downloads', query: { tab: 'nyaa', q: name + ' ' + episodeCode(ep) } }
  return episodeSearch(name, a.EpisodeNumber, placement(ep.TMDB?.Episodes))
}
