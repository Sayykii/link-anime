<script setup lang="ts">
import { computed, onMounted, nextTick, ref, watch } from 'vue'
import { onBeforeRouteLeave, useRoute, useRouter } from 'vue-router'
import { Film, FolderOpen, Grid2X2, List, Loader2, RefreshCw, Search, Tv, Wrench, X } from 'lucide-vue-next'
import { usePersistedRef } from '@/composables/usePersistedRef'
import { useSeriesSearch } from '@/composables/useSeriesSearch'
import { useLibraryStore } from '@/stores/library'
import { seriesStatus } from '@/lib/library'
import { problem, titleMatches, unidentified } from '@/lib/collection'
import type { LibraryFolder, SeriesSummary, ShokoReview } from '@/lib/types'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Skeleton } from '@/components/ui/skeleton'
import EmptyState from '@/components/EmptyState.vue'
import FolderDialog from '@/components/library/FolderDialog.vue'
import TitleCard from '@/components/library/TitleCard.vue'

const router = useRouter()
const route = useRoute()
const library = useLibraryStore()
// An explicit search or dashboard shortcut takes precedence over the last visit.
const saved = Object.keys(route.query).length ? undefined : library.browse
library.browse = undefined
const tab = usePersistedRef('library:tab', 'shows')
const viewPreference = usePersistedRef('library:view', 'auto')
const order = usePersistedRef('library:order', 'name')
const query = ref(saved?.query ?? '')
const filter = ref(saved?.filter ?? 'all')
const limit = ref(saved?.limit ?? 48)
const selectedPath = ref('')
const selected = computed(() => library.folders.find(f => f.path === selectedPath.value))
const online = computed(() => library.shoko === 'ready' || library.catalog.length > 0)
const showingCatalog = computed(() => online.value &&
  (!library.matching || Object.keys(library.matches).length > 0 || !library.folders.length))
const orderByName = new Intl.Collator(undefined, { numeric: true })
const view = computed(() => viewPreference.value === 'auto' ? (showingCatalog.value ? 'grid' : 'list') : viewPreference.value)
const term = computed(() => query.value.trim().toLowerCase())
const { results, searching, failed } = useSeriesSearch(computed(() => library.shoko === 'ready' ? term.value : ''))
const aliases = computed(() => new Set(results.value.map(s => s.IDs.ID)))
const page = ref<HTMLElement>()
const review = computed(() => library.shoko === 'ready' && ['issues', 'unidentified'].includes(filter.value) ? filter.value : '')
const waiting = computed(() => library.loading || library.readingCatalog || library.matching || !!review.value && library.inspecting)
const testFile = (file: ShokoReview) => filter.value === 'unidentified' ? unidentified(file) : problem(file)

interface Entry {
  key: string
  name: string
  series?: SeriesSummary
  folders: LibraryFolder[]
  issues: number
}

const entries = computed(() => {
  const items: Entry[] = []
  const { foldersBySeries, filesBySeries, filesByFolder, mapped } = library.index
  const movies = tab.value === 'movies'
  if (showingCatalog.value && filter.value !== 'unmatched') {
    for (const series of library.catalog) {
      const folders = foldersBySeries.get(series.id) ?? []
      const isMovie = series.type === 'Movie' || (folders.length > 0 && folders.every(f => !('seasons' in f)))
      if (isMovie !== movies) continue
      if (filter.value === 'incomplete' && !series.missing) continue
      if (filter.value === 'complete' && (!series.total || series.local < series.total || series.missing)) continue
      if (filter.value === 'ova' && !['ova', 'oad'].includes(series.type?.toLowerCase() ?? '')) continue
      if (['airing', 'finished'].includes(filter.value) && seriesStatus(series) !== filter.value) continue
      if (term.value && !aliases.value.has(series.id) && !titleMatches(series, term.value) && !folders.some(f => f.name.toLowerCase().includes(term.value))) continue
      const issues = filesBySeries.get(series.id)?.filter(testFile).length ?? 0
      if (review.value && !issues) continue
      items.push({ key: 'series-' + series.id, name: series.name, series, folders, issues })
    }
  }
  for (const folder of movies ? library.movies : library.shows) {
    if (showingCatalog.value && (mapped.has(folder.path) || !review.value && !['all', 'unmatched'].includes(filter.value))) continue
    if (term.value && !folder.name.toLowerCase().includes(term.value)) continue
    const issues = filesByFolder.get(folder.path)?.filter(testFile).length ?? 0
    if (review.value && !issues) continue
    items.push({ key: folder.path, name: folder.name, folders: [folder], issues })
  }
  return items.sort((a, b) => {
    if (order.value === 'rating' || order.value === 'missing') {
      const key = order.value
      const difference = (b.series?.[key] ?? 0) - (a.series?.[key] ?? 0)
      if (difference) return difference
    }
    if (order.value === 'year') {
      const difference = (b.series?.airDate ?? '').localeCompare(a.series?.airDate ?? '')
      if (difference) return difference
    }
    return orderByName.compare(a.name, b.name)
  })
})

function clear() {
  filter.value = 'all'
  query.value = ''
}

watch(online, ready => { if (!ready) filter.value = 'all' })
watch(() => library.shoko, status => {
  if (status === 'offline' && ['issues', 'unidentified'].includes(filter.value)) filter.value = 'all'
}, { immediate: true })
watch([tab, filter, term, order], () => { limit.value = 48 })
watch([review, online, () => library.matching, () => library.loading, () => library.readingCatalog], () => {
  if (review.value && !library.readingCatalog && !library.loading && !library.matching && !library.inspected && !library.inspecting) library.inspect()
}, { immediate: !!saved })
watch(() => route.query, params => {
  if (route.name !== 'library' || saved && !page.value) return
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

const cardFor = (id: number) => page.value?.querySelector<HTMLElement>('[data-series="' + id + '"]')
onBeforeRouteLeave(to => {
  const main = page.value?.closest('main')
  if (!main) return
  const id = Number(to.params.id)
  const card = to.name === 'series-detail' ? cardFor(id) : undefined
  library.browse = {
    query: query.value, filter: filter.value, limit: limit.value, scroll: main.scrollTop,
    anchor: card ? { id, top: card.getBoundingClientRect().top } : undefined,
  }
})
onMounted(async () => {
  library.load()
  if (!saved) return
  await nextTick()
  const main = page.value?.closest('main')
  if (!main) return
  main.scrollTop = saved.scroll
  const anchor = saved.anchor
  if (!anchor) return
  // Offscreen cards initially have estimated heights. Keep the selected
  // title in place as the browser measures cards near the restored position.
  const align = () => {
    const card = cardFor(anchor.id)
    if (card && main.isConnected) main.scrollTop += card.getBoundingClientRect().top - anchor.top
  }
  requestAnimationFrame(() => {
    align()
    requestAnimationFrame(align)
  })
})
</script>

<template>
  <div ref="page" class="mx-auto max-w-[1640px] space-y-5">
    <header class="flex flex-wrap items-center justify-between gap-2">
      <div class="flex items-center gap-3">
        <h1 class="text-3xl sm:text-4xl">Library</h1>
        <span v-if="!waiting" class="text-xs tabular-nums text-muted-foreground sm:text-sm" role="status">{{ entries.length }} {{ entries.length === 1 ? 'title' : 'titles' }}</span>
      </div>
      <div class="flex items-center gap-1">
        <Button size="sm" variant="ghost" as-child><RouterLink to="/repairs" aria-label="Repair center"><Wrench /> <span class="hidden sm:inline">Repair center</span></RouterLink></Button>
        <Button variant="outline" size="icon" aria-label="Refresh library" :disabled="waiting" @click="library.load(true)">
          <RefreshCw :class="{ 'animate-spin': waiting }" />
        </Button>
      </div>
    </header>
    <div class="space-y-4">
      <div class="flex items-end justify-between gap-2 border-b">
        <div class="flex gap-5">
          <button v-for="section in ['shows', 'movies']" :key="section" :aria-pressed="tab === section"
            class="inline-flex items-center gap-2 border-b-2 border-transparent pb-3 text-sm font-medium text-muted-foreground aria-pressed:border-primary aria-pressed:text-primary"
            @click="tab = section; filter = 'all'">
            <component :is="section === 'movies' ? Film : Tv" class="size-4" />
            {{ section === 'movies' ? 'Movies' : online ? 'Series' : 'Shows' }}
          </button>
        </div>
        <div class="mb-1.5 flex gap-1">
          <Button size="icon-sm" aria-label="Grid view" :aria-pressed="view === 'grid'" :variant="view === 'grid' ? 'secondary' : 'ghost'" @click="viewPreference = 'grid'"><Grid2X2 /></Button>
          <Button size="icon-sm" aria-label="List view" :aria-pressed="view === 'list'" :variant="view === 'list' ? 'secondary' : 'ghost'" @click="viewPreference = 'list'"><List /></Button>
        </div>
      </div>
      <div class="grid grid-cols-2 gap-2 sm:flex">
        <div class="relative col-span-2 min-w-0 flex-1 sm:max-w-lg">
          <Search class="absolute top-2.5 left-3 size-4 text-muted-foreground" />
          <Input v-model="query" class="px-9" placeholder="Search titles or folders…" aria-label="Search library" />
          <button v-if="query" aria-label="Clear search" class="absolute top-0 right-0 p-2.5" @click="query = ''"><X class="size-4" /></button>
        </div>
        <template v-if="online">
          <select v-model="filter" class="filter-select min-w-0" aria-label="Library filter">
            <option value="all">All titles</option>
            <option value="incomplete">Incomplete</option>
            <option value="complete">Complete</option>
            <option :disabled="library.shoko !== 'ready'" value="issues">Needs review</option>
            <option :disabled="library.shoko !== 'ready'" value="unidentified">Unidentified files</option>
            <option value="unmatched">Unmatched folders</option>
            <option v-if="tab === 'shows'" value="ova">OVAs</option>
            <option value="airing">Currently airing</option>
            <option value="finished">Finished airing</option>
          </select>
          <select v-model="order" class="filter-select" aria-label="Sort library">
            <option value="name">Title A–Z</option><option value="year">Newest first</option>
            <option value="rating">Top rated</option><option value="missing">Most missing</option>
          </select>
        </template>
      </div>
    </div>
    <p v-if="library.localError" class="rounded-lg border border-amber-500/40 bg-amber-500/5 p-3 text-sm" role="alert">
      Couldn’t verify {{ library.unavailable.join(' and ') }}. Saved results may be out of date.
      <RouterLink class="font-medium underline" to="/system">Check storage</RouterLink>
    </p>
    <p v-if="library.readingCatalog" role="status" class="flex items-center gap-2 text-sm text-muted-foreground">
      <Loader2 class="size-4 motion-safe:animate-spin" /> {{ library.matching ? 'Matching folders…' : 'Loading Shoko titles…' }}
    </p>
    <p v-if="library.shoko === 'offline'" role="status" class="text-sm text-amber-700 dark:text-amber-400">Shoko unavailable. {{ library.catalog.length ? 'Showing saved metadata. Matches are read-only.' : 'Showing local folders.' }}</p>
    <p v-else-if="library.mappingError" role="status" class="text-sm text-amber-700 dark:text-amber-400">Some folder matches couldn’t be verified. Refresh to retry.</p>
    <p v-if="failed" role="status" class="text-sm text-muted-foreground">Shoko alias search unavailable. Showing title matches.</p>
    <p v-if="review && library.inspectionError" role="alert" class="text-sm text-destructive">{{ library.inspectionError }} <button class="underline" @click="library.inspect(true)">Retry</button></p>
    <p v-else-if="library.inspecting || searching" role="status" class="flex items-center gap-2 text-sm text-muted-foreground"><Loader2 class="size-4 animate-spin" /> {{ library.inspecting ? 'Checking files and episode matches…' : 'Searching alternative titles…' }}</p>
    <p v-else-if="review && online" class="text-sm text-muted-foreground">
      {{ review === 'issues' ? 'Titles with link or identification issues.' : 'Titles with files awaiting identification.' }}
      <RouterLink class="text-primary underline" to="/missing?tab=unidentified">All unidentified files</RouterLink>
    </p>
    <div v-if="library.loading && !entries.length" class="poster-grid">
      <Skeleton v-for="i in 8" :key="i" class="aspect-[2/3]" />
    </div>
    <EmptyState v-else-if="!entries.length && !searching && !waiting && !library.localError && !(review && library.inspectionError)"
      :icon="term || filter !== 'all' ? Search : FolderOpen"
      :heading="term || filter !== 'all' ? 'No matching titles' : 'No titles yet'"
      :action-label="term || filter !== 'all' ? 'Clear filters' : 'Link files'"
      @action="term || filter !== 'all' ? clear() : router.push('/link')" />
    <div v-else :class="view === 'grid' ? 'poster-grid' : 'title-list divide-y border-y'">
      <TitleCard v-for="entry in entries.slice(0, limit)" :key="entry.key"
        :data-series="entry.series?.id" :title="entry.name" :series="entry.series" :folders="entry.folders" :list="view === 'list'"
        :online="showingCatalog && !library.mappingError && library.shoko === 'ready'" :movie="tab === 'movies'" :issues="entry.issues" :review="review" @folder="selectedPath = $event" />
    </div>
    <div v-if="entries.length > limit" class="text-center">
      <Button variant="outline" @click="limit += 48">Load more ({{ limit }}/{{ entries.length }})</Button>
    </div>
    <FolderDialog v-if="selected" :folder="selected" :review="review" @close="selectedPath = ''" />
  </div>
</template>

<style scoped>
.title-list > article, .poster-grid > article {
  content-visibility: auto;
  contain-intrinsic-block-size: auto 7rem;
}
.poster-grid > article {
  contain-intrinsic-block-size: auto 22rem;
}
.poster-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(min(188px, 46%), 1fr));
  gap: 1.65rem clamp(.8rem, 1.4vw, 1.5rem);
}
</style>
