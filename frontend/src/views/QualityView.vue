<script setup lang="ts">
import { computed, onMounted, ref, shallowRef, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ArrowUpRight, Check, ChevronRight, CircleCheck, Layers, Loader2, RefreshCw, Search, SlidersHorizontal, Star, X } from 'lucide-vue-next'
import { useApi } from '@/composables/useApi'
import { useGuides } from '@/composables/useGuides'
import { useWebSocket } from '@/composables/useWebSocket'
import { useLibraryStore } from '@/stores/library'
import { preferences, qualityEpisodes, type QualityEpisode } from '@/lib/quality'
import { titleMatches } from '@/lib/collection'
import type { QualityProfile, SeriesSummary } from '@/lib/types'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import Poster from '@/components/library/Poster.vue'
import QualityProfileDialog from '@/components/quality/QualityProfileDialog.vue'
import ReleaseInspector from '@/components/quality/ReleaseInspector.vue'
import ReleaseLine from '@/components/quality/ReleaseLine.vue'
import GuidePanel from '@/components/discovery/GuidePanel.vue'

const api = useApi()
const route = useRoute()
const router = useRouter()
const library = useLibraryStore()
const catalog = shallowRef<SeriesSummary[]>([])
const profiles = shallowRef<Record<number, QualityProfile>>({})
const loading = ref(true)
const profileError = ref('')
const error = ref('')
const query = ref('')
const scope = computed(() => Number(route.query.series) || 0)
const editing = ref<number>()
const selected = ref(route.query.episode && scope.value ? scope.value + '/' + route.query.episode : '')
const search = ref(route.query.search === 'true')
const tab = ref<'upgrades' | 'duplicates' | 'all'>(scope.value ? 'all' : 'upgrades')
const unreviewed = ref(false)
const limit = ref(40)
const series = computed(() => new Map(catalog.value.map(t => [t.id, t])))
const activeTitle = computed(() => series.value.get(scope.value))
const { guides, guideError, guideBusy, resetGuides, loadGuides } = useGuides(() => ({ anidb:activeTitle.value?.anidb }))
watch([scope,loading], () => {
  resetGuides()
  if (!loading.value) loadGuides()
})
function findGroup(group: string) {
  if (!activeTitle.value) return
  router.push({path:'/downloads',query:{tab:'nyaa', series:scope.value, q:'[' + group + '] ' + activeTitle.value.name}})
}
const titles = computed(() => [...catalog.value].sort((a,b) => a.name.localeCompare(b.name)))
const profile = computed(() => preferences(profiles.value, scope.value))
const summary = computed(() => {
  const p = profile.value
  return [p.minimum ? p.minimum + 'p minimum' : 'Any resolution', p.codecs.join(' / '), p.sources.join(' / '),
    p.groups.join(', '), p.audio.join(' + '), p.dual && 'Dual audio'].filter(Boolean).join(' · ')
})
const files = computed(() => scope.value ? library.filesFor(scope.value) : library.files)
const episodes = computed(() => qualityEpisodes(files.value, catalog.value, profiles.value))
const detail = computed(() => episodes.value.find(e => e.key === selected.value))
const partial = computed(() => files.value.some(f => f.quality?.partial))
const scoped = computed(() => episodes.value.filter(e => !scope.value || e.series === scope.value))
const duplicates = computed(() => scoped.value.filter(e => e.versions.length > 1))
const pending = computed(() => duplicates.value.filter(e => e.ref.keep == null))
const upgrades = computed(() => scoped.value.filter(e => e.upgrade))
const tabs = computed(() => [
  { id: 'upgrades', label: 'Upgrades', count: upgrades.value.length },
  { id: 'duplicates', label: 'Duplicates', count: duplicates.value.length },
  { id: 'all', label: 'All', count: scoped.value.length },
] as const)
const filtered = computed(() => {
  const source = tab.value === 'all' ? scoped.value : tab.value === 'upgrades' ? upgrades.value
    : unreviewed.value ? pending.value : duplicates.value
  const term = query.value.toLowerCase().trim()
  if (!term) return source
  return source.filter(entry => {
    const title = series.value.get(entry.series)
    if (title && titleMatches(title,term)) return true
    return [entry.name, entry.label, entry.ref.title, ...entry.versions.flatMap(v =>
      [v.file.path, v.release.codec, v.release.group, v.release.source, ...v.release.audio])].some(v => v?.toLowerCase().includes(term))
  })
})
const groups = computed(() => {
  const bySeries = new Map<number, { title: QualityEpisode; list: QualityEpisode[] }>()
  for (const entry of filtered.value.slice(0,limit.value)) {
    if (!bySeries.has(entry.series)) bySeries.set(entry.series, { title: entry, list: [] })
    bySeries.get(entry.series)!.list.push(entry)
  }
  return [...bySeries.values()]
})
const empty = computed(() => {
  if (query.value) return 'No results match your search.'
  if (!scoped.value.length) return 'No verified episode releases found. Check your Shoko matches.'
  if (tab.value === 'duplicates') return unreviewed.value ? 'All duplicates reviewed.' : 'No duplicate releases found.'
  return 'No known upgrade needs under these preferences.'
})
watch([scope, tab, query, unreviewed], () => { limit.value = 40 })
watch(scope, () => {
  query.value = ''
  unreviewed.value = false
  selected.value = ''
  if (!library.inspected) load()
})
function changeScope(id: number) {
  router.replace({ path: '/quality', query: id ? { series: id } : {} })
}
function open(entry: QualityEpisode, find = false) {
  selected.value = entry.key
  search.value = find
}
function close() {
  selected.value = ''
  if (route.query.episode) router.replace({ path: '/quality', query: { series: scope.value } })
}
function saved(p: QualityProfile | null) {
  const next = { ...profiles.value }
  if (p) next[editing.value!] = p
  else delete next[editing.value!]
  profiles.value = next
  editing.value = undefined
}
let revision = 0
const needsRefresh = ref(false)
async function load(refresh = false) {
  const request = ++revision
  needsRefresh.value = false
  loading.value = true
  error.value = profileError.value = ''
  const prefs = api.qualityProfiles().then(p => { if (request === revision) profiles.value = p }).catch(() => {
    if (request !== revision) return
    profileError.value = 'Could not load preferences. Refresh before reviewing upgrades.'
  })
  try {
    await library.inspect(refresh, scope.value || undefined)
    if (request === revision && !library.inspectionError) {
      const titles = await api.catalog()
      if (request === revision) catalog.value = titles
    }
  } catch (e) {
    if (request !== revision) return
    error.value = e instanceof Error ? e.message : 'Could not read the catalog.'
  } finally {
    await prefs
    if (request === revision) loading.value = false
  }
}
onMounted(() => load())
function resync() {
  if (selected.value || editing.value != null || loading.value) needsRefresh.value = true
  else load()
}
const { on } = useWebSocket()
on('resync', resync)
on('shoko_verified', resync)
watch([selected, editing, loading], () => {
  if (needsRefresh.value && !selected.value && editing.value == null && !loading.value) load()
})
</script>

<template>
  <div class="mx-auto max-w-6xl space-y-5">
    <header class="flex flex-wrap items-center justify-between gap-2">
      <h1 class="text-2xl sm:text-4xl">Release quality</h1>
      <Button variant="outline" aria-label="Refresh quality" size="icon" :disabled="loading || library.inspecting" @click="load(true)">
        <RefreshCw :class="{ 'animate-spin': loading || library.inspecting }" />
      </Button>
    </header>
    <div v-if="loading" role="status" class="flex items-center gap-2 rounded-xl border bg-card p-5 text-sm">
      <Loader2 class="size-5 animate-spin text-primary" /> Checking releases and episode matches…
    </div>
    <div v-else-if="profileError || library.inspectionError || error" role="alert" class="space-y-3 rounded-xl border bg-card p-5 text-sm">
      <p class="wrap-anywhere">{{ profileError || library.inspectionError || error }}</p>
      <div class="flex items-center gap-4">
        <Button size="sm" variant="outline" @click="load(true)">Retry</Button>
        <RouterLink class="text-primary underline" to="/settings">Check Shoko settings</RouterLink>
      </div>
    </div>
    <template v-else>
      <div class="flex flex-col gap-3 sm:flex-row">
        <select :value="scope" class="filter-select min-w-0 max-w-full sm:max-w-xs" aria-label="Filter by anime"
          @change="changeScope(Number(($event.target as HTMLSelectElement).value))">
          <option :value="0">All anime</option>
          <option v-if="scope && !series.has(scope)" :value="scope">Series #{{ scope }}</option>
          <option v-for="t in titles" :key="t.id" :value="t.id">{{ t.name }}</option>
        </select>
        <div class="relative min-w-0 flex-1">
          <Search class="absolute top-2.5 left-3 size-4 text-muted-foreground" />
          <Input v-model="query" class="px-9" aria-label="Search releases" placeholder="Search releases…" />
          <button v-if="query" class="absolute top-0 right-0 p-2.5" aria-label="Clear search" @click="query = ''"><X class="size-4" /></button>
        </div>
      </div>
      <button class="flex w-full items-center gap-3 rounded-xl bg-[#11273c] p-4 text-left text-white hover:bg-[#193650] sm:px-5"
        :aria-label="scope ? 'Edit series preferences' : 'Edit global preferences'" @click="editing = scope">
        <SlidersHorizontal class="size-5 shrink-0 text-teal-300" />
        <span class="min-w-0 flex-1 space-y-1">
          <span class="block text-sm font-semibold">{{ scope ? (profiles[scope] ? 'Series preferences' : 'Using global preferences') : 'Global preferences' }}</span>
          <span class="line-clamp-2 wrap-anywhere text-xs leading-5 text-slate-200 sm:text-sm">{{ summary }}</span>
        </span>
        <span class="flex items-center gap-1 text-sm font-medium text-teal-200">Edit <ChevronRight class="size-4" /></span>
      </button>
      <GuidePanel v-if="guides || guideError" :guides="guides" :error="guideError" :busy="guideBusy" :show-name="activeTitle?.name"
        @refresh="loadGuides(true)" @group="findGroup" />
      <div class="flex items-end gap-3 border-b sm:gap-6" role="group" aria-label="Release views">
        <button v-for="t in tabs" :key="t.id" :aria-pressed="tab === t.id" @click="tab = t.id"
          class="flex min-w-0 flex-wrap items-center gap-x-1.5 border-b-2 border-transparent pb-2.5 text-xs font-medium text-muted-foreground aria-pressed:border-primary aria-pressed:text-primary sm:text-sm">
          {{ t.label }} <span class="tabular-nums">{{ t.count }}</span>
        </button>
      </div>
      <p v-if="partial" role="status" class="text-sm text-amber-800 dark:text-amber-300">Detailed Shoko metadata is unavailable. Showing basic information and filename hints.</p>
      <p v-if="selected && !detail" role="status" class="text-sm">This episode has no verified release now. <button class="underline" @click="close">Dismiss</button></p>
      <div class="flex flex-wrap items-center justify-between gap-2 text-xs text-muted-foreground">
        <label v-if="tab === 'duplicates'" class="flex cursor-pointer items-center gap-2 text-sm text-foreground">
          <input v-model="unreviewed" type="checkbox" class="size-4 accent-primary" /> Awaiting review ({{ pending.length }})
        </label>
        <span v-else-if="tab === 'upgrades'">Episodes appear here when every known release misses a preference. Missing details alone never trigger a suggestion.</span>
        <span v-else>Verified Shoko episode assignments, including alternate releases.</span>
        <span v-if="groups.some(g => g.list.some(e => e.best.release.inferred.size))">* Inferred from filename</span>
      </div>
      <div v-if="!groups.length" class="space-y-3 rounded-xl border bg-card p-8 text-center text-sm">
        <CircleCheck v-if="scoped.length && !query" class="mx-auto size-6 text-teal-600 dark:text-teal-300" />
        <p>{{ empty }}</p>
        <Button v-if="tab !== 'all' || query" variant="outline" size="sm" @click="tab = 'all'; query = ''">Show all episodes</Button>
        <Button v-else variant="outline" size="sm" as-child><RouterLink to="/missing?tab=unidentified">Check unidentified files</RouterLink></Button>
      </div>
      <section v-for="{ title, list } in groups" :key="title.series" class="overflow-hidden rounded-xl border bg-card">
        <header class="flex items-center gap-3 border-b bg-muted/50 px-3 py-2.5 sm:px-5">
          <RouterLink class="flex min-w-0 flex-1 items-center gap-3 hover:text-primary" :to="'/library/series/' + title.series">
            <Poster class="w-10 shrink-0" :src="title.poster" :title="title.name" />
            <span class="min-w-0 space-y-0.5">
              <span class="line-clamp-2 wrap-anywhere text-sm font-semibold sm:text-base">{{ title.name }}</span>
              <span class="block text-xs text-muted-foreground">{{ profiles[title.series] ? 'Custom preferences' : 'Global preferences' }}</span>
            </span>
          </RouterLink>
          <Button size="icon" variant="ghost" :aria-label="'Preferences for ' + title.name" @click="editing = title.series"><SlidersHorizontal /></Button>
        </header>
        <div class="divide-y">
          <article v-for="entry in list" :key="entry.key" class="flex flex-wrap items-center gap-x-4 gap-y-2 px-3 py-3.5 sm:px-5">
            <button class="flex min-w-0 flex-1 basis-64 items-start gap-3 text-left hover:text-primary" @click="open(entry)">
              <span class="min-w-10 max-w-20 rounded-md bg-muted px-1.5 py-1 text-center font-mono text-xs font-medium wrap-anywhere">{{ entry.label }}</span>
              <span class="min-w-0 flex-1 space-y-1.5">
                <span class="line-clamp-2 wrap-anywhere text-sm font-medium">{{ entry.ref.title || entry.name }}</span>
                <ReleaseLine :release="entry.best.release" />
                <span v-if="entry.versions.length > 1" class="flex flex-wrap items-center gap-1 text-xs text-muted-foreground">
                  <Layers class="size-3.5" /> {{ entry.versions.length }} versions
                  <span v-if="entry.ref.keep === 0" class="inline-flex items-center gap-1 text-teal-700 dark:text-teal-300"><Check class="size-3.5" />Keeping all</span>
                  <span v-else-if="entry.ref.keep" class="inline-flex items-center gap-1 text-teal-700 dark:text-teal-300"><Star class="size-3.5" />Preferred saved</span>
                </span>
              </span>
            </button>
            <div class="min-w-0 flex-1 basis-44 text-xs leading-5 wrap-anywhere">
              <template v-if="entry.upgrade">
                <p v-for="reason in entry.best.fit.reasons" :key="reason" class="text-amber-800 dark:text-amber-300">{{ reason }}</p>
                <p v-if="entry.best.fit.inferred" class="text-muted-foreground">Based on filename</p>
              </template>
              <p v-else-if="entry.best.fit.unknown.length" class="text-muted-foreground">Check {{ entry.best.fit.unknown.join(', ') }}</p>
              <p v-else-if="entry.best.fit.reasons.length" class="text-muted-foreground">Compare available versions</p>
              <p v-else class="inline-flex items-center gap-1 text-teal-700 dark:text-teal-300"><Check class="size-3.5" /> Meets preferences</p>
            </div>
            <div class="flex items-center gap-1">
              <Button size="sm" variant="outline" @click="open(entry)">{{ entry.versions.length > 1 ? 'Compare' : 'Details' }}</Button>
              <Button v-if="entry.upgrade" size="sm" variant="ghost" @click="open(entry,true)">Find upgrade <ArrowUpRight /></Button>
            </div>
          </article>
        </div>
      </section>
      <Button v-if="filtered.length > limit" size="sm" variant="outline" @click="limit += 40">More episodes ({{ limit }}/{{ filtered.length }})</Button>
      <QualityProfileDialog v-if="editing != null" :series="editing" :profiles="profiles" :name="series.get(editing)?.name || 'Series #' + editing"
        @saved="saved" @close="editing = undefined" />
      <ReleaseInspector v-if="detail" :key="detail.key" :series="series.get(detail.series)" :guides="guides" :entry="detail" :search="search" @close="close" />
    </template>
  </div>
</template>
