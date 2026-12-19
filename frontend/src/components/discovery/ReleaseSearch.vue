<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { ArrowLeft, ArrowUpRight, CheckCircle, Download, Loader2, Search, SlidersHorizontal, X } from 'lucide-vue-next'
import { useTransfers } from '@/stores/transfers'
import { useApi } from '@/composables/useApi'
import { useReleaseSearch, type SearchProps } from '@/composables/useReleaseSearch'
import { basename } from '@/lib/release'
import { listingUrl } from '@/lib/discovery'
import { formatSize } from '@/lib/utils'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import ReleaseLine from '@/components/quality/ReleaseLine.vue'
import ReleaseTable from '@/components/quality/ReleaseTable.vue'
import Poster from '@/components/library/Poster.vue'
import GuidePanel from './GuidePanel.vue'
import ReleaseEvidence from './ReleaseEvidence.vue'

const props = defineProps<SearchProps>()
const emit = defineEmits<{ step: []; back: []; clear: [] }>()
const busy = defineModel<boolean>('busy', { default: false })
const api = useApi()
const transfers = useTransfers()
const {
  query,
  locked,
  choices,
  chooseSeries,
  source,
  searched,
  loading,
  checking,
  error,
  notices,
  guideError,
  guideBusy,
  guides,
  context,
  series: title,
  episode,
  custom,
  submitted,
  rows,
  search,
  loadGuides,
} = useReleaseSearch(props)
const selected = ref<number>()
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
  return values
})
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
const candidate = computed(() => rows.value.find((r) => r.order === selected.value))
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
  if (!t || !title.value || !locked.value) return []
  const terms = [title.value.name]
  if (t.number && t.seasonal && t.number !== t.seasonal) terms.unshift(t.name + ' ' + String(t.number).padStart(2, '0'))
  if (props.entry?.query || props.initialQuery) terms.push(props.entry?.query || props.initialQuery!)
  return [...new Set(terms)].filter((q) => q !== searched.value)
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
function run(term?: string) {
  if (term) query.value = term
  limit.value = 20
  category.value = 'all'
  within.value = ''
  selected.value = undefined
  sent.value = addError.value = ''
  search()
}
function back() {
  sent.value = addError.value = ''
  selected.value = undefined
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
  <section ref="section" tabindex="-1" aria-label="Release discovery" class="min-w-0 scroll-mt-4 space-y-2.5 text-sm outline-none">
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
      <button class="inline-flex min-h-9 items-center gap-1 font-medium text-primary hover:underline" :disabled="busy" @click="back"><ArrowLeft class="size-4" /> Back to results</button>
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
    <template v-else>
      <form class="flex min-w-0 items-center gap-2" @submit.prevent="run()">
        <Input v-model="query" aria-label="Nyaa search query" placeholder="Anime title or episode" class="min-w-0 flex-1" />
        <Button type="button" variant="outline" size="icon" aria-label="Search filters" :aria-expanded="filtersOpen" :class="(source || category !== 'all' || within) && 'border-primary text-primary'" @click="filtersOpen = !filtersOpen"><SlidersHorizontal /></Button>
        <Button type="submit" aria-label="Search Nyaa" :disabled="loading || !query.trim()"><Loader2 v-if="loading" class="animate-spin" /><Search v-else /><span class="hidden sm:inline">Search</span></Button>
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
          <div v-if="shortcuts.length" class="flex flex-wrap items-center gap-x-3">
            <button v-for="q in shortcuts" :key="q" type="button" class="min-h-8 max-w-full text-left text-xs text-primary hover:underline" @click="run(q)">Search “{{ q }}”</button>
          </div>
        </div>
        <Button v-if="locked && !entry" size="icon-sm" variant="ghost" aria-label="Clear selected series and episode" :disabled="checking" @click="seriesId ? emit('clear') : chooseSeries()"><X /></Button>
      </div>
      <p v-else-if="context" class="text-xs text-muted-foreground wrap-anywhere">Global preferences · {{ profileText }}</p>
      <p v-if="loading || checking" role="status" class="flex items-center gap-2 py-2 text-muted-foreground">
        <Loader2 class="size-4 animate-spin" /> {{ loading ? 'Searching Nyaa…' : 'Checking your library and release guides…' }}
      </p>
      <p v-if="notices.length" role="status" class="text-xs text-amber-800 dark:text-amber-300">{{ notices.join(' ') }} Check for duplicates manually.</p>
      <GuidePanel v-if="guides || guideError" :guides="guides" :error="guideError" :busy="checking || guideBusy" :show-name="title?.name"
        @refresh="loadGuides(true)" @group="g => run('[' + g + '] ' + title?.name)" />
      <p v-if="error" role="alert" class="wrap-anywhere text-destructive">{{ error }}</p>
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
          <article v-for="row in shown.slice(0,limit)" :key="row.order" class="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-2 py-3.5"
            :class="row.recommended && 'border-l-2 border-l-teal-600 bg-teal-500/5 px-3 dark:border-l-teal-400'">
            <div class="min-w-0 flex-1 basis-72 space-y-1.5">
              <ReleaseEvidence :row="row" />
              <p class="font-medium leading-5 wrap-anywhere">{{ row.result.title }}</p>
              <ReleaseLine :release="row.release" />
            </div>
            <div class="flex min-w-0 grow basis-44 items-center justify-between gap-2 sm:grow-0 sm:basis-auto">
              <div class="flex flex-wrap items-center gap-x-2 gap-y-1 text-xs tabular-nums sm:block sm:text-right">
                <p class="font-medium">{{ row.result.size }}</p>
                <p class="text-muted-foreground">{{ row.result.seeders }} seeders · {{ row.result.leechers }} leechers</p>
              </div>
              <Button :variant="row.recommended ? 'default' : 'outline'" :disabled="checking" @click="selected = row.order">{{ row.current ? 'Compare' : 'Review' }}</Button>
            </div>
          </article>
        </div>
        <button v-if="!shown.length" class="min-h-9 text-primary hover:underline" @click="category='all'; within = ''">No matches. Clear filters</button>
        <Button v-if="shown.length > limit" size="sm" variant="outline" @click="limit += 20">More results ({{ limit }}/{{ shown.length }})</Button>
      </template>
      <p v-else-if="searched && !checking" class="py-4 text-muted-foreground">No results for “{{ searched }}”. Try another title or remove the episode number.</p>
      <p v-else-if="!loading && !error && !checking" class="py-3 text-muted-foreground">Search for a series or add an episode number, like S02E03. You can compare releases before downloading.</p>
    </template>
    <p v-if="!sent && transfers.status !== 'ready'" class="text-xs text-amber-800 dark:text-amber-300">
      <template v-if="transfers.status === 'unconfigured'"><RouterLink class="underline" to="/settings">Connect qBittorrent</RouterLink> to add releases.</template>
      <template v-else>Couldn’t check qBittorrent. <button class="underline" @click="transfers.refresh()">Retry</button></template>
    </p>
  </section>
</template>
