<script setup lang="ts">
import { computed, onMounted, nextTick, ref, watch } from 'vue'
import { onBeforeRouteLeave, useRoute, useRouter } from 'vue-router'
import { Film, FolderOpen, Grid2X2, List, RefreshCw, Search, Star, Tv, X } from 'lucide-vue-next'
import { usePersistedRef } from '@/composables/usePersistedRef'
import { useSeriesSearch } from '@/composables/useSeriesSearch'
import { useLibraryStore } from '@/stores/library'
import { seriesStatus } from '@/lib/library'
import type { LibraryFolder, SeriesSummary } from '@/lib/types'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Skeleton } from '@/components/ui/skeleton'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import EmptyState from '@/components/EmptyState.vue'
import FolderPanel from '@/components/library/FolderPanel.vue'

const router = useRouter()
const route = useRoute()
const library = useLibraryStore()
const saved = library.browse
library.browse = undefined
const tab = usePersistedRef('library:tab', 'shows')
const viewPreference = usePersistedRef('library:view', 'auto')
const query = ref(saved?.query ?? '')
const filter = ref(saved?.filter ?? 'all')
const limit = ref(saved?.limit ?? 48)
const selectedPath = ref('')
const selected = computed(() => library.folders.find(f => f.path === selectedPath.value))
const online = computed(() => library.shoko === 'ready')
const view = computed(() => viewPreference.value === 'auto' ? (online.value ? 'grid' : 'list') : viewPreference.value)
const showSeries = computed(() => online.value && tab.value === 'shows')
const term = computed(() => query.value.trim().toLowerCase())
const { results, searching, failed } = useSeriesSearch(computed(() => showSeries.value ? term.value : ''))
const aliases = computed(() => new Set(results.value.map(s => s.IDs.ID)))
const page = ref<HTMLElement>()
const paths = computed(() => {
  const map = new Map<number, LibraryFolder[]>()
  for (const folder of library.folders) {
    const id = library.matches[folder.path]?.shokoId
    if (id) map.set(id, [...map.get(id) ?? [], folder])
  }
  return map
})

interface Entry {
  key: string
  name: string
  poster?: string
  series?: SeriesSummary
  folder?: LibraryFolder
}

const entries = computed(() => {
  const items: Entry[] = []
  if (showSeries.value && filter.value !== 'unmatched') {
    for (const series of library.catalog) {
      if (filter.value === 'incomplete' && !series.missing) continue
      if (['airing', 'finished'].includes(filter.value) && seriesStatus(series) !== filter.value) continue
      const names = [series.name, series.title, ...(paths.value.get(series.id) ?? []).map(f => f.name)]
      if (term.value && !aliases.value.has(series.id) && !names.some(n => n?.toLowerCase().includes(term.value))) continue
      items.push({ key: 'series-' + series.id, name: series.name, poster: series.posterUrl, series })
    }
  }
  const folders = tab.value === 'movies' ? library.movies : library.shows
  for (const folder of folders) {
    const match = library.matches[folder.path]
    if (showSeries.value && (library.matching || match?.shokoId || !['all', 'unmatched'].includes(filter.value))) continue
    if (online.value && filter.value === 'unmatched' && match?.shokoId) continue
    if (term.value && ![folder.name, match?.name].some(n => n?.toLowerCase().includes(term.value))) continue
    items.push({ key: folder.path, name: folder.name, folder, poster: match?.posterUrl })
  }
  return items
})

function clear() {
  filter.value = 'all'
  query.value = ''
}

function openEntry(entry: Entry) {
  if (entry.series) router.push('/library/series/' + entry.series.id)
  else if (entry.folder) selectedPath.value = entry.folder.path
}

watch([tab, filter, term], () => { limit.value = 48 })
watch(() => route.query, params => {
  if (route.name !== 'library') return
  if (saved && !page.value) return
  if (params.tab === 'movies' || params.tab === 'shows') tab.value = params.tab
  if (params.filter === 'incomplete') {
    tab.value = 'shows'
    filter.value = 'incomplete'
  }
  if (typeof params.q === 'string') {
    query.value = params.q
    filter.value = 'all'
  }
}, { immediate: true })

onBeforeRouteLeave(to => {
  if (to.name === 'series-detail') {
    library.browse = { query: query.value, filter: filter.value, limit: limit.value, scroll: page.value?.closest('main')?.scrollTop ?? 0 }
  }
})
onMounted(async () => {
  if (!saved) await library.load()
  else {
    await nextTick()
    page.value?.closest('main')?.scrollTo({ top: saved.scroll })
  }
})
</script>

<template>
  <div ref="page" class="mx-auto max-w-[1600px] space-y-5">
    <header class="flex flex-wrap items-center justify-between gap-2">
      <h1 class="text-3xl">Library</h1>
      <div class="flex gap-2">
        <Button size="sm" variant="outline" as-child><RouterLink to="/repairs"><Wrench /> Repair center</RouterLink></Button>
        <Button variant="outline" size="sm" :disabled="library.loading || library.matching" @click="library.load(true)">
          <RefreshCw :class="{ 'animate-spin': library.loading || library.matching }" /> Refresh
        </Button>
      </div>
    </header>
    <div class="space-y-3">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <div class="flex gap-1 rounded-lg bg-muted p-1">
          <Button v-for="section in ['shows', 'movies']" :key="section" size="sm" :aria-pressed="tab === section"
            :variant="tab === section ? 'outline' : 'ghost'" @click="tab = section; filter = 'all'">
            <component :is="section === 'movies' ? Film : Tv" class="hidden sm:block" />
            {{ section === 'movies' ? 'Movies' : online ? 'Series' : 'Shows' }}
          </Button>
        </div>
        <div class="flex rounded-lg border p-0.5">
          <Button size="icon-sm" aria-label="Grid view" :aria-pressed="view === 'grid'" :variant="view === 'grid' ? 'secondary' : 'ghost'" @click="viewPreference = 'grid'"><Grid2X2 /></Button>
          <Button size="icon-sm" aria-label="List view" :aria-pressed="view === 'list'" :variant="view === 'list' ? 'secondary' : 'ghost'" @click="viewPreference = 'list'"><List /></Button>
        </div>
      </div>
      <div class="flex flex-wrap gap-2">
        <div class="relative min-w-40 flex-1 sm:max-w-md">
          <Search class="absolute top-2.5 left-3 size-4 text-muted-foreground" />
          <Input v-model="query" class="px-9" placeholder="Search library…" aria-label="Search library" />
          <button v-if="query" aria-label="Clear search" class="absolute top-0 right-0 p-2.5" @click="query = ''"><X class="size-4" /></button>
        </div>
        <select v-if="online" v-model="filter" class="filter-select" aria-label="Library filter">
          <option value="all">All titles</option>
          <template v-if="showSeries">
            <option value="incomplete">Incomplete</option>
            <option value="airing">Currently airing</option>
            <option value="finished">Finished airing</option>
          </template>
          <option value="unmatched">Unmatched folders</option>
        </select>
        <span v-if="!library.loading" class="flex items-center text-xs text-muted-foreground" role="status">
          {{ entries.length }} {{ entries.length === 1 ? 'title' : 'titles' }}{{ searching ? ' · Searching aliases…' : library.matching ? ' · Matching folders…' : '' }}
        </span>
      </div>
    </div>

    <p v-if="library.localError" class="text-sm text-destructive" role="alert">Couldn’t read all local folders. Check the directory settings.</p>
    <p v-if="library.shoko === 'offline'" role="status" class="text-sm text-amber-700 dark:text-amber-400">Shoko unavailable. Showing local folders.</p>
    <p v-else-if="library.mappingError" role="status" class="text-sm text-amber-700 dark:text-amber-400">Some folder matches couldn’t be verified. Refresh to retry.</p>
    <p v-if="failed" role="status" class="text-sm text-muted-foreground">Shoko alias search unavailable. Showing title matches.</p>

    <div v-if="library.loading" class="poster-grid">
      <Skeleton v-for="i in 8" :key="i" class="aspect-[2/3]" />
    </div>
    <EmptyState v-else-if="!entries.length && !searching && !library.matching && !library.localError"
      :icon="term || filter !== 'all' ? Search : FolderOpen"
      :heading="term || filter !== 'all' ? 'No matching titles' : 'No titles yet'"
      :action-label="term || filter !== 'all' ? 'Clear filters' : 'Link files'"
      @action="term || filter !== 'all' ? clear() : router.push('/link')" />
    <div v-else :class="view === 'grid' ? 'poster-grid' : 'divide-y rounded-xl border bg-card'">
      <article v-for="entry in entries.slice(0, limit)" :key="entry.key"
        class="relative min-w-0" :class="view === 'list' ? 'p-3 hover:bg-muted/50' : ''">
        <button class="group w-full min-w-0 rounded-lg text-left focus-visible:ring-2 focus-visible:ring-ring"
          :class="view === 'list' ? 'flex items-center gap-3' : 'block'" @click="openEntry(entry)">
          <span class="relative flex aspect-[2/3] items-center justify-center overflow-hidden rounded-lg border bg-muted"
            :class="view === 'list' ? 'w-11 shrink-0' : 'mb-2 w-full'">
            <img v-if="entry.poster" :src="entry.poster" alt="" class="absolute inset-0 size-full object-cover transition-transform group-hover:scale-105"
              loading="lazy" @error="($event.target as HTMLImageElement).style.display = 'none'" />
            <component :is="tab === 'movies' ? Film : Tv" class="size-1/4 text-muted-foreground/50" />
            <span v-if="entry.series?.rating && view === 'grid'" class="absolute top-2 right-2 flex items-center gap-1 rounded bg-black/80 px-1.5 py-1 text-xs text-white">
              <Star class="size-3 fill-amber-400 text-amber-400" />{{ entry.series.rating.toFixed(1) }}
            </span>
          </span>
          <span class="block min-w-0" :class="view === 'list' && entry.series && paths.has(entry.series.id) ? 'pr-16' : ''">
            <span class="line-clamp-2 wrap-anywhere text-sm leading-5 font-semibold group-hover:text-primary" :title="entry.name">{{ entry.name }}</span>
            <span v-if="entry.series" class="mt-1 flex flex-wrap gap-x-2 gap-y-1 text-xs text-muted-foreground">
              <span>{{ entry.series.local }}/{{ entry.series.total || '?' }} ep</span>
              <span v-if="entry.series.missing" class="text-amber-700 dark:text-amber-400">{{ entry.series.missing }} missing</span>
              <span v-if="entry.series.watched">{{ entry.series.watched }} seen</span>
              <span v-if="entry.series.type">{{ entry.series.type }}</span>
            </span>
            <span v-else-if="entry.folder" class="mt-1 block text-xs text-muted-foreground">
              <template v-if="'seasons' in entry.folder">{{ entry.folder.seasons.length }} season{{ entry.folder.seasons.length === 1 ? '' : 's' }} · {{ entry.folder.episodes }} ep</template>
              <template v-else>{{ entry.folder.files }} file{{ entry.folder.files === 1 ? '' : 's' }}</template>
              <span v-if="online && !library.matches[entry.folder.path]?.shokoId"> · Unmatched</span>
            </span>
          </span>
        </button>
        <button v-if="entry.series && paths.get(entry.series.id)?.length === 1"
          class="absolute flex items-center gap-1 rounded-md p-2 text-xs hover:underline"
          :class="view === 'list' ? 'right-3 top-1/2 -translate-y-1/2 bg-muted' : 'left-2 top-2 bg-black/80 text-white'"
          :aria-label="'Files for ' + entry.name" @click="selectedPath = paths.get(entry.series.id)![0]!.path">
          <FolderOpen class="size-4" /><span v-if="view === 'list'">Files</span>
        </button>
      </article>
    </div>
    <div v-if="entries.length > limit" class="text-center">
      <Button variant="outline" @click="limit += 48">Load more ({{ limit }}/{{ entries.length }})</Button>
    </div>
    <Dialog :open="!!selected" @update:open="value => { if (!value) selectedPath = '' }">
      <DialogContent v-if="selected" class="max-h-[90dvh] overflow-auto sm:max-w-xl">
        <DialogHeader>
          <DialogTitle class="wrap-anywhere pr-6">{{ selected.name }}</DialogTitle>
          <DialogDescription>Local library files</DialogDescription>
        </DialogHeader>
        <FolderPanel :folder="selected" @removed="selectedPath = ''" />
      </DialogContent>
    </Dialog>
  </div>
</template>

<style scoped>
.poster-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(min(150px, 46%), 1fr));
  gap: 1.25rem 1rem;
}
</style>
