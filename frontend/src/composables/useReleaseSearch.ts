import { computed, onMounted, onUnmounted, ref, shallowRef } from 'vue'
import { ApiError, useApi } from './useApi'
import { useGuides } from './useGuides'
import { useWebSocket } from './useWebSocket'
import { useTransfers } from '@/stores/transfers'
import { useDownloadQueue } from '@/stores/downloadQueue'
import { episodeSlots, quickChoices, type EpisodeSlot } from '@/lib/season'
import { mergeResults, seasonSearch } from '@/lib/episodeSearch'
import { discover, releaseHash, type SearchContext } from '@/lib/discovery'
import { matchingSeries, queryTarget, seriesTarget } from '@/lib/identity'
import { episodeCode } from '@/lib/episodes'
import { needsLink } from '@/lib/downloads'
import { preferences, qualityEpisodes, type QualityEpisode } from '@/lib/quality'
import type { NyaaResult, RSSMatch, SeriesSummary, TransferMatches } from '@/lib/types'

export interface SearchProps {
  initialQuery?: string
  seriesId?: number
  episodeId?: number
  planSeason?: number
  entry?: QualityEpisode
  series?: SeriesSummary
}

export function useReleaseSearch(props: SearchProps) {
  const api = useApi()
  const transfers = useTransfers()
  const queue = useDownloadQueue()
  const slots = shallowRef<EpisodeSlot[]>()
  const query = ref(props.entry?.query ?? props.initialQuery ?? '')
  const manual = ref<number>()
  const locked = computed(() => !!(props.entry || props.seriesId || manual.value))
  const choices = shallowRef<SeriesSummary[]>([])
  const source = ref('')
  let appliedSource = ''
  const searched = ref('')
  const retryTerm = ref('')
  const activeQuery = ref('')
  const loading = computed(() => !!activeQuery.value)
  const submitting = computed(() => loading.value && [activeQuery.value, retryTerm.value].includes(query.value.trim()))
  const checking = ref(false)
  const error = ref('')
  const notices = ref<string[]>([])
  const results = shallowRef<NyaaResult[]>([])
  const pending = shallowRef<RSSMatch[]>([])
  let pendingChanges: Map<number, RSSMatch> | undefined
  const otherCategories = shallowRef<TransferMatches>({})
  const context = shallowRef<SearchContext>()
  const series = shallowRef<SeriesSummary>()
  const seasonTerms = computed(() =>
    series.value && context.value ? seasonSearch(context.value.target, slots.value, props.planSeason) : undefined
  )
  const episode = ref('')
  const custom = ref(false)
  const submitted = ref(new Set<string>())
  let revision = 0
  const hashes = computed(() => [...new Set(results.value.map(releaseHash).filter(Boolean))])
  const { guides, guideBusy, guideError, resetGuides, loadGuides } = useGuides(() => ({
    hashes: hashes.value,
    anidb: series.value?.anidb,
  }))

  // An approval can arrive while a result is open. Keep the selection but
  // switch its action to Review RSS approval immediately, including when a
  // snapshot started before the event is still in flight.
  const { on } = useWebSocket()
  function applyPending(snapshot: RSSMatch[], changes: Iterable<RSSMatch>) {
    const list = new Map(snapshot.map((m) => [m.id, m]))
    for (const match of changes) {
      if (match.status === 'pending') list.set(match.id, match)
      else list.delete(match.id)
    }
    pending.value = [...list.values()]
  }
  on('rss_match', (data) => {
    const match = data as RSSMatch
    if (!match?.id || (!searched.value && !checking.value)) return
    pendingChanges?.set(match.id, match)
    applyPending(pending.value, [match])
  })
  async function refreshPending(key: number) {
    const changes = new Map<number, RSSMatch>()
    pendingChanges = changes
    const notice = 'RSS approvals unavailable.'
    try {
      const inbox = await api.inbox()
      if (key !== revision || changes !== pendingChanges) return
      applyPending(inbox.pending, changes.values())
      notices.value = notices.value.filter((message) => message !== notice)
    } catch {
      if (key === revision && changes === pendingChanges && !notices.value.includes(notice)) notices.value.push(notice)
    } finally {
      if (changes === pendingChanges) pendingChanges = undefined
    }
  }
  on('resync', () => {
    if (searched.value && !checking.value) refreshPending(revision)
  })

  const evidence = computed<SearchContext | undefined>(() => {
    const data = context.value
    if (!data) return
    const season = seasonTerms.value?.season
    return {
      ...data,
      target: season && !data.target.season ? { ...data.target, season } : data.target,
      guides: guides.value,
      pending: pending.value,
      submitted: submitted.value,
      reservations: queue.held,
      slots: slots.value,
      otherCategories: otherCategories.value,
      transfers: transfers.status === 'ready' ? transfers.torrents : [],
      unchecked: checking.value || notices.value.length > 0 || transfers.status !== 'ready',
    }
  })
  const rows = computed(() => (evidence.value ? discover(results.value, evidence.value) : []))
  const quick = computed(() =>
    !props.entry && evidence.value && !evidence.value.unchecked ? quickChoices(rows.value, evidence.value) : []
  )

  // A scoped library lookup should never replace the user's full inspection
  // in the Library store. Search can continue with partial evidence offline.
  async function scope(term: string, key: number) {
    const warn = (message: string) => {
      if (key === revision) notices.value.push(message)
    }
    const [catalog, profiles, local] = await Promise.all([
      props.series
        ? [props.series]
        : api.catalog().catch((e) => {
            if (!(e instanceof ApiError && e.status === 400)) warn('Shoko catalog unavailable.')
            return []
          }),
      props.entry
        ? { [props.entry.series]: props.entry.profile }
        : api.qualityProfiles().catch(() => {
            warn('Preferences unavailable.')
            return {}
          }),
      api.getDownloads().catch(() => {
        warn('Local downloads unavailable.')
        return []
      }),
    ])
    if (key !== revision) return
    const id = props.entry?.series || props.seriesId || manual.value
    const candidates = id ? catalog.filter((s) => s.id === id) : matchingSeries(term, catalog)
    const show = candidates.length === 1 ? candidates[0] : undefined
    if (candidates.length > 1) {
      choices.value = candidates
      warn('Several Shoko series share this title.')
    }
    series.value = show
    if (id && !show) warn('Selected series could not be verified.')
    const profileId = id || show?.id || 0
    custom.value = !!profileId && profileId in profiles && !props.entry
    const profile = props.entry?.profile ?? preferences(profiles, profileId)
    const data: SearchContext = {
      profile,
      target: queryTarget(term, show),
      local: local.filter(needsLink).map((d) => d.name),
    }
    context.value = data
    if (props.entry) {
      const title = show ?? { name: props.entry.name, type: props.entry.label === 'Film' ? 'Movie' : undefined }
      context.value = { ...data, current: props.entry, target: seriesTarget(title, props.entry.ref) }
      episode.value = props.entry.label
      return
    }
    if (!show) return
    let inspect = show.local > 0
    const episodeId = locked.value ? props.episodeId : undefined
    slots.value = []
    if (episodeId || !data.target.movie) {
      try {
        const episodes = await api.shokoSeriesEpisodes(show.id)
        if (key !== revision) return
        slots.value = episodeSlots(show, episodes)
        if (episodeId) {
          const selected = episodes.find((e) => e.IDs.ID === episodeId && e.IDs.ParentSeries === show.id && !e.IsHidden)
          if (!selected?.AniDB) throw new Error()
          data.target = seriesTarget(show, {
            number: selected.AniDB.EpisodeNumber,
            type: selected.AniDB.Type,
            placements: selected.TMDB?.Episodes,
          })
          episode.value = data.target.movie ? 'Film' : episodeCode(selected)
          inspect = selected.Size > 0
        }
      } catch {
        warn(episodeId ? 'Selected episode could not be verified.' : 'Shoko episodes unavailable.')
      }
    }
    if (inspect) {
      try {
        const files = await api.inspection(false, show.id)
        if (key !== revision) return
        data.library = qualityEpisodes(files, [show], profiles).filter((e) => e.series === show.id)
        if (episodeId) {
          data.current = data.library.find((e) => e.ref.episode === episodeId)
          if (!data.current) warn('Shoko lists a copy, but its file could not be verified.')
        }
      } catch {
        warn('Current library files unavailable.')
      }
    }
    if (key !== revision) return
    context.value = { ...data }
    return show
  }

  async function otherTransfers(ids: string[]) {
    const matches: TransferMatches = {}
    if (transfers.status !== 'unconfigured') {
      for (let i = 0; i < ids.length; i += 100)
        Object.assign(matches, await api.discoveryTransfers(ids.slice(i, i + 100)))
    }
    return matches
  }

  async function checkOtherCategories(key: number) {
    try {
      const matches = await otherTransfers(hashes.value)
      if (key === revision) otherCategories.value = matches
    } catch {
      if (key === revision) notices.value.push('Other qBittorrent categories unavailable.')
    }
  }

  async function searchMore(term: string, scope: EpisodeSlot[], signal: AbortSignal) {
    const key = revision
    const hits = await api.searchNyaa(term, appliedSource || undefined)
    if (key !== revision || signal.aborted) return
    const current = results.value
    const merged = mergeResults(current, hits, scope)
    if (merged.length === current.length) return
    const added = merged.slice(current.length).map(releaseHash).filter(Boolean)
    const other = await otherTransfers(added)
    if (key !== revision || signal.aborted) return
    otherCategories.value = { ...otherCategories.value, ...other }
    results.value = merged
    await loadGuides()
  }

  function chooseSeries(id?: number) {
    manual.value = id
    search('rerank')
  }

  async function search(mode: 'search' | 'rerank' | 'literal' = 'search') {
    const reuseResults = mode === 'rerank'
    const term = reuseResults ? searched.value : query.value.trim()
    if (!term) return
    if (mode === 'literal' && !locked.value && seasonTerms.value) manual.value = series.value?.id
    const key = ++revision
    resetGuides()
    checking.value = true
    activeQuery.value = reuseResults ? '' : term
    if (!reuseResults) {
      results.value = []
      appliedSource = source.value
    }
    slots.value = undefined
    choices.value = []
    notices.value = []
    pending.value = []
    otherCategories.value = {}
    series.value = context.value = undefined
    error.value = searched.value = episode.value = retryTerm.value = ''
    custom.value = false
    const scoped = scope(term, key)
    const checks = Promise.all([scoped, refreshPending(key)])
    try {
      let hits = reuseResults ? results.value : await api.searchNyaa(term, appliedSource || undefined)
      if (key !== revision) return
      // Only retry an empty, unmodified Shoko title. A custom search, an
      // episode link or an explicit shortcut must keep its exact wording.
      if (!hits.length && mode === 'search' && !props.episodeId && !props.entry) {
        const show = await scoped
        if (key !== revision) return
        const retry = seasonTerms.value?.primary
        if (retry && term === show?.name && query.value.trim() === term) {
          retryTerm.value = retry
          if (locked.value) query.value = retry
          hits = await api.searchNyaa(retry, appliedSource || undefined)
        }
      }
      if (key !== revision) return
      searched.value = retryTerm.value || term
      results.value = hits
    } catch (e) {
      if (key === revision) error.value = e instanceof Error ? e.message : 'Nyaa search failed.'
    } finally {
      if (key === revision) activeQuery.value = ''
    }
    if (key !== revision) return
    await Promise.all([checks, checkOtherCategories(key)])
    if (key !== revision) return
    await loadGuides()
    if (key === revision) checking.value = false
  }
  onMounted(() => {
    if (query.value.trim()) search()
    else loadGuides()
  })
  onUnmounted(() => {
    revision++
  })
  return {
    query,
    locked,
    choices,
    chooseSeries,
    source,
    searched,
    retryTerm,
    seasonTerms,
    loading,
    submitting,
    checking,
    error,
    notices,
    guideError,
    guideBusy,
    guides,
    context,
    evidence,
    slots,
    results,
    quick,
    searchMore,
    series,
    episode,
    custom,
    submitted,
    rows,
    search,
    loadGuides,
  }
}
