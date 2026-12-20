<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { CalendarClock, CheckCircle, Download, Layers, Loader2, RefreshCw, Search, Tv } from 'lucide-vue-next'
import { useApi } from '@/composables/useApi'
import { episodeState, episodeSearch, indexTransfers, placement, seasonCode, transferLabel } from '@/lib/episodes'
import { titleMatches, unidentified } from '@/lib/collection'
import { useTransfers } from '@/stores/transfers'
import { useWebSocket } from '@/composables/useWebSocket'
import { useLibraryStore } from '@/stores/library'
import type { Gap, SeriesSummary, ShokoReview } from '@/lib/types'
import LibraryFile from '@/components/library/LibraryFile.vue'
import ShokoCorrection from '@/components/ShokoCorrection.vue'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'

const api = useApi()
const route = useRoute()
const transfers = useTransfers()
const library = useLibraryStore()
const catalog = ref<SeriesSummary[]>([])
const gaps = ref<Gap[]>([])
const loading = ref(false)
const error = ref('')
const states = ['Missing', 'Downloading', 'Upcoming', 'Undated', 'Unidentified'] as const
const tab = ref<typeof states[number]>(states.find(name => name.toLowerCase() === route.query.tab) ?? 'Missing')
const filesTab = computed(() => tab.value === 'Unidentified')
const search = ref(typeof route.query.q === 'string' ? route.query.q : '')
const query = computed(() => search.value.toLowerCase().trim())
const seriesId = ref(Number(route.query.series) || 0)
const limit = ref(60)
const chosen = ref<ShokoReview>()
const findTorrent = computed(() => indexTransfers(transfers.status === 'ready' ? transfers.torrents : []))
const byId = computed(() => new Map(catalog.value.map(s => [s.id, s])))
const filtered = computed(() => gaps.value.filter(e => {
  if (seriesId.value && e.series !== seriesId.value) return false
  const s = byId.value.get(e.series)
  return !query.value || (s && titleMatches(s, query.value)) || e.title?.toLowerCase().includes(query.value)
}).map(e => {
  const s = byId.value.get(e.series)
  const position = placement(e.placements)
  const torrent = s && findTorrent.value(s.name, e.number, s.title, position)
  return { ...e, position, torrent, state: torrent ? 'Downloading' : episodeState(e.date) }
}))
const files = computed(() => {
  const source = seriesId.value ? library.index.filesBySeries.get(seriesId.value) ?? [] : library.files
  return source.filter(f => unidentified(f) && (!query.value || [f.path, f.source, f.expected].some(v => v?.toLowerCase().includes(query.value))))
})
const tabs = computed(() => states.map(name => ({
  name, count: name === 'Unidentified' ? (library.inspected ? files.value.length : undefined)
    : error.value || loading.value ? undefined : filtered.value.filter(e => e.state === name).length,
})))
const list = computed(() => filtered.value.filter(e => e.state === tab.value)
  .sort((a, b) => {
    const order = (a.date ?? '').localeCompare(b.date ?? '')
    return (tab.value === 'Missing' ? -order : order) || a.series - b.series || a.number - b.number
  }))
const groups = computed(() => {
  const grouped = new Map<number, typeof list.value>()
  for (const ep of list.value.slice(0, limit.value)) {
    if (!grouped.has(ep.series)) grouped.set(ep.series, [])
    grouped.get(ep.series)!.push(ep)
  }
  return [...grouped].map(([id, entries]) => {
    const s = byId.value.get(id)
    return { id, name: s?.name || 'Series #' + id, poster: s?.posterUrl, movie: s?.type === 'Movie', entries }
  })
})
const busy = computed(() => filesTab.value ? library.inspecting : loading.value)
const failure = computed(() => filesTab.value ? library.inspectionError : error.value)
const count = computed(() => filesTab.value ? files.value.length : list.value.length)
watch([tab, search, seriesId], () => { limit.value = 60 })
watch(filesTab, active => {
  if (active && !library.inspecting) library.inspect()
}, { immediate: true })

async function load(refresh = false) {
  loading.value = true
  error.value = ''
  try {
    const [episodes, shows] = await Promise.all([api.gaps(refresh), api.catalog(refresh)])
    gaps.value = episodes
    catalog.value = shows
  } catch (e) {
    error.value = e instanceof Error ? e.message : 'Couldn’t load the episode list.'
  } finally { loading.value = false }
}
function refresh() {
  chosen.value = undefined
  if (filesTab.value || library.inspected) library.inspect(true)
  load(true)
}
onMounted(() => load())
function resync() {
  if (!loading.value) load()
  if (filesTab.value && !chosen.value && !library.inspecting) library.inspect()
}
const { on } = useWebSocket()
on('resync', resync)
on('shoko_verified', resync)
</script>

<template>
  <div class="mx-auto max-w-6xl space-y-5">
    <header class="flex flex-wrap items-center justify-between gap-3">
      <div>
        <h1 class="text-2xl sm:text-3xl">Missing episodes</h1>
        <p class="mt-1 max-w-2xl text-sm text-muted-foreground">
          <template v-if="filesTab">Files without a verified episode. Check the match in Shoko before downloading another copy.</template>
          <template v-else-if="tab === 'Downloading'">Likely matches by title and episode number. Check transfer progress before searching again.</template>
          <template v-else>Regular episodes without a local file in Shoko. Find one episode or pick a whole season on Nyaa.</template>
        </p>
      </div>
      <Button variant="outline" size="sm" :disabled="busy || loading" @click="refresh"><RefreshCw :class="{ 'animate-spin': busy }" /> Refresh</Button>
    </header>
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div class="flex flex-wrap gap-1">
        <Button v-for="item in tabs" :key="item.name" :variant="tab === item.name ? 'secondary' : 'ghost'" size="sm"
          :aria-pressed="tab === item.name" @click="tab = item.name">
          {{ item.name }} <span v-if="item.count != null" class="tabular-nums text-muted-foreground">{{ item.count }}</span>
        </Button>
      </div>
      <div class="relative w-full sm:max-w-xs">
        <Search class="absolute top-2.5 left-3 size-4 text-muted-foreground" />
        <Input v-model="search" :aria-label="filesTab ? 'Search files' : 'Search episodes'" class="pl-9" :placeholder="filesTab ? 'Search paths…' : 'Search series or episode…'" />
      </div>
    </div>
    <div v-if="seriesId" class="flex flex-wrap items-center gap-3 text-sm">
      <RouterLink class="wrap-anywhere font-semibold hover:underline" :to="'/library/series/' + seriesId">{{ byId.get(seriesId)?.name || 'Series #' + seriesId }}</RouterLink>
      <Button variant="outline" size="sm" @click="seriesId = 0">Show all series</Button>
    </div>
    <div v-if="failure" role="alert" class="space-y-2 rounded-lg border p-4 text-sm">
      <p>{{ failure }}</p>
      <RouterLink class="text-primary underline" to="/settings">Check Shoko settings</RouterLink>
    </div>
    <div v-else-if="busy" role="status" class="flex items-center gap-2 text-sm"><Loader2 class="size-4 animate-spin" /> {{ filesTab ? 'Checking files…' : 'Reading episodes from Shoko…' }}</div>
    <template v-else>
      <div v-if="!count" class="space-y-3 rounded-xl border bg-card px-4 py-12 text-center">
        <component :is="tab === 'Missing' && !search ? CheckCircle : CalendarClock" class="mx-auto size-7 text-muted-foreground" />
        <p class="text-sm">{{ search ? 'No matching results.' : filesTab ? 'No unidentified files.' : tab === 'Missing' ? 'No aired episodes missing.' : tab === 'Downloading' ? 'No matching transfers.' : 'No ' + tab.toLowerCase() + ' episodes.' }}</p>
      </div>
      <div v-else-if="filesTab" class="divide-y rounded-xl border bg-card px-4">
        <LibraryFile v-for="file in files.slice(0, limit)" :key="file.path" :file="file" show-matches @review="chosen = $event" />
      </div>
      <template v-else>
        <section v-for="group in groups" :key="group.id" class="rounded-xl border bg-card">
          <div class="flex flex-wrap items-center justify-between gap-2 border-b p-3">
            <RouterLink :to="'/library/series/' + group.id" class="flex min-w-0 flex-1 basis-44 items-center gap-3 font-semibold hover:text-primary">
              <img v-if="group.poster" :src="group.poster" alt="" loading="lazy" class="h-14 w-10 rounded object-cover" />
              <Tv v-else class="size-5 shrink-0 text-muted-foreground" />
              <span class="wrap-anywhere">{{ group.name }}</span>
            </RouterLink>
            <Button v-if="tab === 'Missing' && !group.movie" variant="outline" as-child>
              <RouterLink :to="{ path:'/downloads', query:{ tab:'nyaa', q:group.name, series:group.id, plan:'season', season:group.entries[0]?.position?.SeasonNumber ?? 0 } }">
                <Layers /> Smart season
              </RouterLink>
            </Button>
          </div>
          <div class="divide-y">
            <div v-for="episode in group.entries" :key="episode.id" class="flex flex-wrap items-center gap-3 px-4 py-3 text-sm">
              <span class="text-muted-foreground">
                <span class="font-mono">{{ episode.position ? seasonCode(episode.position) : 'E' + String(episode.number).padStart(2, '0') }}</span>
                <span v-if="episode.position" class="block text-xs">AniDB {{ episode.number }}</span>
              </span>
              <div class="min-w-0 flex-1 basis-36">
                <p class="wrap-anywhere font-medium">{{ episode.title || 'Episode ' + episode.number }}</p>
                <p class="mt-0.5 text-xs text-muted-foreground">{{ episode.date || 'Air date unknown' }}</p>
              </div>
              <RouterLink v-if="episode.torrent" to="/downloads?tab=torrents" class="flex items-center gap-1.5 text-xs text-primary hover:underline" :title="episode.torrent.name">
                <Download class="size-4" /> {{ transferLabel(episode.torrent) }}
              </RouterLink>
              <Button v-if="tab !== 'Upcoming'" size="sm" variant="outline" as-child>
                <RouterLink :to="{ path:'/downloads', query:{ tab:'nyaa', q:group.movie ? group.name : episodeSearch(group.name, episode.number, episode.position).query.q, series:group.id, episode:episode.id } }"><Search /> Find episode</RouterLink>
              </Button>
            </div>
          </div>
        </section>
      </template>
      <Button v-if="count > limit" variant="outline" @click="limit += 60">Show more {{ filesTab ? 'files' : 'episodes' }}</Button>
    </template>
    <ShokoCorrection v-if="chosen" :file="chosen" @close="chosen = undefined" @saved="refresh" />
  </div>
</template>
