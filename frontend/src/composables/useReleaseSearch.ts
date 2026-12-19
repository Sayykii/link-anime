import { computed, onMounted, onUnmounted, ref, shallowRef } from 'vue'
import { useApi } from './useApi'
import { useGuides } from './useGuides'
import { useTransfers } from '@/stores/transfers'
import { discover, releaseHash, type SearchContext } from '@/lib/discovery'
import { queryTarget, selectSeries, seriesTarget } from '@/lib/identity'
import { episodeCode } from '@/lib/episodes'
import { needsLink } from '@/lib/downloads'
import { preferences, qualityEpisodes, type QualityEpisode } from '@/lib/quality'
import type { NyaaResult, RSSMatch, SeriesSummary, TransferMatches } from '@/lib/types'

export interface SearchProps {
  initialQuery?: string
  seriesId?: number
  episodeId?: number
  entry?: QualityEpisode
  series?: SeriesSummary
}

export function useReleaseSearch(props: SearchProps) {
  const api = useApi()
  const transfers = useTransfers()
  const query = ref(props.entry?.query ?? props.initialQuery ?? '')
  const locked = ref(!!(props.entry || props.seriesId))
  const source = ref('')
  const searched = ref('')
  const loading = ref(false)
  const checking = ref(false)
  const error = ref('')
  const notices = ref<string[]>([])
  const results = shallowRef<NyaaResult[]>([])
  const pending = shallowRef<RSSMatch[]>([])
  const otherCategories = shallowRef<TransferMatches>({})
  const context = shallowRef<SearchContext>()
  const series = shallowRef<SeriesSummary>()
  const episode = ref('')
  const custom = ref(false)
  const submitted = ref(new Set<string>())
  let revision = 0
  const hashes = computed(() => [...new Set(results.value.map(releaseHash).filter(Boolean))])
  const { guides, guideBusy, guideError, resetGuides, loadGuides } = useGuides(() => ({
    hashes: hashes.value,
    anidb: series.value?.anidb,
  }))

  const rows = computed(() => {
    const target = context.value
    if (!target) return []
    return discover(results.value, {
      ...target,
      guides: guides.value,
      pending: pending.value,
      submitted: submitted.value,
      otherCategories: otherCategories.value,
      transfers: transfers.status === 'ready' ? transfers.torrents : [],
      unchecked: checking.value || notices.value.length > 0 || transfers.status !== 'ready',
    })
  })

  // A scoped library lookup should never replace the user's full inspection
  // in the Library store. Search can continue with partial evidence offline.
  async function scope(term: string, key: number) {
    const warn = (message: string) => {
      if (key === revision) notices.value.push(message)
    }
    const [catalog, profiles, inbox, local] = await Promise.all([
      props.series
        ? [props.series]
        : api.catalog().catch(() => {
            warn('Shoko catalog unavailable.')
            return []
          }),
      props.entry
        ? { [props.entry.series]: props.entry.profile }
        : api.qualityProfiles().catch(() => {
            warn('Preferences unavailable.')
            return {}
          }),
      api.inbox().catch(() => {
        warn('RSS approvals unavailable.')
        return undefined
      }),
      api.getDownloads().catch(() => {
        warn('Local downloads unavailable.')
        return []
      }),
    ])
    if (key !== revision) return
    pending.value = inbox?.pending ?? []
    const id = locked.value ? props.entry?.series || props.seriesId : undefined
    const show = id ? catalog.find((s) => s.id === id) : selectSeries(term, catalog)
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
    if (episodeId) {
      try {
        const episodes = await api.shokoSeriesEpisodes(show.id)
        if (key !== revision) return
        const selected = episodes.find((e) => e.IDs.ID === episodeId && e.IDs.ParentSeries === show.id && !e.IsHidden)
        if (!selected?.AniDB) throw new Error()
        data.target = seriesTarget(show, {
          number: selected.AniDB.EpisodeNumber,
          type: selected.AniDB.Type,
          placements: selected.TMDB?.Episodes,
        })
        episode.value = data.target.movie ? 'Film' : episodeCode(selected)
        inspect = selected.Size > 0
      } catch {
        warn('Selected episode could not be verified.')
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
    if (key === revision) context.value = { ...data }
  }

  async function checkOtherCategories(key: number) {
    if (!hashes.value.length || transfers.status === 'unconfigured') return
    try {
      const matches = await api.discoveryTransfers(hashes.value)
      if (key === revision) otherCategories.value = matches
    } catch {
      if (key === revision) notices.value.push('Other qBittorrent categories unavailable.')
    }
  }

  async function search() {
    const term = query.value.trim()
    if (!term) return
    const key = ++revision
    resetGuides()
    checking.value = loading.value = true
    results.value = []
    notices.value = []
    pending.value = []
    otherCategories.value = {}
    series.value = context.value = undefined
    error.value = searched.value = episode.value = ''
    custom.value = false
    const evidence = scope(term, key)
    try {
      const hits = await api.searchNyaa(term, source.value || undefined)
      if (key !== revision) return
      searched.value = term
      results.value = hits
    } catch (e) {
      if (key === revision) error.value = e instanceof Error ? e.message : 'Nyaa search failed.'
    } finally {
      if (key === revision) loading.value = false
    }
    if (key !== revision) return
    await Promise.all([evidence, checkOtherCategories(key)])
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
    source,
    searched,
    loading,
    checking,
    error,
    notices,
    guideError,
    guideBusy,
    guides,
    context,
    series,
    episode,
    custom,
    submitted,
    rows,
    search,
    loadGuides,
  }
}
