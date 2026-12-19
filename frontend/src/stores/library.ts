import { defineStore } from 'pinia'
import { computed, ref, shallowRef } from 'vue'
import { ApiError, useApi } from '@/composables/useApi'
import type { Show, Movie, FolderMatch, SeriesSummary } from '@/lib/types'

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
  const browse = ref<{ query: string; filter: string; scroll: number; limit: number }>()
  let revision = 0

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
    localError, mappingError, loading, matching, fetchShows, fetchMovies, fetchLocal, fetchMatches, load }
})
