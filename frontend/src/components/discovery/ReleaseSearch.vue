<script setup lang="ts">
import { computed, nextTick, ref, shallowRef, watch } from 'vue'
import {
  ArrowLeft,
  ArrowUpRight,
  CheckCircle,
  Download,
  Layers,
  ListChecks,
  Loader2,
  Plus,
  Search,
  SlidersHorizontal,
  X,
} from 'lucide-vue-next'
import { useTransfers } from '@/stores/transfers'
import { useDownloadQueue } from '@/stores/downloadQueue'
import { useApi } from '@/composables/useApi'
import { useReleaseSearch, type SearchProps } from '@/composables/useReleaseSearch'
import { basename } from '@/lib/release'
import { episodeDiscovery, listingUrl, type Candidate } from '@/lib/discovery'
import { padded, queueLimit, rangeChoices, type EpisodeSlot } from '@/lib/season'
import { formatSize } from '@/lib/utils'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import ReleaseLine from '@/components/quality/ReleaseLine.vue'
import ReleaseTable from '@/components/quality/ReleaseTable.vue'
import Poster from '@/components/library/Poster.vue'
import GuidePanel from './GuidePanel.vue'
import ReleaseEvidence from './ReleaseEvidence.vue'
import EpisodeRange from './EpisodeRange.vue'
import SelectionBar from './SelectionBar.vue'
import SeasonPicker from './SeasonPicker.vue'

const props = defineProps<SearchProps>()
const emit = defineEmits<{ step: []; back: []; clear: [] }>()
const busy = defineModel<boolean>('busy', { default: false })
const api = useApi()
const transfers = useTransfers()
const queue = useDownloadQueue()
const {
  query,
  locked,
  choices,
  chooseSeries,
  source,
  searched,
  retryTerm,
  seasonTerms,
  loading,
  submitting,
  checking,
  error,
  notices,
  guideError,
  guideBusy,
  guides,
  context,
  evidence,
  quick,
  slots,
  results,
  searchMore,
  series: title,
  episode,
  custom,
  submitted,
  rows,
  search,
  loadGuides,
} = useReleaseSearch(props)
const selected = ref<number>()
const reviewing = shallowRef<EpisodeSlot>()
const mode = ref<'browse' | 'multi' | 'season'>(props.planSeason != null ? 'season' : 'browse')
const picks = ref(new Map<string, string>())
const rangeMessage = ref('')
const fixedOrder = shallowRef<Map<number, number>>()
const quickByOrder = computed(() => new Map(quick.value.map((c) => [c.row.order, c])))
const canPlan = computed(
  () =>
    !props.entry &&
    !!context.value?.target.name &&
    !context.value.target.movie &&
    !choices.value.length &&
    (!slots.value || slots.value.length > 0)
)
const selection = computed(() =>
  quick.value
    .filter((c) => picks.value.get(c.slot.key) === c.row.hash)
    .sort((a, b) => (a.slot.season ?? 0) - (b.slot.season ?? 0) || a.slot.number - b.slot.number)
)
const selectedOrders = computed(() => new Set(selection.value.map((c) => c.row.order)))
const sent = ref('')
const section = ref<HTMLElement>()
const addError = ref('')
const limit = ref(20)
const sort = ref('recommended')
const category = ref('all')
const filtersOpen = ref(false)
const within = ref('')
const filter = computed(() =>
  within.value
    .toLowerCase()
    .trim()
    .split(/[.\s_-]+/)
    .filter(Boolean)
)
const shown = computed(() => {
  const values = rows.value.filter((row) => {
    if (!filter.value.every((t) => row.result.title.toLowerCase().includes(t))) return false
    switch (category.value) {
      case 'matches':
        return ['match', 'series'].includes(row.identity.kind)
      case 'packs':
        return row.identity.kind === 'pack'
      case 'review':
        return ['ambiguous', 'wrong'].includes(row.identity.kind) || !!row.warnings.length
      case 'seadex':
        return !!row.pick
      default:
        return true
    }
  })
  if (sort.value === 'seeders') values.sort((a, b) => b.result.seeders - a.result.seeders)
  if (sort.value === 'original') values.sort((a, b) => a.order - b.order)
  const order = fixedOrder.value
  if (order && sort.value === 'recommended')
    values.sort((a, b) => (order.get(a.order) ?? Infinity) - (order.get(b.order) ?? Infinity))
  return values
})
const visibleChoices = computed(() => {
  const visible = new Set(shown.value.map((r) => r.order))
  return quick.value.filter((c) => visible.has(c.row.order))
})
function clearSelection() {
  picks.value.clear()
  rangeMessage.value = ''
}
function setMode(value: typeof mode.value) {
  clearSelection()
  mode.value = value
}
function toggle(row: Candidate) {
  const choice = quickByOrder.value.get(row.order)
  if (!choice) return
  const key = choice.slot.key
  if (picks.value.get(key) === row.hash) picks.value.delete(key)
  else if (picks.value.has(key) || picks.value.size < queueLimit) picks.value.set(key, row.hash)
  rangeMessage.value = ''
}
function selectRange(season: number | undefined, first: number, last: number) {
  const choices = rangeChoices(visibleChoices.value, season, first, last)
  if (choices.length) picks.value = new Map(choices.map((c) => [c.slot.key, c.row.hash]))
  const gaps = last - first + 1 - choices.length
  rangeMessage.value = choices.length
    ? choices.length + ' selected' + (gaps ? ' · ' + gaps + ' without an eligible result. Try Smart season.' : '.')
    : 'No eligible matches in this range. Your selection is unchanged.'
}
function remove(hash: string) {
  for (const [key, value] of picks.value) if (value === hash) picks.value.delete(key)
}
function canSelect(row: Candidate) {
  const choice = quickByOrder.value.get(row.order)
  return !!choice && (picks.value.size < queueLimit || picks.value.has(choice.slot.key))
}
function addOne(row: Candidate) {
  const choice = quickByOrder.value.get(row.order)
  if (!choice || choice.row.hash !== row.hash) return
  // Keep the list under the user's finger while live transfer evidence
  // changes the rank of the release they just picked.
  fixedOrder.value ??= new Map(rows.value.map((r, i) => [r.order, i]))
  queue.add([choice], false)
}
function reviewEpisode(row: Candidate, slot: EpisodeSlot) {
  const order = results.value.indexOf(row.result)
  if (order < 0) return
  reviewing.value = slot
  selected.value = order
}
const profileText = computed(() => {
  const p = context.value?.profile
  return (
    p &&
    [
      p.minimum ? p.minimum + 'p minimum' : 'Any resolution',
      p.groups.join(' > '),
      p.codecs.join(' / '),
      p.sources.join(' / '),
      p.audio.join(' + '),
      p.dual && 'Dual audio',
    ]
      .filter(Boolean)
      .join(' · ')
  )
})
const candidate = computed(() => {
  if (selected.value == null) return
  const result = results.value[selected.value]
  if (reviewing.value && evidence.value && result)
    return episodeDiscovery(results.value, evidence.value).rank([result], reviewing.value.target)[0]
  return rows.value.find((r) => r.order === selected.value)
})
const columns = computed(() => {
  const row = candidate.value
  if (!row) return []
  const current = row.current?.best
  const proposed = { name: 'Nyaa result', release: row.release, size: row.result.size }
  return current
    ? [
        {
          name: row.current?.ref.keep ? 'Preferred' : 'Current',
          release: current.release,
          size: current.file.size ? formatSize(current.file.size) : '',
        },
        proposed,
      ]
    : [proposed]
})
const shortcuts = computed(() => {
  const t = context.value?.target
  const season = seasonTerms.value
  if (!t || !title.value || (!locked.value && !season)) return []
  const terms = [...(season?.alternatives ?? []), title.value.name]
  if (season?.primary) terms.unshift(season.primary)
  if (t.number && t.seasonal && t.number !== t.seasonal)
    terms.unshift((season?.base ?? t.name) + ' ' + padded(t.number))
  if (props.entry?.query || props.initialQuery) terms.push(props.entry?.query || props.initialQuery!)
  return [...new Set(terms)].filter((q) => q !== searched.value && !(retryTerm.value && q === t.name))
})
function shortcutLabel(term: string) {
  const base = seasonTerms.value?.base
  if (!base) return term
  if (term === title.value?.name) return 'Shoko title'
  if (term === base) return 'Title only'
  return term.startsWith(base + ' ') ? term.slice(base.length + 1) : term
}
const manualSeason = ref<number>()
const manualTerm = computed(() => {
  const n = manualSeason.value
  if (seasonTerms.value && n && Number.isInteger(n) && n > 0 && n < 100)
    return seasonTerms.value.base + ' S' + padded(n)
})
watch([selected, sent], async () => {
  await nextTick()
  emit('step')
  section.value?.focus({ preventScroll: true })
  if (!props.entry) section.value?.scrollIntoView({ block: 'start' })
})
watch([sort, category, filter], () => {
  limit.value = 20
})
watch(searched, () => {
  fixedOrder.value = undefined
  clearSelection()
})
function run(term?: string) {
  if (term) query.value = term
  limit.value = 20
  category.value = 'all'
  within.value = ''
  selected.value = undefined
  reviewing.value = undefined
  setMode('browse')
  sent.value = addError.value = ''
  search(term ? 'literal' : 'search')
}
function back() {
  sent.value = addError.value = ''
  selected.value = undefined
  reviewing.value = undefined
}
async function download() {
  const row = candidate.value
  if (!row || busy.value || checking.value || sent.value || row.blocked || transfers.status !== 'ready') return
  const { result, hash } = row
  addError.value = ''
  busy.value = true
  try {
    await api.addQbitTorrent(result.magnet, undefined, hash || undefined, result.title)
    submitted.value.add(hash || result.magnet)
    sent.value = result.title
    await transfers.refresh()
  } catch (e) {
    addError.value = e instanceof Error ? e.message : 'Could not add this download.'
    await transfers.refresh()
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <section ref="section" tabindex="-1" aria-label="Release discovery" class="min-w-0 scroll-mt-20 space-y-2.5 text-sm outline-none md:scroll-mt-4">
    <button v-if="entry && (!candidate || sent)" :disabled="busy" class="inline-flex min-h-8 items-center gap-1 text-primary hover:underline" @click="emit('back')">
      <ArrowLeft class="size-4" /> Back to releases
    </button>
    <div v-if="sent" role="status" class="space-y-3 rounded-xl border p-4">
      <p class="flex items-center gap-2 font-semibold text-teal-700 dark:text-teal-300"><CheckCircle class="size-5" /> Submitted to qBittorrent</p>
      <p class="wrap-anywhere">{{ sent }}</p>
      <p>Your current files and links are unchanged. Review the destination in Link when the download finishes.</p>
      <div class="flex flex-wrap gap-2">
        <Button variant="outline" @click="back">Back to results</Button>
        <Button as-child><RouterLink to="/downloads?tab=torrents">View downloads</RouterLink></Button>
      </div>
    </div>
    <template v-else-if="candidate && context">
      <button class="inline-flex min-h-9 items-center gap-1 font-medium text-primary hover:underline" :disabled="busy" @click="back"><ArrowLeft class="size-4" /> {{ reviewing ? 'Back to season' : 'Back to results' }}</button>
      <div class="space-y-1.5 wrap-anywhere">
        <p v-if="candidate.current" class="text-xs text-muted-foreground">Current · {{ basename(candidate.current.best.file.path) }}</p>
        <h3 class="font-semibold">{{ candidate.result.title }}</h3>
        <p class="flex flex-wrap items-center gap-x-3 text-xs text-muted-foreground">
          {{ candidate.result.seeders }} seeders · {{ candidate.result.leechers }} leechers
          <a v-if="listingUrl(candidate.result)" :href="listingUrl(candidate.result)" class="inline-flex min-h-7 items-center gap-1 text-primary hover:underline" target="_blank" rel="noopener noreferrer">View on Nyaa <ArrowUpRight class="size-3.5" /></a>
        </p>
        <ReleaseEvidence :row="candidate" detail />
      </div>
      <ReleaseTable :columns="columns" :profile="context.profile" :guides="guides" />
      <p v-if="candidate.identity.kind === 'pack'" class="font-medium text-amber-800 dark:text-amber-300">Confirming downloads the entire pack. Verify which episodes it covers first.</p>
      <p v-else-if="['ambiguous','wrong'].includes(candidate.identity.kind)" class="font-medium text-amber-800 dark:text-amber-300">This upload could be for another episode. Only confirm if you have checked it yourself.</p>
      <p v-if="notices.length" class="text-amber-800 dark:text-amber-300">{{ notices.join(' ') }}</p>
      <p class="text-xs text-muted-foreground">Only the selected torrent will be added to qBittorrent. Your existing files and links stay in place.</p>
      <p v-if="addError" role="alert" class="wrap-anywhere text-destructive">{{ addError }}</p>
      <Button v-if="candidate.pending" as-child>
        <RouterLink :to="{path:'/activity', query:{tab:'inbox',match:candidate.pending.id}}">Review RSS approval</RouterLink>
      </Button>
      <Button v-else class="w-full" :disabled="busy || checking || !!candidate.blocked || transfers.status !== 'ready'" @click="download">
        <Loader2 v-if="busy" class="animate-spin" /><Download v-else />{{ candidate.blocked || 'Confirm download' }}
      </Button>
    </template>
    <div v-show="!sent && !candidate" class="space-y-2.5">
      <form class="flex min-w-0 items-center gap-2" @submit.prevent="run()">
        <Input v-model="query" aria-label="Nyaa search query" placeholder="Anime title or episode" class="min-w-0 flex-1" />
        <Button type="button" variant="outline" size="icon" aria-label="Search filters" :aria-expanded="filtersOpen" :class="(source || category !== 'all' || within) && 'border-primary text-primary'" @click="filtersOpen = !filtersOpen"><SlidersHorizontal /></Button>
        <Button type="submit" aria-label="Search Nyaa" :disabled="submitting || !query.trim()"><Loader2 v-if="submitting" class="animate-spin" /><Search v-else /><span class="hidden sm:inline">Search</span></Button>
      </form>
      <div v-if="filtersOpen" class="grid min-w-0 grid-cols-1 items-end gap-2 rounded-lg bg-muted/50 p-2 text-xs sm:grid-cols-3">
        <label class="grid gap-1">Nyaa filter
          <select v-model="source" aria-label="Nyaa filter" class="filter-select">
            <option value="">All uploads</option>
            <option value="trusted">Trusted only</option>
            <option value="noremakes">No remakes</option>
          </select>
        </label>
        <label class="grid gap-1">Release type
          <select v-model="category" aria-label="Release type" class="filter-select text-xs">
              <option value="all">All results</option><option value="matches">Matches</option><option value="packs">Packs</option>
              <option value="review">Check manually</option><option value="seadex">SeaDex picks</option>
            </select>
        </label>
        <label class="grid gap-1">Filter results<Input v-model="within" placeholder="Group or format" /></label>
        <p class="text-muted-foreground sm:col-span-3">Search again to apply the Nyaa filter. Release type and text filter the current list.</p>
      </div>
      <label v-if="choices.length" class="grid min-w-0 gap-1 text-xs">
        Choose the series to check its files and preferences
        <select class="filter-select w-full" aria-label="Choose Shoko series" :disabled="checking" @change="chooseSeries(Number(($event.target as HTMLSelectElement).value))">
          <option value="" selected disabled>Choose Shoko series…</option>
          <option v-for="s in choices" :key="s.id" :value="s.id">{{ s.name }} {{ s.airDate?.slice(0,4) }} · #{{ s.id }}</option>
        </select>
      </label>
      <div v-if="title && context" class="flex min-w-0 items-start gap-3">
        <Poster v-if="!entry" :src="title.posterUrl" :title="title.name" class="w-12 shrink-0" />
        <div class="min-w-0 flex-1 space-y-1 wrap-anywhere">
          <p v-if="!entry" class="font-semibold">{{ title.name }} <span class="text-primary">{{ episode }}</span>
            <span v-if="episode && context.target.seasonal && context.target.number !== context.target.seasonal" class="text-xs font-normal text-muted-foreground"> · AniDB {{ context.target.number }}</span>
          </p>
          <p v-if="context.current" class="text-xs"><strong>In library</strong> · {{ basename(context.current.best.file.path) }}</p>
          <p class="text-xs leading-5 text-muted-foreground">
            <RouterLink class="font-medium text-primary hover:underline" :to="{path:'/quality',query:{series:title.id}}">{{ entry || custom ? 'Quality preferences' : 'Global preferences' }}</RouterLink> · {{ profileText }}
          </p>
          <p v-if="retryTerm && results.length" role="status" class="text-xs leading-5 text-muted-foreground">Also searched “{{ retryTerm }}”.</p>
          <div v-if="!seasonTerms && shortcuts.length" class="flex flex-wrap items-center gap-x-3">
            <button v-for="q in shortcuts" :key="q" type="button" class="min-h-8 max-w-full text-left text-xs text-primary hover:underline" @click="run(q)">Search “{{ q }}”</button>
          </div>
        </div>
        <Button v-if="locked && !entry" size="icon-sm" variant="ghost" aria-label="Clear selected series and episode" :disabled="checking" @click="seriesId ? emit('clear') : chooseSeries()"><X /></Button>
      </div>
      <p v-else-if="context" class="text-xs text-muted-foreground wrap-anywhere">Global preferences · {{ profileText }}<span v-if="!entry && !checking && !choices.length && !notices.length"> · No Shoko match. Check your library before adding.</span></p>
      <div v-if="seasonTerms && shortcuts.length && !checking && mode === 'browse'" role="group" aria-label="Alternative searches" class="flex flex-wrap items-center gap-1.5 text-xs">
        <span class="text-muted-foreground">Try</span>
        <button v-for="q in shortcuts" :key="q" type="button" :aria-label="'Search “' + q + '”'" :title="q"
          class="min-h-9 max-w-full rounded-md border bg-background px-2 text-left font-medium text-primary wrap-anywhere hover:bg-muted" @click="run(q)">{{ shortcutLabel(q) }}</button>
      </div>
      <p v-if="loading || checking" role="status" class="flex items-center gap-2 py-2 text-muted-foreground">
        <Loader2 class="size-4 shrink-0 animate-spin" /> <span class="wrap-anywhere">{{ loading ? (retryTerm ? 'Trying “' + retryTerm + '”…' : 'Searching Nyaa…') : 'Checking your library and release guides…' }}</span>
      </p>
      <p v-if="notices.length" role="status" class="text-xs text-amber-800 dark:text-amber-300">{{ notices.join(' ') }} Check for duplicates manually.</p>
      <div v-if="canPlan && searched && !checking" class="flex flex-wrap gap-2">
        <Button :variant="mode === 'season' ? 'secondary' : 'default'" class="min-h-10 grow sm:grow-0" :aria-pressed="mode === 'season'"
          :disabled="mode !== 'season' && evidence?.unchecked" @click="setMode(mode === 'season' ? 'browse' : 'season')">
          <ArrowLeft v-if="mode === 'season'" /><Layers v-else />{{ mode === 'season' ? 'Back to results' : 'Smart season' }}
        </Button>
        <Button v-if="mode !== 'season' && rows.length" variant="outline" class="min-h-10 grow sm:grow-0" :aria-pressed="mode === 'multi'"
          :disabled="mode !== 'multi' && !quick.length" @click="setMode(mode === 'multi' ? 'browse' : 'multi')">
          <X v-if="mode === 'multi'" /><ListChecks v-else />{{ mode === 'multi' ? 'Cancel selection' : 'Select' }}
        </Button>
      </div>
      <SeasonPicker v-if="mode === 'season' && canPlan && evidence && searched && !checking"
        :slots="slots" :context="evidence" :results="results" :searched="searched" :initial="planSeason"
        :search-more="searchMore" :paused="!!candidate || !!sent" :checking-guides="guideBusy"
        @review="reviewEpisode" />
      <div v-if="mode === 'multi'" class="space-y-2 rounded-xl bg-muted/50 p-3">
        <EpisodeRange :slots="visibleChoices.map(c=>c.slot)" label="Select range" @apply="selectRange" />
        <p class="text-xs leading-relaxed text-muted-foreground">Select range picks one release per episode from these results and replaces your selection. Choose another version to swap it in.</p>
        <p v-if="rangeMessage" role="status" class="text-xs font-medium text-primary">{{ rangeMessage }}</p>
      </div>
      <GuidePanel v-if="guides || guideError" :guides="guides" :error="guideError" :busy="checking || guideBusy" :show-name="title?.name"
        @refresh="loadGuides(true)" @group="g => run('[' + g + '] ' + (seasonTerms?.broad ?? title?.name))" />
      <p v-if="error" role="alert" class="wrap-anywhere text-destructive"><template v-if="retryTerm">Couldn’t search for “{{ retryTerm }}”. </template>{{ error }}</p>
      <template v-if="mode !== 'season' || !canPlan || checking">
        <template v-if="rows.length">
          <div class="flex flex-wrap items-center justify-between gap-2 border-t pt-3">
            <span class="text-xs font-medium tabular-nums" role="status">{{ shown.length }} of {{ rows.length }} results</span>
            <div class="flex max-w-full flex-wrap gap-2">
              <select v-model="sort" aria-label="Sort results" class="filter-select text-xs">
                <option value="recommended">Recommended</option><option value="seeders">Most seeders</option><option value="original">Nyaa order</option>
              </select>
            </div>
          </div>
          <p class="text-xs text-muted-foreground">* Estimated from the release title</p>
          <div class="divide-y border-y">
            <article v-for="row in shown.slice(0,limit)" :key="row.order" class="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1.5 py-3"
              :class="row.recommended && 'border-l-2 border-l-teal-600 bg-teal-500/5 px-2 sm:px-3 dark:border-l-teal-400'">
              <div class="flex min-w-0 flex-1 basis-72 items-start">
                <label v-if="mode === 'multi'" class="flex min-h-10 w-9 shrink-0 cursor-pointer items-start pt-0.5">
                  <input type="checkbox" class="size-5 cursor-pointer accent-primary disabled:cursor-not-allowed disabled:opacity-40"
                    :aria-label="'Select ' + row.result.title" :checked="selectedOrders.has(row.order)"
                    :disabled="!canSelect(row)"
                    @change="toggle(row)" />
                </label>
                <div class="min-w-0 flex-1 space-y-1.5">
                  <ReleaseEvidence :row="row" />
                  <p class="font-medium leading-5 wrap-anywhere">{{ row.result.title }}</p>
                  <ReleaseLine :release="row.release" />
                </div>
              </div>
              <div class="flex min-w-0 grow basis-44 flex-wrap items-center justify-between gap-2 sm:grow-0 sm:basis-auto">
                <div class="text-xs tabular-nums sm:text-right">
                  <p class="font-medium">{{ row.result.size }}</p>
                  <p class="text-muted-foreground">{{ row.result.seeders }} seeders<span class="hidden sm:inline"> · {{ row.result.leechers }} leechers</span></p>
                </div>
                <div class="ml-auto flex max-w-full flex-wrap items-center justify-end gap-1">
                  <Button :variant="mode === 'browse' && quickByOrder.has(row.order) ? 'ghost' : row.recommended && entry ? 'default' : 'outline'" class="min-h-10 px-2" :disabled="checking" @click="selected = row.order">{{ row.current ? 'Compare' : 'Review' }}</Button>
                  <Button v-if="mode === 'browse' && quickByOrder.has(row.order)" class="min-h-10 gap-1 has-[>svg]:px-2.5" :variant="row.recommended ? 'default' : 'outline'"
                    :aria-label="'Download ' + row.result.title" @click="addOne(row)"><Plus /> Download</Button>
                  <Button v-else-if="mode === 'browse' && !entry && queue.held.has(row.hash)" variant="secondary" disabled class="min-h-10 w-26">
                    <Loader2 v-if="queue.pending.has(row.hash)" class="animate-spin" /><ListChecks v-else /> In queue
                  </Button>
                </div>
              </div>
            </article>
          </div>
          <button v-if="!shown.length" class="min-h-9 text-primary hover:underline" @click="category='all'; within = ''">No matches. Clear filters</button>
          <Button v-if="shown.length > limit" size="sm" variant="outline" @click="limit += 20">More results ({{ limit }}/{{ shown.length }})</Button>
        </template>
        <div v-else-if="searched && !checking" class="space-y-2 py-4 text-muted-foreground wrap-anywhere">
          <p>No results for <template v-if="retryTerm">“{{ title?.name }}” or </template>“{{ searched }}”. {{ seasonTerms ? 'Try another search above.' : 'Try another title or remove the episode number.' }}</p>
          <form v-if="seasonTerms && !seasonTerms.season && !entry && !episodeId" class="flex flex-wrap items-center gap-2 text-xs" @submit.prevent="manualTerm && run(manualTerm)">
            <p class="basis-full">Shoko didn’t confirm a single season. Choose one to search without the year.</p>
            <label class="inline-flex items-center gap-2 text-foreground">Season
              <input v-model.number="manualSeason" type="number" min="1" max="99" inputmode="numeric" required class="filter-select w-16 text-base" />
            </label>
            <Button type="submit" variant="outline" class="text-foreground" :disabled="!manualTerm">Search season</Button>
          </form>
        </div>
        <p v-else-if="!loading && !error && !checking" class="py-3 text-muted-foreground">Search for a series or add an episode number, like S02E03. You can compare releases before downloading.</p>
        <SelectionBar v-if="mode === 'multi'" :choices="selection" :missing="picks.size-selection.length" @remove="remove" @clear="clearSelection" @sent="setMode('browse')" />
      </template>
    </div>
    <p v-if="!sent && transfers.status !== 'ready'" class="text-xs text-amber-800 dark:text-amber-300">
      <template v-if="transfers.status === 'unconfigured'"><RouterLink class="underline" to="/settings">Connect qBittorrent</RouterLink> to add releases.</template>
      <template v-else>Couldn’t check qBittorrent. <button class="underline" @click="transfers.refresh()">Retry</button></template>
    </p>
  </section>
</template>
