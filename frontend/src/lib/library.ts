import type { SeriesSummary } from './types'

// AniDB dates can omit the day or month. Compare only the precision supplied.
export function seriesStatus(series: SeriesSummary, today = new Date()) {
  const local = [today.getFullYear(), String(today.getMonth() + 1).padStart(2, '0'), String(today.getDate()).padStart(2, '0')].join('-')
  const start = series.airDate
  const end = series.endDate
  if (end && end < local.slice(0, end.length)) return 'finished'
  if (start && start <= local.slice(0, start.length) && (!end || end >= local.slice(0, end.length))) return 'airing'
  return 'unknown'
}
