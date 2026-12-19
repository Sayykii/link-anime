<script setup lang="ts">
import { computed, ref } from 'vue'
import { ArrowUpRight, ChevronDown, RefreshCw, Search } from 'lucide-vue-next'
import type { Guides } from '@/lib/types'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'

const props = defineProps<{ guides?: Guides; error: string; busy: boolean; showName?: string }>()
defineEmits<{ refresh: []; group: [name: string] }>()
const picks = computed(() => {
  const values = props.guides?.series?.picks ?? []
  return [...values]
    .sort((a, b) => Number(b.best) - Number(a.best))
    .filter((pick, i, all) => all.findIndex((p) => p.hash === pick.hash) === i)
})
const sources = computed(() =>
  [
    {
      key: 'seadex',
      name: 'SeaDex',
      url: props.guides?.series ? 'https://seadex.moe/' + props.guides.anilist + '/' : 'https://seadex.moe/about/',
    },
    {
      key: 'trash',
      name: 'TRaSH Guides',
      url: 'https://trash-guides.info/Sonarr/sonarr-setup-quality-profiles-anime/',
    },
    { key: 'mapping', name: 'AniDB mapping', url: 'https://github.com/Fribb/anime-lists' },
  ].map((s) => ({ ...s, status: props.guides?.sources[s.key] }))
)
const cached = computed(() => sources.value.some((s) => s.status?.failed || s.status?.stale))
const missing = computed(() => sources.value.some((s) => !s.status?.available))
const source = ref<'bd' | 'web'>('bd')
const filter = ref('')
const tiers = computed(() => {
  const values = props.guides?.tiers
  const term = filter.value.trim().toLowerCase()
  const names = new Map<number, string[]>()
  for (const [key, tier] of Object.entries(values?.[source.value] ?? {})) {
    if (!key.includes(term)) continue
    if (!names.has(tier)) names.set(tier, [])
    names.get(tier)!.push(values?.labels?.[key] || key)
  }
  return [...names]
    .sort(([a], [b]) => a - b)
    .map(([tier, groups]) => ({
      tier,
      groups: groups.sort((a, b) => a.localeCompare(b)).join(' · '),
    }))
})
</script>

<template>
  <details class="group/guides text-xs">
    <summary class="flex min-h-9 cursor-pointer list-none flex-wrap items-center gap-x-2 gap-y-1 py-1 font-medium">
      <ChevronDown class="size-4 shrink-0 text-muted-foreground group-open/guides:rotate-180" />
      <span class="text-primary">Release guides</span>
      <span v-if="guides?.refreshing" role="status">Updating…</span>
      <span v-else-if="error || missing || cached" class="text-amber-800 dark:text-amber-300">{{ error || missing ? 'Partial coverage' : 'Using older data' }}</span>
      <span v-else-if="!picks.length" class="font-normal text-muted-foreground">SeaDex and TRaSH</span>
      <span v-if="picks.length" class="min-w-0 wrap-anywhere">SeaDex {{ picks[0]?.best ? 'pick' : 'alternative' }} for this title · {{ picks[0]?.group }}</span>
    </summary>
    <div class="space-y-3 rounded-lg bg-muted/50 p-3 leading-5">
      <div v-if="guides?.series" class="space-y-1">
        <p v-if="guides.series.unmuxed">SeaDex’s ideal release still needs assembly. Check the available alternatives.</p>
        <p v-if="guides.series.incomplete" class="text-amber-800 dark:text-amber-300">SeaDex marks this entry incomplete.</p>
        <div v-for="p in picks" :key="p.hash" class="flex flex-wrap items-center justify-between gap-1">
          <div class="min-w-0 flex-1 basis-36 wrap-anywhere">
            <strong>{{ p.group }}</strong> · {{ p.best ? 'Best' : 'Alternative' }}{{ p.dual ? ' · Dual audio' : '' }}
            <p v-if="p.tags?.length" class="text-amber-800 dark:text-amber-300">{{ p.tags.join(' · ') }}</p>
            <a v-if="p.nyaa" class="flex w-fit items-center gap-1 text-primary underline-offset-2 hover:underline" :href="'https://nyaa.si/view/' + p.nyaa" target="_blank" rel="noopener noreferrer">Nyaa listing <ArrowUpRight class="size-3" /></a>
          </div>
          <Button v-if="showName" size="sm" variant="outline" @click="$emit('group',p.group)"><Search /> Find group</Button>
        </div>
        <p v-if="!picks.length">No public Nyaa releases listed for this entry.</p>
      </div>
      <p v-else-if="showName && guides?.sources.seadex?.available">No mapped SeaDex entry. Airing shows often have no pick yet.</p>
      <p>SeaDex badges require an exact torrent hash. TRaSH tiers use the group and source. Your profile takes priority. <a class="text-primary underline" href="https://thewiki.moe/guides/quality/" target="_blank" rel="noopener noreferrer">Guide to airing releases</a></p>
      <details v-if="guides?.sources.trash?.available" class="group/tiers">
        <summary class="flex min-h-9 cursor-pointer list-none items-center gap-1 font-medium text-primary">
          <ChevronDown class="size-4 group-open/tiers:rotate-180" /> Browse group tiers
        </summary>
        <div class="space-y-2 pb-2">
          <p>Tier 1 is the highest for each source. A group can have different rankings for disc and web releases.</p>
          <div class="flex flex-wrap gap-2">
            <select v-model="source" class="filter-select text-xs" aria-label="Tier source">
              <option value="bd">BD / DVD</option><option value="web">WEB</option>
            </select>
            <Input v-model="filter" type="search" aria-label="Filter release groups" class="min-w-0 flex-1 basis-32" placeholder="Find a group…" />
          </div>
          <div role="region" aria-label="Release group tiers" tabindex="0" class="max-h-56 divide-y overflow-y-auto rounded-lg border bg-card px-3">
            <div v-for="row in tiers" :key="row.tier" class="grid grid-cols-[auto_1fr] gap-x-3 py-2">
              <span class="font-semibold tabular-nums">Tier {{ row.tier }}</span>
              <span class="min-w-0 wrap-anywhere">{{ row.groups }}</span>
            </div>
            <p v-if="!tiers.length" class="py-2">No matching groups for this source.</p>
          </div>
        </div>
      </details>
      <div class="divide-y border-y">
        <div v-for="s in sources" :key="s.key" class="flex flex-wrap justify-between gap-x-2 py-1.5">
          <a :href="s.url" class="inline-flex items-center gap-1 font-medium text-primary hover:underline" target="_blank" rel="noopener noreferrer">{{ s.name }}<ArrowUpRight class="size-3" /></a>
          <span v-if="s.status?.available" class="text-muted-foreground">{{ s.status.failed || s.status.stale ? 'Cached' : 'Updated' }} {{ new Date(s.status.updated*1000).toLocaleString() }}</span>
          <span v-else>Unavailable</span>
        </div>
      </div>
      <p v-if="error" role="alert" class="wrap-anywhere text-destructive">{{ error }}</p>
      <div class="flex flex-wrap items-center justify-between gap-2">
        <span class="text-muted-foreground">Updates daily. A provider outage keeps the last saved rankings.</span>
        <Button size="sm" variant="outline" :disabled="busy || guides?.refreshing" @click="$emit('refresh')">
          <RefreshCw :class="{ 'animate-spin':guides?.refreshing }" /> Refresh guides
        </Button>
      </div>
    </div>
  </details>
</template>
