<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { CalendarClock, CheckCircle, Download, Loader2, RefreshCw, Search, Tv } from 'lucide-vue-next'
import { useApi } from '@/composables/useApi'
import { episodeState, episodeSearch, indexTransfers, transferLabel } from '@/lib/episodes'
import { useTransfers } from '@/stores/transfers'
import type { Gap, SeriesSummary } from '@/lib/types'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'

const api = useApi()
const route = useRoute()
const transfers = useTransfers()
const catalog = ref<SeriesSummary[]>([])
const gaps = ref<Gap[]>([])
const loading = ref(false)
const error = ref('')
const tab = ref<'Missing' | 'Upcoming' | 'Undated'>('Missing')
const search = ref('')
const seriesId = ref(Number(route.query.series) || 0)
const limit = ref(60)
const findTorrent = computed(() => indexTransfers(transfers.torrents))
const byId = computed(() => new Map(catalog.value.map(s => [s.id, s])))
const filtered = computed(() => {
  const query = search.value.toLowerCase().trim()
  return gaps.value.filter(e => {
    if (seriesId.value && e.series !== seriesId.value) return false
    const s = byId.value.get(e.series)
    return !query || [s?.name, s?.title, e.title].some(t => t?.toLowerCase().includes(query))
  })
})
const tabs = computed(() => (['Missing', 'Upcoming', 'Undated'] as const).map(name => ({
  name, count: filtered.value.filter(e => episodeState(e.date) === name).length,
})))
const list = computed(() => filtered.value.filter(e => episodeState(e.date) === tab.value)
  .sort((a, b) => {
    const order = (a.date ?? '').localeCompare(b.date ?? '')
    return (tab.value === 'Missing' ? -order : order) || a.series - b.series || a.number - b.number
  }))
const groups = computed(() => {
  const grouped = new Map<number, Gap[]>()
  for (const ep of list.value.slice(0, limit.value)) {
    if (!grouped.has(ep.series)) grouped.set(ep.series, [])
    grouped.get(ep.series)!.push(ep)
  }
  return [...grouped].map(([id, entries]) => {
    const s = byId.value.get(id)
    const name = s?.name || 'Series #' + id
    return { id, name, poster: s?.posterUrl, entries: entries.map(e => ({ ...e, torrent: findTorrent.value(name, e.number, s?.title) })) }
  })
})
watch([tab, search, seriesId], () => { limit.value = 60 })

async function load(refresh = false) {
  loading.value = true
  error.value = ''
  try {
    const [episodes, shows] = await Promise.all([api.gaps(), api.catalog(refresh)])
    gaps.value = episodes
    catalog.value = shows
  } catch (e) {
    error.value = e instanceof Error ? e.message : 'Couldn’t load the episode list.'
  } finally { loading.value = false }
}
onMounted(() => load())
</script>

<template>
  <div class="mx-auto max-w-6xl space-y-5">
    <header class="flex flex-wrap items-center justify-between gap-3">
      <div>
        <h1 class="text-3xl">Missing episodes</h1>
        <p class="mt-1 text-sm text-muted-foreground">Regular episodes without a local file in Shoko. Search opens Nyaa results for review.</p>
      </div>
      <Button variant="outline" size="sm" :disabled="loading" @click="load(true)"><RefreshCw :class="{ 'animate-spin': loading }" /> Refresh</Button>
    </header>
    <div v-if="error" role="alert" class="space-y-2 rounded-lg border p-4 text-sm">
      <p>{{ error }}</p>
      <RouterLink class="text-primary underline" to="/settings">Check Shoko settings</RouterLink>
    </div>
    <div v-else-if="loading && !gaps.length" role="status" class="flex items-center gap-2 text-sm"><Loader2 class="size-4 animate-spin" /> Reading episodes from Shoko…</div>
    <template v-else>
      <div class="flex flex-wrap items-center justify-between gap-3">
        <div class="flex flex-wrap gap-1">
          <Button v-for="item in tabs" :key="item.name" :variant="tab === item.name ? 'secondary' : 'ghost'" size="sm"
            :aria-pressed="tab === item.name" @click="tab = item.name">
            {{ item.name }} <span class="tabular-nums text-muted-foreground">{{ item.count }}</span>
          </Button>
        </div>
        <div class="relative w-full sm:max-w-xs">
          <Search class="absolute top-2.5 left-3 size-4 text-muted-foreground" />
          <Input v-model="search" aria-label="Search episodes" class="pl-9" placeholder="Search series or episode…" />
        </div>
      </div>
      <Button v-if="seriesId" variant="outline" size="sm" @click="seriesId = 0">Show all series</Button>
      <div v-if="!list.length" class="space-y-3 rounded-xl border bg-card px-4 py-12 text-center">
        <component :is="tab === 'Missing' && !search ? CheckCircle : CalendarClock" class="mx-auto size-7 text-muted-foreground" />
        <p class="text-sm">{{ search ? 'No matching episodes.' : tab === 'Missing' ? 'No aired episodes missing.' : 'No ' + tab.toLowerCase() + ' episodes.' }}</p>
      </div>
      <section v-for="group in groups" :key="group.id" class="rounded-xl border bg-card">
        <RouterLink :to="'/library/series/' + group.id" class="flex items-center gap-3 border-b p-3 font-semibold hover:text-primary">
          <img v-if="group.poster" :src="group.poster" alt="" loading="lazy" class="h-14 w-10 rounded object-cover" />
          <Tv v-else class="size-5 shrink-0 text-muted-foreground" />
          <span class="wrap-anywhere">{{ group.name }}</span>
        </RouterLink>
        <div class="divide-y">
          <div v-for="episode in group.entries" :key="episode.id" class="flex flex-wrap items-center gap-3 px-4 py-3 text-sm">
            <span class="w-10 font-mono text-muted-foreground">E{{ String(episode.number).padStart(2, '0') }}</span>
            <div class="min-w-0 flex-1 basis-36">
              <p class="wrap-anywhere font-medium">{{ episode.title || 'Episode ' + episode.number }}</p>
              <p class="mt-0.5 text-xs text-muted-foreground">{{ episode.date || 'Air date unknown' }}</p>
            </div>
            <RouterLink v-if="episode.torrent" to="/downloads?tab=torrents" class="flex items-center gap-1.5 text-xs text-primary hover:underline" :title="episode.torrent.name">
              <Download class="size-4" /> {{ transferLabel(episode.torrent) }}
            </RouterLink>
            <Button v-if="tab !== 'Upcoming'" size="sm" variant="outline" as-child>
              <RouterLink :to="episodeSearch(group.name, episode.number)"><Search /> Search Nyaa</RouterLink>
            </Button>
          </div>
        </div>
      </section>
      <Button v-if="list.length > limit" variant="outline" @click="limit += 60">Show more episodes</Button>
    </template>
  </div>
</template>
