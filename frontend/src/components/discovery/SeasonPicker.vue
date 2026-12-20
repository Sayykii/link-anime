<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import {
  AlertTriangle,
  BookOpen,
  CalendarClock,
  Check,
  ChevronDown,
  ChevronLeft,
  ChevronRight,
  Download,
  Loader2,
  Minus,
  Search,
  X,
} from 'lucide-vue-next'
import { useSeasonPicker, type SeasonProps } from '@/composables/useSeasonPicker'
import { code, groupName, padded, queueLimit, type EpisodePlan, type EpisodeSlot } from '@/lib/season'
import type { Candidate } from '@/lib/discovery'
import { Button } from '@/components/ui/button'
import EpisodeRange from './EpisodeRange.vue'
import ReleaseEvidence from './ReleaseEvidence.vue'

const props = defineProps<SeasonProps>()
const panel = ref<HTMLElement>()
onMounted(() => {
  const top = panel.value?.getBoundingClientRect().top
  if (top && top > window.innerHeight * 0.35) panel.value?.scrollIntoView({ block: 'start' })
})
const emit = defineEmits<{ review: [row: Candidate, slot: EpisodeSlot] }>()
const {
  seasons,
  season,
  group,
  groups,
  page,
  seasonSlots,
  visible,
  plan,
  chosen,
  selected,
  breakdown,
  size,
  current,
  focus,
  details,
  overrides,
  gaps,
  needsGroup,
  toggle,
  toggleAll,
  sending,
  searching,
  searchTerm,
  searchError,
  remaining,
  stop,
  search,
  findRange,
  changePage,
  changeGroup,
  submit,
} = useSeasonPicker(props)

function tile(item: EpisodePlan) {
  const row = selected.value.get(item.slot.key)
  if (row) return { icon: Check, label: groupName(row) + ' selected', kind: 'chosen' }
  if (needsGroup(item)) return { icon: Minus, label: group.value + ' unavailable', kind: 'missing' }
  switch (item.status) {
    case 'owned':
      return { icon: BookOpen, label: 'In library', kind: 'locked' }
    case 'transfer':
    case 'local':
    case 'pending':
      return { icon: Download, label: item.reason, kind: 'locked' }
    case 'upcoming':
      return { icon: CalendarClock, label: 'Upcoming', kind: 'locked' }
    case 'review':
      return { icon: AlertTriangle, label: item.reason, kind: 'review' }
    case 'missing':
      return { icon: Minus, label: item.reason, kind: 'missing' }
    default:
      return { icon: undefined, label: 'Available', kind: 'available' }
  }
}
const tiles = computed(() => plan.value.map((item) => ({ item, ...tile(item) })))
const legend = computed(() => {
  const counts = { owned: 0, active: 0, upcoming: 0, review: 0, missing: 0 }
  for (const { item, kind } of tiles.value) {
    if (kind === 'review' || kind === 'missing') counts[kind]++
    else if (item.status === 'owned' || item.status === 'upcoming') counts[item.status]++
    else if (kind === 'locked') counts.active++
  }
  return counts
})
const available = computed(() => plan.value.filter((item) => item.choices.length && !needsGroup(item)))
const exceptions = computed(() => gaps.value.filter((item) => needsGroup(item)))
const preview = computed(() => (current.value ? [...current.value.choices, ...current.value.review] : []))
const caption = computed(() => (season.value ? 'Season ' + season.value : 'Absolute numbering'))
</script>

<template>
  <section ref="panel" class="min-w-0 scroll-mt-32 space-y-3 rounded-xl border bg-card p-3 sm:p-4 md:scroll-mt-16" aria-label="Smart season">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <h3 class="font-semibold">Smart season</h3>
      <select v-if="seasons.length > 1" v-model="season" aria-label="Choose season" class="filter-select max-w-full" :disabled="sending">
        <option v-for="s in seasons" :key="s" :value="s">{{ s ? 'Season ' + s : 'Absolute numbering' }}</option>
      </select>
      <span v-else-if="slots" class="text-xs text-muted-foreground">{{ caption }} · {{ seasonSlots.length }} episodes</span>
    </div>
    <template v-if="!slots">
      <p class="text-xs leading-relaxed text-muted-foreground">No Shoko episode list. Set the range to check on Nyaa. Use season 0 for absolute numbers.</p>
      <EpisodeRange label="Find episodes" :initial="context.target.season" :disabled="sending || searching || context.unchecked" @apply="findRange" />
    </template>
    <template v-if="plan.length">
      <div v-if="seasonSlots.length > queueLimit" class="flex items-center justify-between gap-2 text-xs">
        <Button size="icon" variant="outline" aria-label="Previous episodes" :disabled="sending || !page" @click="changePage(page-1)"><ChevronLeft /></Button>
        <span>{{ code(visible[0]!) }} – {{ code(visible[visible.length-1]!) }} · {{ seasonSlots.length }} total</span>
        <Button size="icon" variant="outline" aria-label="Next episodes" :disabled="sending || (page+1)*queueLimit >= seasonSlots.length" @click="changePage(page+1)"><ChevronRight /></Button>
      </div>
      <div class="flex min-w-0 flex-wrap items-center justify-between gap-2">
        <select v-model="group" aria-label="Choose a release group" class="filter-select max-w-full flex-1 basis-36 text-xs sm:max-w-64 sm:text-sm" :disabled="sending" @change="changeGroup">
          <option value="">Best per episode</option>
          <option v-for="name in groups" :key="name" :value="name">{{ name }} only</option>
        </select>
        <button type="button" class="min-h-10 text-xs font-medium text-primary hover:underline disabled:opacity-50" :disabled="sending || (!chosen.length && !available.length)" @click="toggleAll">
          {{ chosen.length ? 'Clear selection' : 'Select missing' }}
        </button>
      </div>
      <div v-if="searching" class="flex items-center gap-2 rounded-lg bg-muted/60 px-2 py-1 text-xs">
        <Loader2 class="size-4 shrink-0 animate-spin text-primary" />
        <span class="min-w-0 flex-1 wrap-anywhere" role="status">Finding missing episodes · {{ searchTerm }}</span>
        <Button size="sm" variant="ghost" @click="stop">Stop</Button>
      </div>
      <div v-else-if="searchError || remaining" class="flex flex-wrap items-center justify-between gap-2 text-xs">
        <p v-if="searchError" role="alert" class="text-amber-800 dark:text-amber-300 wrap-anywhere">{{ searchError }}</p>
        <Button v-if="remaining" size="sm" variant="outline" class="max-w-full" :disabled="sending" @click="search()"><Search /> Continue search ({{ remaining }})</Button>
      </div>
      <div class="grid grid-cols-6 gap-1 min-[360px]:gap-1.5 sm:grid-cols-8 lg:grid-cols-12" role="group" aria-label="Episode selection">
        <button v-for="{ item, icon, kind, label } in tiles" :key="item.slot.key" type="button"
          :aria-label="code(item.slot) + ' · ' + label" :title="code(item.slot) + ' · ' + label"
          :aria-pressed="kind === 'chosen' || kind === 'available' ? kind === 'chosen' : undefined"
          :aria-expanded="kind === 'review' || kind === 'missing' ? focus === item.slot.key : undefined"
          :disabled="sending || kind === 'locked'" @click="toggle(item)"
          class="relative flex min-h-12 min-w-0 flex-col items-center justify-center gap-0.5 rounded-lg border font-mono text-sm leading-4 font-semibold tracking-tight transition-colors focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2"
          :class="[
            kind === 'chosen' ? 'border-primary bg-primary text-primary-foreground hover:bg-primary/85' :
            kind === 'review' ? 'border-amber-500/60 bg-amber-500/10 text-amber-800 dark:text-amber-300' :
            kind === 'locked' ? 'border-transparent bg-muted/70 text-muted-foreground' :
            kind === 'missing' ? 'border-dashed text-muted-foreground hover:bg-muted' : 'bg-background hover:border-primary',
            focus === item.slot.key && 'ring-2 ring-ring ring-offset-1',
            item.slot.number > 999 && 'text-xs',
          ]">
          {{ padded(item.slot.number) }}
          <component :is="icon" v-if="icon" class="size-3.5" :stroke-width="2.5" /><span v-else class="size-3.5" />
        </button>
      </div>
      <div class="flex flex-wrap items-center gap-x-3 gap-y-1.5 text-xs text-muted-foreground">
        <span class="inline-flex items-center gap-1 font-medium text-primary"><Check class="size-3.5" />{{ chosen.length }} selected</span>
        <span v-if="legend.owned" class="inline-flex items-center gap-1"><BookOpen class="size-3.5" />{{ legend.owned }} owned</span>
        <span v-if="legend.active" class="inline-flex items-center gap-1"><Download class="size-3.5" />{{ legend.active }} active or pending</span>
        <span v-if="legend.upcoming" class="inline-flex items-center gap-1"><CalendarClock class="size-3.5" />{{ legend.upcoming }} upcoming</span>
        <span v-if="legend.review" class="inline-flex items-center gap-1 text-amber-800 dark:text-amber-300"><AlertTriangle class="size-3.5" />{{ legend.review }} to check</span>
        <span v-if="legend.missing" class="inline-flex items-center gap-1"><Minus class="size-3.5" />{{ legend.missing }} unavailable</span>
      </div>

      <div v-if="current" class="min-w-0 space-y-2 rounded-lg bg-muted/50 px-3 py-2 text-xs">
        <div class="flex items-center justify-between gap-2">
          <strong class="wrap-anywhere">{{ code(current.slot) }} · {{ needsGroup(current) ? group + ' unavailable' : current.reason || 'Choose a release' }}</strong>
          <Button size="icon-sm" variant="ghost" aria-label="Close episode details" @click="focus=''"><X /></Button>
        </div>
        <article v-for="row in preview" :key="row.hash || row.result.magnet" class="space-y-1.5 border-t py-2">
          <p class="font-medium wrap-anywhere">{{ row.result.title }}</p>
          <ReleaseEvidence :row="row" />
          <div class="flex flex-wrap items-center gap-2">
            <span class="mr-auto text-muted-foreground">{{ row.result.size }} · {{ row.result.seeders }} seeders</span>
            <Button size="sm" variant="outline" :disabled="sending || searching" @click="emit('review',row,current.slot)">Review</Button>
            <Button v-if="current.choices.includes(row)" size="sm" :disabled="sending || selected.get(current.slot.key)?.hash === row.hash"
              @click="overrides.set(current.slot.key,row.hash); focus=''">{{ selected.get(current.slot.key)?.hash === row.hash ? 'Selected' : 'Use this' }}</Button>
          </div>
        </article>
        <Button v-if="!current.slot.reason && !current.choices.length" size="sm" variant="outline" :disabled="searching || sending || context.unchecked" @click="search(current)"><Search /> Search for {{ code(current.slot) }}</Button>
      </div>

      <div v-if="breakdown.length" class="divide-y border-y text-xs">
        <div v-for="part in breakdown" :key="part.name" class="flex items-start justify-between gap-2 py-2.5">
          <div class="min-w-0 wrap-anywhere">
            <p class="font-semibold">{{ part.name }} · {{ part.count }} {{ part.count === 1 ? 'episode' : 'episodes' }}</p>
            <p class="mt-1 font-mono text-muted-foreground">{{ part.numbers }}</p>
          </div>
          <span class="shrink-0 tabular-nums text-muted-foreground">{{ part.size }}</span>
        </div>
      </div>
      <div v-if="exceptions.length" class="max-h-44 divide-y overflow-auto text-xs">
        <div v-for="item in exceptions" :key="item.slot.key" class="flex flex-wrap items-center justify-between gap-1 py-1.5">
          <span class="min-w-0 wrap-anywhere">{{ code(item.slot) }} · {{ selected.has(item.slot.key) ? groupName(selected.get(item.slot.key)!) + ' allowed' : group + ' unavailable' }}</span>
          <button v-if="selected.has(item.slot.key)" class="min-h-9 font-medium text-primary hover:underline" @click="overrides.delete(item.slot.key)">Undo</button>
          <button v-else class="min-h-9 max-w-full font-medium text-primary wrap-anywhere hover:underline" @click="overrides.set(item.slot.key,item.choices[0]!.hash)">Allow {{ groupName(item.choices[0]!) }}</button>
        </div>
      </div>
      <button v-if="available.length || chosen.length" type="button" class="flex min-h-9 items-center gap-1 text-xs font-medium text-primary hover:underline" :aria-expanded="details" @click="details=!details">
        <ChevronDown class="size-4" :class="details && 'rotate-180'" />{{ details ? 'Hide releases' : 'View or change releases' }}
      </button>
      <div v-if="details" class="max-h-72 divide-y overflow-y-auto text-xs">
        <div v-for="item in plan.filter(p=>p.choices.length)" :key="item.slot.key" class="space-y-1.5 py-2">
          <label class="flex min-w-0 items-center gap-2">
            <strong class="font-mono">{{ code(item.slot) }}</strong>
            <select class="filter-select min-w-0 flex-1 text-xs" :aria-label="'Release for '+code(item.slot)" :value="selected.get(item.slot.key)?.hash || ''"
              :disabled="sending" @change="overrides.set(item.slot.key,($event.target as HTMLSelectElement).value)">
              <option value="">Skip</option>
              <option v-for="row in item.choices" :key="row.hash" :value="row.hash">{{ groupName(row) }} · {{ row.result.size }} · {{ row.result.seeders }} seeders</option>
            </select>
          </label>
          <p v-if="selected.has(item.slot.key)" class="text-muted-foreground wrap-anywhere">{{ selected.get(item.slot.key)!.result.title }}</p>
          <button class="min-h-8 font-medium text-primary" @click="focus=item.slot.key">See details</button>
        </div>
      </div>
      <p v-if="legend.review || legend.missing" class="text-xs leading-relaxed text-muted-foreground">Tap a warning or dash to check an episode. Only selected episodes will be queued.</p>
      <p v-else-if="!chosen.length && !available.length" role="status" class="text-xs text-muted-foreground">No missing aired episodes to queue.</p>
      <div class="sticky bottom-0 z-10 -mb-2 bg-card py-2">
        <Button class="h-auto min-h-11 w-full whitespace-normal shadow-sm max-[360px]:gap-1 max-[360px]:text-[13px] disabled:bg-muted disabled:text-muted-foreground disabled:opacity-100" :disabled="sending || !chosen.length || context.unchecked || searching || checkingGuides" @click="submit">
          <Loader2 v-if="sending || searching || checkingGuides" class="animate-spin" /><Download v-else />
          <span v-if="sending">Submitting…</span>
          <span v-else-if="searching">Finding releases…</span>
          <span v-else-if="checkingGuides">Checking guides…</span>
          <span v-else-if="chosen.length">Queue {{ chosen.length }} {{ chosen.length === 1 ? 'episode' : 'episodes' }} · <span class="inline-block">{{ size }}</span></span>
          <span v-else>No episodes selected</span>
        </Button>
      </div>
    </template>
  </section>
</template>
