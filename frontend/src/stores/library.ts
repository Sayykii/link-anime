import { defineStore } from 'pinia'
import { computed, ref, shallowRef } from 'vue'
import { ApiError, useApi } from '@/composables/useApi'
import { resetReads } from '@/lib/transport'
import { collectionIndex } from '@/lib/collection'
import type { Show, Movie, FolderMatch, SeriesSummary, ShokoReview } from '@/lib/types'

export const useLibraryStore = defineStore('library', () => {
  const api = useApi()
  // Snapshots are replaced as a unit. Avoid making every episode reactive.
  const shows = shallowRef<Show[]>([])
  const movies = shallowRef<Movie[]>([])
  const pendingSources = ref<string[]>([])
  const catalog = shallowRef<SeriesSummary[]>([])
  const matches = shallowRef<Record<string, FolderMatch>>({})
  const shoko = ref<'loading' | 'ready' | 'offline' | 'unconfigured'>('loading')
  const unavailable = ref<string[]>([])
  const localError = computed(() => unavailable.value.length > 0)
  const mappingError = ref(false)
  const loading = ref(false)
  const readingCatalog = ref(false)
  const matching = ref(false)
  const folders = computed(() => [...shows.value, ...movies.value])
  const files = shallowRef<ShokoReview[]>([])
  const focused = shallowRef<{ id: number; rows: ShokoReview[] }>()
  const inspecting = ref(false)
  const inspected = ref(false)
  const inspectionError = ref('')
  const index = computed(() => collectionIndex(folders.value, matches.value, files.value))
  const browse = ref<{
    query: string
    filter: string
    scroll: number
    limit: number
    anchor?: { id: number; top: number }
  }>()
  let mapRevision = 0
  let fileRevision = 0
  let localRevision = 0
  let catalogRevision = 0
  let checked = 0
  let shelfRevision = 0
  let inspectedAt = 0

  function invalidateFiles() {
    fileRevision++
    inspectedAt = 0
    inspected.value = inspecting.value = false
    files.value = []
    focused.value = undefined
    inspectionError.value = ''
  }

  function filesFor(id: number) {
    return focused.value?.id === id ? focused.value.rows : index.value.filesBySeries.get(id) ?? []
  }

  async function inspect(refresh = false, series?: number) {
    if (!refresh && !inspectionError.value && Date.now() - inspectedAt < 90_000 &&
      (inspected.value || (series && focused.value?.id === series))) return
    const current = ++fileRevision
    inspecting.value = true
    inspectionError.value = ''
    try {
      const result = await api.inspection(refresh, series)
      if (current !== fileRevision) return
      inspectedAt = Date.now()
      if (series) {
        files.value = []
        focused.value = { id: series, rows: result }
        inspected.value = false
      } else {
        files.value = result
        focused.value = undefined
        inspected.value = true
      }
    } catch (e) {
      if (current !== fileRevision) return
      // An old inspection is never evidence for changing assignments or links.
      invalidateFiles()
      inspectionError.value = e instanceof Error ? e.message : 'File inspection failed.'
    } finally {
      if (current === fileRevision) inspecting.value = false
    }
  }

  async function reinspect() {
    // A user action has changed the evidence. Keep the current scope.
    const series = focused.value?.id
    expire()
    await inspect(false, series)
  }

  async function updateFiles(refresh = false) {
    expire()
    // A detailed read also refreshes the folder index in Shoko.
    await inspect(refresh)
    await fetchMatches()
  }

  // Updating a folder can change which series owns its files. Rebuild only
  // the inspection the user had open, keeping a single-series view scoped.
  async function folderChanged(removed = false) {
    const series = focused.value?.id
    const reviewing = inspected.value || !!series
    invalidate()
    if (removed) await fetchLocal(true)
    if (shoko.value !== 'ready') return
    await fetchMatches(removed)
    if (reviewing) await inspect(false, series)
  }

  async function fetchLocal(refresh = false) {
    const current = ++localRevision
    loading.value = true
    const failures: string[] = []
    const requests = [
      api.getShows(refresh).then(result => {
        if (current !== localRevision) return
        shows.value = result.data ?? []
        if (result.stale.length) failures.push('shows')
      }).catch(() => failures.push('shows')),
      api.getMovies(refresh).then(result => {
        if (current !== localRevision) return
        movies.value = result.data ?? []
        if (result.stale.length) failures.push('movies')
      }).catch(() => failures.push('movies')),
    ]
    await Promise.all(requests)
    if (current !== localRevision) return
    unavailable.value = failures
    loading.value = false
  }

  async function fetchMatches(refresh = false) {
    const current = ++mapRevision
    matching.value = true
    try {
      const result = await api.folderMatches(refresh)
      if (current !== mapRevision) return
      if (!result.fileLookupFailed || !Object.keys(matches.value).length) matches.value = result.matches
      mappingError.value = result.fileLookupFailed
    } catch {
      if (current === mapRevision) mappingError.value = true
    } finally {
      if (current === mapRevision) matching.value = false
    }
  }

  async function loadCatalog(refresh: boolean) {
    const current = ++catalogRevision
    readingCatalog.value = true
    try {
      const result = await api.catalogSnapshot(refresh)
      if (current !== catalogRevision) return
      catalog.value = result.data
      shoko.value = result.stale.length ? 'offline' : 'ready'
      if (!result.stale.length) await fetchMatches(refresh)
    } catch (e) {
      if (current !== catalogRevision) return
      shoko.value = e instanceof ApiError && e.status === 400 ? 'unconfigured' : 'offline'
      if (shoko.value === 'unconfigured') {
        catalog.value = []
        matches.value = {}
      }
      mapRevision++
      matching.value = mappingError.value = false
    } finally {
      if (current === catalogRevision) readingCatalog.value = false
    }
  }

  // Local titles render independently of metadata. Keep the existing shelf
  // on navigation and during a refresh, including when a service goes away.
  async function load(refresh = false, recheck = false) {
    if (!refresh && !recheck && checked && Date.now() - checked < 90_000) return
    const current = ++shelfRevision
    checked = 0
    if (refresh || recheck || (!inspecting.value && Date.now() - inspectedAt > 90_000)) invalidateFiles()
    await Promise.all([fetchLocal(refresh), loadCatalog(refresh)])
    if (current === shelfRevision && !localError.value && !mappingError.value && shoko.value !== 'offline') checked = Date.now()
  }

  function expire() {
    shelfRevision++
    checked = inspectedAt = 0
  }

  function invalidate() {
    expire()
    invalidateFiles()
  }

  function reset() {
    resetReads()
    invalidate()
    localRevision++
    catalogRevision++
    mapRevision++
    pendingSources.value = []
    browse.value = undefined
    catalog.value = []
    shows.value = []
    movies.value = []
    matches.value = {}
    unavailable.value = []
    shoko.value = 'loading'
    mappingError.value = loading.value = readingCatalog.value = matching.value = false
  }

  return { shows, movies, pendingSources, folders, catalog, matches, shoko, browse,
    inspect, reinspect, filesFor, updateFiles, folderChanged, files, inspected, inspecting, inspectionError, index,
    localError, unavailable, mappingError, loading, readingCatalog, matching, fetchLocal, fetchMatches, load,
    expire, invalidate, invalidateFiles, reset }
})
