<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { ArrowUpRight, CalendarClock, Check, CircleDashed, Download, Eye, LayoutGrid, List, Search, TriangleAlert } from 'lucide-vue-next'
import { coverage, filesForEpisodes, formattedAirDate, problem, synopsis } from '@/lib/collection'
import { episodeCode, episodeGroups, episodeQuery, episodeState, episodeTitle, indexTransfers, placement, transferLabel } from '@/lib/episodes'
import type { ShokoEpisode, ShokoReview, ShokoSeries } from '@/lib/types'
import { useTransfers } from '@/stores/transfers'
import { useLibraryStore } from '@/stores/library'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import LibraryFile from './LibraryFile.vue'

const props = defineProps<{ series: ShokoSeries; episodes: ShokoEpisode[]; files: ShokoReview[]; stale?: boolean }>()
const emit = defineEmits<{ review: [file: ShokoReview]; files: []; inspect: [refresh?: boolean] }>()
const library = useLibraryStore()
const transfers = useTransfers()
const lookup = computed(() => indexTransfers(transfers.status === 'ready' ? transfers.torrents : []))
const filesByEpisode = computed(() => filesForEpisodes(props.series.IDs.ID, props.files))
const movie = computed(() => props.series.AniDB?.Type === 'Movie')
const list = ref(false)
const limits = ref<Record<string, number>>({})
const selected = ref<number>()
const styles = {
  Local: 'bg-teal-500/10 text-teal-800 dark:text-teal-300',
  Missing: 'bg-rose-500/10 text-rose-800 dark:text-rose-300',
  Downloading: 'bg-sky-500/10 text-sky-800 dark:text-sky-300',
  Upcoming: 'bg-muted text-muted-foreground',
  Undated: 'border border-dashed text-muted-foreground',
  'Not local': 'bg-muted text-muted-foreground',
}
function info(ep: ShokoEpisode) {
  const a = ep.AniDB
  const p = placement(ep.TMDB?.Episodes)
  const regular = a?.Type === 'Episode'
  const transfer = !ep.Size && regular && lookup.value(props.series.Name, a.EpisodeNumber, props.series.AniDB?.Title, p)
  const files = filesByEpisode.value.get(ep.IDs.ID) ?? []
  const issue = files.some(problem)
  const state: keyof typeof styles = ep.Size ? 'Local' : transfer ? 'Downloading' : regular ? episodeState(a?.AirDate) : 'Not local'
  const label = transfer ? transferLabel(transfer) : state
  const icon = ep.Size ? (ep.Watched ? Eye : Check) : transfer ? Download : state === 'Upcoming' ? CalendarClock : CircleDashed
  const number = (regular && p ? p.EpisodeNumber : a?.EpisodeNumber) ?? ep.IDs.ID
  const title = episodeTitle(ep)
  const code = episodeCode(ep)
  const summary = [code, title, label, ep.Watched && 'Watched', issue && 'Check files'].filter(Boolean).join(' · ')
  return { ep, code, number, title, summary, label, icon, transfer, state, files, issue, seasonal: regular && p }
}
const groups = computed(() => episodeGroups(props.episodes, movie.value).map(g => ({ ...g, list: g.list.map(info) })))
const current = computed(() => selected.value != null ? groups.value.flatMap(g => g.list).find(x => x.ep.IDs.ID === selected.value) : undefined)
watch([selected, () => props.stale], () => {
  if (current.value?.ep.Size && !props.stale) emit('inspect')
})
const counts = computed(() => {
  const main = groups.value.flatMap(g => g.list).filter(row => row.ep.AniDB?.Type === 'Episode')
  const count = (state: string) => main.filter(row => row.state === state).length
  return { total: main.length, local: count('Local'), missing: count('Missing'), downloading: count('Downloading'),
    upcoming: count('Upcoming'), watched: main.filter(row => row.ep.Watched).length }
})
function review(file: ShokoReview) {
  selected.value = undefined
  emit('review', file)
}
</script>

<template>
  <div v-if="groups.length" class="space-y-5">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div class="flex min-w-0 flex-1 basis-44 flex-wrap items-center gap-x-3 gap-y-1.5 text-sm tabular-nums">
        <strong v-if="counts.total" class="text-teal-700 dark:text-teal-300">{{ counts.local }} of {{ counts.total }} local</strong>
        <span v-if="counts.watched" class="inline-flex items-center gap-1"><Eye class="size-4" /> {{ counts.watched }} watched</span>
        <RouterLink v-if="counts.missing" class="text-rose-700 hover:underline dark:text-rose-300" :to="{ path: '/missing', query: { series: series.IDs.ID } }">{{ counts.missing }} missing</RouterLink>
        <RouterLink v-if="counts.downloading" class="text-sky-700 hover:underline dark:text-sky-300" :to="{ path: '/missing', query: { series: series.IDs.ID, tab: 'downloading' } }">{{ counts.downloading }} in Downloads</RouterLink>
        <span v-if="counts.upcoming" class="text-muted-foreground">{{ counts.upcoming }} upcoming</span>
      </div>
      <div class="flex gap-1 rounded-lg border p-1">
        <Button size="sm" aria-label="Grid" :variant="list ? 'ghost' : 'secondary'" :aria-pressed="!list" @click="list = false"><LayoutGrid /> <span class="hidden sm:inline">Grid</span></Button>
        <Button size="sm" aria-label="Titles" :variant="list ? 'secondary' : 'ghost'" :aria-pressed="list" @click="list = true"><List /> <span class="hidden sm:inline">Titles</span></Button>
      </div>
    </div>
    <section v-for="group in groups" :key="group.name" class="space-y-3 rounded-xl border bg-card p-4 sm:p-5">
      <div class="flex flex-wrap items-center gap-3">
        <h2 class="font-semibold">{{ group.name }}</h2>
        <div class="h-1.5 w-16 overflow-hidden rounded-full bg-muted sm:w-24">
          <div class="h-full bg-teal-600 dark:bg-teal-400" :style="{ width: coverage(group.local, group.list.length) + '%' }" />
        </div>
        <span class="text-xs tabular-nums text-muted-foreground">{{ group.local }}/{{ group.list.length }} local</span>
      </div>
      <div :class="list ? 'divide-y' : 'grid grid-cols-[repeat(auto-fill,minmax(3.25rem,1fr))] gap-2'">
        <button v-for="row in group.list.slice(0, limits[group.name] ?? 100)" :key="row.ep.IDs.ID"
          class="relative flex min-w-0 items-center rounded-md text-sm outline-offset-2 hover:ring-2 hover:ring-primary/50 focus-visible:outline-2 focus-visible:outline-ring"
          :class="list ? 'w-full flex-wrap gap-2 px-1 py-3 text-left sm:gap-4' : ['h-14 flex-col justify-center gap-1', styles[row.state]]"
          :aria-label="row.summary" :title="row.summary" @click="selected = row.ep.IDs.ID">
          <span class="font-semibold tabular-nums" :class="list && 'min-w-8 text-xs'">{{ list ? row.code : String(row.number).padStart(2, '0') }}</span>
          <span v-if="list" class="min-w-0 flex-1 basis-32 wrap-anywhere">{{ row.title }}
            <span class="block text-xs text-muted-foreground">{{ formattedAirDate(row.ep.AniDB?.AirDate) || 'Air date unknown' }}</span>
          </span>
          <span class="inline-flex items-center gap-1 text-xs" :class="list && [styles[row.state], 'rounded px-2 py-1']">
            <component :is="row.icon" class="size-3.5" /><template v-if="list">{{ row.label }}</template>
          </span>
          <TriangleAlert v-if="row.issue" class="size-3.5 text-amber-700 dark:text-amber-300" :class="!list && 'absolute top-1 right-1'" />
        </button>
      </div>
      <Button v-if="group.list.length > (limits[group.name] ?? 100)" variant="outline" size="sm"
        @click="limits[group.name] = (limits[group.name] ?? 100) + 100">Show more episodes</Button>
    </section>
  </div>
  <p v-else class="py-8 text-center text-sm text-muted-foreground">No visible episodes for this series.</p>
  <Dialog v-if="current" open @update:open="open => { if (!open) selected = undefined }">
    <DialogContent class="max-h-[90dvh] grid-cols-1 overflow-y-auto sm:max-w-xl">
      <DialogHeader class="min-w-0 text-left">
        <p class="pr-5 text-xs font-medium text-primary">{{ current.code }} <span v-if="current.seasonal">· AniDB episode {{ current.ep.AniDB?.EpisodeNumber }}</span></p>
        <DialogTitle class="wrap-anywhere">{{ current.title }}</DialogTitle>
        <DialogDescription class="wrap-anywhere">{{ series.Name }} · {{ formattedAirDate(current.ep.AniDB?.AirDate) || 'Air date unknown' }}</DialogDescription>
      </DialogHeader>
      <div class="flex flex-wrap items-center gap-3 text-sm">
        <span class="inline-flex items-center gap-1.5 rounded px-2 py-1" :class="styles[current.state]">
          <component :is="current.icon" class="size-4" /> {{ current.label }} {{ current.ep.Watched ? '· Watched' : '' }}
        </span>
        <a v-if="current.ep.IDs.AniDB" class="inline-flex items-center gap-1 hover:underline" :href="'https://anidb.net/episode/' + current.ep.IDs.AniDB" target="_blank" rel="noopener noreferrer">AniDB <ArrowUpRight class="size-4" /></a>
      </div>
      <p v-if="current.ep.Description || current.ep.AniDB?.Description" class="wrap-anywhere text-sm text-muted-foreground">{{ synopsis(current.ep.Description || current.ep.AniDB?.Description) }}</p>
      <div v-if="!current.ep.Size" class="flex flex-wrap gap-2">
        <Button v-if="current.transfer" variant="outline" as-child><RouterLink to="/downloads?tab=torrents"><Download /> View transfer</RouterLink></Button>
        <Button as-child><RouterLink :to="{ path:'/downloads', query:{ ...episodeQuery(series.Name, current.ep, movie).query, series:series.IDs.ID, episode:current.ep.IDs.ID } }"><Search /> Find releases</RouterLink></Button>
      </div>
      <section v-if="current.ep.Size || current.files.length" class="min-w-0 border-t pt-4">
        <h3 class="font-semibold">Episode files</h3>
        <p v-if="stale" class="mt-2 text-sm text-muted-foreground">Reconnect to verify files.</p>
        <p v-else-if="library.inspecting" class="mt-2 text-sm text-muted-foreground">Checking local files…</p>
        <p v-else-if="library.inspectionError" class="mt-2 text-sm">{{ library.inspectionError }} <button class="underline" @click="emit('inspect', true)">Retry</button></p>
        <p v-else-if="!current.files.length" class="mt-2 text-sm text-muted-foreground">
          Shoko reports a file, but no matching path was verified in this library.
          <button class="underline" @click="selected = undefined; emit('files')">Check files and matches</button>
        </p>
        <div class="divide-y">
          <LibraryFile v-for="file in current.files" :key="file.path" :file="file" @review="review" />
        </div>
      </section>
    </DialogContent>
  </Dialog>
</template>
