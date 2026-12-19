<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { BadgeCheck, ArrowLeft, ArrowUpRight, FolderOpen, Loader2, RefreshCw, Search, Tv } from 'lucide-vue-next'
import { useLibraryStore } from '@/stores/library'
import { useApi } from '@/composables/useApi'
import { seriesType, unidentified } from '@/lib/collection'
import { dashboardPosterUrl } from '@/lib/utils'
import type { ShokoSeries, ShokoEpisode, SeriesExtras, ShokoReview } from '@/lib/types'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import SeriesHero from '@/components/library/SeriesHero.vue'
import Poster from '@/components/library/Poster.vue'
import EpisodeBrowser from '@/components/library/EpisodeBrowser.vue'
import FileBrowser from '@/components/library/FileBrowser.vue'
import FolderDialog from '@/components/library/FolderDialog.vue'
import ShokoCorrection from '@/components/ShokoCorrection.vue'

const api = useApi()
const library = useLibraryStore()
const route = useRoute()
const id = Number(route.params.id)
const series = ref<ShokoSeries>()
const extras = ref<SeriesExtras>()
const episodes = ref<ShokoEpisode[]>([])
const loading = ref(true)
const episodesLoading = ref(true)
const episodesFailed = ref(false)
const extrasFailed = ref(false)
const refreshing = ref(false)
const showFiles = ref(route.query.tab === 'files')
const filter = ref(String(route.query.filter || 'all'))
const selectedPath = ref('')
const selected = computed(() => library.folders.find(f => f.path === selectedPath.value))
const chosen = ref<ShokoReview>()
const folders = computed(() => library.index.foldersBySeries.get(id) ?? [])
const files = computed(() => library.index.filesBySeries.get(id) ?? [])
const unresolved = computed(() => files.value.filter(unidentified).length)
const related = computed(() => {
  const titles = extras.value?.related ?? []
  return titles.filter((r, i) => r.ID && r.ShokoID !== id && titles.findIndex(v => v.ID === r.ID && v.Relation === r.Relation) === i)
})

async function loadEpisodes() {
  episodesLoading.value = true
  episodesFailed.value = false
  try {
    episodes.value = await api.shokoSeriesEpisodes(id)
  } catch {
    episodesFailed.value = true
  } finally { episodesLoading.value = false }
}
async function loadSeries() {
  loading.value = true
  try {
    series.value = await api.shokoSeriesDetail(id)
  } catch {
    series.value = undefined
  } finally { loading.value = false }
}
async function loadExtras() {
  extrasFailed.value = false
  try {
    extras.value = await api.seriesExtras(id)
  } catch {
    extras.value = undefined
    extrasFailed.value = true
  }
}
async function loadFiles(refresh: boolean) {
  if (refresh || !library.browse || library.shoko !== 'ready') await library.load(refresh)
  if (!library.inspecting && !library.inspected) await library.inspect()
}
async function load(refresh = false) {
  refreshing.value = true
  await Promise.all([loadSeries(), loadEpisodes(), loadExtras(), loadFiles(refresh)])
  refreshing.value = false
}
function saved() {
  chosen.value = undefined
  load(true)
}
onMounted(() => load())
</script>

<template>
  <div class="mx-auto max-w-6xl space-y-5">
    <div class="flex items-center justify-between gap-2">
      <Button variant="ghost" size="sm" class="-ml-2" as-child><RouterLink to="/library"><ArrowLeft /> Library</RouterLink></Button>
      <div class="flex gap-2">
        <Button v-if="series" variant="outline" size="sm" as-child>
          <RouterLink :to="{ path: '/quality', query: { series: id } }" aria-label="Release quality"><BadgeCheck /><span class="hidden sm:inline">Quality</span></RouterLink>
        </Button>
        <Button v-if="series" variant="outline" size="sm" as-child>
          <RouterLink :to="{ path: '/downloads', query: { tab: 'nyaa', q: series.Name } }" aria-label="Search Nyaa"><Search /><span class="hidden min-[380px]:inline">Search Nyaa</span></RouterLink>
        </Button>
        <Button size="icon-sm" variant="outline" aria-label="Refresh series" :disabled="refreshing" @click="load(true)">
          <RefreshCw :class="{ 'animate-spin': refreshing }" />
        </Button>
      </div>
    </div>
    <div v-if="loading && !series" class="space-y-5">
      <Skeleton class="h-72 rounded-xl" /><Skeleton class="h-12 w-48" /><Skeleton class="h-40" />
    </div>
    <template v-else-if="series">
      <SeriesHero :series="series" :extras="extras" />
      <p v-if="extrasFailed || extras?.unavailable?.length" class="text-sm text-muted-foreground">
        Couldn’t load {{ extras?.unavailable?.join(' or ') || 'extra details' }}. <button class="underline" @click="loadExtras">Retry</button>
      </p>
      <div class="flex flex-wrap items-end justify-between gap-x-2 border-b">
        <div class="flex gap-5">
          <button v-for="tab in [{ files: false, name: 'Episodes' }, { files: true, name: 'Files and matches' }]" :key="tab.name"
            class="border-b-2 border-transparent pb-3 text-sm font-medium text-muted-foreground aria-pressed:border-primary aria-pressed:text-primary"
            :aria-pressed="showFiles === tab.files" @click="showFiles = tab.files; filter = 'all'">{{ tab.name }}</button>
        </div>
        <button v-if="!showFiles && unresolved" class="pb-3 text-xs font-medium text-amber-800 hover:underline dark:text-amber-300"
          @click="filter = 'unidentified'; showFiles = true">{{ unresolved }} <span class="hidden sm:inline">awaiting identification</span><span class="sm:hidden">unidentified</span></button>
      </div>
      <p v-if="library.inspectionError" role="alert" class="text-sm">{{ library.inspectionError }} <button class="underline" @click="library.inspect(true)">Retry inspection</button></p>
      <template v-if="showFiles">
        <p v-if="library.localError || library.mappingError" role="alert" class="text-sm">Some local folders couldn’t be verified. <button class="underline" @click="load(true)">Refresh</button></p>
        <p v-if="library.matching" class="text-sm text-muted-foreground">Matching folders…</p>
        <div v-if="folders.length" class="flex flex-wrap gap-2">
          <Button v-for="folder in folders" :key="folder.path" variant="outline" class="max-w-full" @click="selectedPath = folder.path">
            <FolderOpen /> <span class="truncate">Manage {{ folder.name }}</span>
          </Button>
        </div>
        <FileBrowser v-if="!library.inspectionError" :key="filter" :files="files" :initial-filter="filter" @review="chosen = $event" />
      </template>
      <div v-else-if="episodesLoading" role="status" class="flex items-center gap-2 py-8 text-sm"><Loader2 class="size-4 animate-spin" /> Reading episodes…</div>
      <p v-else-if="episodesFailed" role="alert" class="text-sm">Couldn’t load episodes. <button class="underline" @click="loadEpisodes">Retry</button></p>
      <EpisodeBrowser v-else :series="series" :episodes="episodes" :files="files" @review="chosen = $event" @files="showFiles = true" />
      <section v-if="related.length" class="space-y-3 pt-2">
        <h2 class="text-lg font-semibold">Related titles</h2>
        <div class="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
          <component v-for="item in related" :key="item.ID + item.Relation" :is="item.ShokoID ? 'RouterLink' : 'a'"
            v-bind="item.ShokoID ? { to: '/library/series/' + item.ShokoID } : { href: 'https://anidb.net/anime/' + item.ID, target: '_blank', rel: 'noopener noreferrer' }"
            class="flex min-w-0 items-center gap-3 rounded-xl border bg-card p-3 hover:border-primary">
            <Poster class="w-14 shrink-0" :src="dashboardPosterUrl(item.Poster)" :title="item.Title" />
            <span class="min-w-0 space-y-1">
              <span class="block text-xs font-medium text-primary">{{ seriesType(item.Relation) }}</span>
              <span class="line-clamp-2 wrap-anywhere text-sm font-semibold">{{ item.Title }}</span>
              <span class="flex items-center gap-1 text-xs text-muted-foreground">{{ seriesType(item.Type) }}
                <template v-if="!item.ShokoID">· AniDB <ArrowUpRight class="size-3" /></template>
              </span>
            </span>
          </component>
        </div>
      </section>
      <FolderDialog v-if="selected" :folder="selected" @close="selectedPath = ''" />
      <ShokoCorrection v-if="chosen" :file="chosen" @saved="saved" @close="chosen = undefined" />
    </template>
    <div v-else class="py-12 text-center text-muted-foreground">
      <Tv class="mx-auto mb-4 size-12 opacity-40" />
      <p class="font-medium text-foreground">Couldn’t load this series</p>
      <p class="mt-1 text-sm">Check your Shoko connection or try again.</p>
      <Button variant="outline" class="mt-4" @click="load(true)">Retry</Button>
    </div>
  </div>
</template>
