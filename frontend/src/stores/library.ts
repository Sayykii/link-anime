import { defineStore } from 'pinia'
import { computed, ref, shallowRef } from 'vue'
import { ApiError, useApi } from '@/composables/useApi'
import { collectionIndex } from '@/lib/collection'
import type { Show, Movie, FolderMatch, SeriesSummary, ShokoReview } from '@/lib/types'

export const useLibraryStore = defineStore('library', () => {
  const api = useApi()
  const shows = ref<Show[]>([])
  const movies = ref<Movie[]>([])
  const pendingSources = ref<string[]>([])
  const catalog = shallowRef<SeriesSummary[]>([])
  const matches = shallowRef<Record<string, FolderMatch>>({})
  const shoko = ref<'loading' | 'ready' | 'offline' | 'unconfigured'>('loading')
  const localError = ref(false)
  const mappingError = ref(false)
  const loading = ref(false)
  const matching = ref(false)
  const folders = computed(() => [...shows.value, ...movies.value])
  const files = shallowRef<ShokoReview[]>([])
  const inspecting = ref(false)
  const inspected = ref(false)
  const inspectionError = ref('')
  const index = computed(() => collectionIndex(folders.value, matches.value, files.value))
  const browse = ref<{ query: string; filter: string; scroll: number; limit: number }>()
  let revision = 0
  let fileRevision = 0

  // Keep the poster shelf independent of a potentially slow disk check.
  async function inspect(refresh = false) {
    const current = ++fileRevision
    inspecting.value = true
    inspectionError.value = ''
    try {
      const result = await api.inspection(refresh)
      if (current === fileRevision) {
        files.value = result
        inspected.value = true
      }
    } catch (e) {
      if (current !== fileRevision) return
      files.value = []
      inspected.value = false
      inspectionError.value = e instanceof Error ? e.message : 'File inspection failed.'
    } finally {
      if (current === fileRevision) inspecting.value = false
    }
  }

  async function updateFiles(refresh = false) {
    await fetchMatches(refresh)
    await inspect()
  }

  async function fetchShows() {
    shows.value = await api.getShows() ?? []
  }

  async function fetchMovies() {
    movies.value = await api.getMovies() ?? []
  }

  async function fetchLocal() {
    const results = await Promise.allSettled([fetchShows(), fetchMovies()])
    localError.value = results.some(result => result.status === 'rejected')
    if (results[0].status === 'rejected') shows.value = []
    if (results[1].status === 'rejected') movies.value = []
  }

  async function fetchMatches(refresh = false) {
    const current = ++revision
    matching.value = true
    try {
      const result = await api.folderMatches(refresh)
      if (current !== revision) return
      matches.value = result.matches
      mappingError.value = result.fileLookupFailed
    } catch {
      if (current !== revision) return
      matches.value = {}
      mappingError.value = true
    } finally {
      if (current === revision) matching.value = false
    }
  }

  async function load(refresh = false) {
    if (loading.value) return
    loading.value = true
    fileRevision++
    inspected.value = inspecting.value = false
    files.value = []
    inspectionError.value = ''
    const local = fetchLocal()
    try {
      catalog.value = await api.catalog(refresh)
      shoko.value = 'ready'
      fetchMatches(refresh)
    } catch (e) {
      shoko.value = e instanceof ApiError && e.status === 400 ? 'unconfigured' : 'offline'
      catalog.value = []
      revision++
      matching.value = mappingError.value = false
      matches.value = {}
    } finally {
      await local
      loading.value = false
    }
  }

  return { shows, movies, pendingSources, folders, catalog, matches, shoko, browse,
    inspect, updateFiles, files, inspected, inspecting, inspectionError, index,
    localError, mappingError, loading, matching, fetchShows, fetchMovies, fetchLocal, fetchMatches, load }
})
