<script setup lang="ts">
import { computed, ref } from 'vue'
import { ArrowUpRight, Star } from 'lucide-vue-next'
import type { SeriesExtras, ShokoSeries } from '@/lib/types'
import { seriesPosterUrl, shokoImageUrl } from '@/lib/utils'
import { alternateTitles, formattedAirDate, seriesType, synopsis } from '@/lib/collection'
import Poster from './Poster.vue'

const props = defineProps<{ series: ShokoSeries; extras?: SeriesExtras }>()
const expanded = ref(false)
const fullTitle = ref(false)
const longTitle = computed(() => props.series.Name.length > 60)
const alternatives = computed(() => alternateTitles(props.series))
const description = computed(() => synopsis(props.series.Description || props.series.AniDB?.Description))
const more = computed(() => alternatives.value.length || props.extras?.sourceMaterial || (description.value?.length ?? 0) > 100)
const genres = computed(() => {
  const data = props.series.TMDB
  return [...new Set([...(data?.Shows ?? []), ...(data?.Movies ?? [])].flatMap(m => m.Genres ?? []))]
})
const backdrop = computed(() => {
  const images = props.series.Images.Backdrops
  const uid = (images?.find(b => b.Preferred) ?? images?.[0])?.UID
  return uid && shokoImageUrl(uid)
})
const rating = computed(() => {
  const r = props.series.AniDB?.Rating
  return r?.MaxValue && r.Value > 0 ? (10 * r.Value / r.MaxValue).toFixed(1) : ''
})
const dates = computed(() => {
  const a = props.series.AniDB
  return [...new Set([a?.AirDate, a?.EndDate].filter(Boolean).map(formattedAirDate))].join(' – ')
})
</script>

<template>
  <section class="relative isolate overflow-hidden rounded-xl bg-[#101c2d] text-white">
    <div v-if="backdrop" class="absolute inset-0 -z-20 bg-cover bg-center" :style="{ backgroundImage: 'url(' + backdrop + ')' }" />
    <div class="absolute inset-0 -z-10 bg-linear-to-r from-[#101c2d] via-[#101c2d]/95 to-[#101c2d]/70" />
    <div class="grid grid-cols-[25%_1fr] items-start gap-4 p-4 sm:grid-cols-[9rem_1fr] sm:gap-x-6 sm:p-6 lg:grid-cols-[11rem_1fr]">
      <Poster :src="seriesPosterUrl(series.Images)" :title="series.Name" :movie="series.AniDB?.Type === 'Movie'" eager
        class="w-full shadow-xl ring-1 ring-white/15 sm:row-span-2" />
      <div class="min-w-0 space-y-2 wrap-anywhere">
        <div class="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs font-medium text-slate-200">
          <span>{{ seriesType(series.AniDB?.Type) }}</span>
          <span v-if="extras?.firstAirSeason">{{ extras.firstAirSeason }}</span>
          <span v-if="rating" class="inline-flex items-center gap-1" title="AniDB rating out of 10">
            <Star class="size-3.5 fill-amber-400 text-amber-400" /> {{ rating }}
          </span>
        </div>
        <h1 class="max-w-3xl text-balance leading-tight" :class="[
          series.Name.length > 35 ? 'text-xl sm:text-3xl lg:text-4xl' : 'text-3xl sm:text-4xl lg:text-5xl',
          longTitle && !fullTitle && 'line-clamp-4',
        ]">{{ series.Name }}</h1>
        <button v-if="longTitle" class="text-xs font-medium text-teal-300 hover:underline" :aria-expanded="fullTitle" @click="fullTitle = !fullTitle">
          {{ fullTitle ? 'Collapse title' : 'Show full title' }}
        </button>
        <p v-if="dates" class="text-xs text-slate-300">{{ dates }}</p>
      </div>
      <div class="col-span-full min-w-0 max-w-3xl space-y-3 wrap-anywhere text-sm sm:col-start-2">
        <p v-if="extras?.studios.length || genres.length" class="text-slate-200">
          <strong v-if="extras?.studios.length" class="mr-3 font-semibold text-teal-300">{{ extras.studios.join(', ') }}</strong>
          {{ genres.join(' · ') }}
        </p>
        <div v-if="description || alternatives.length || extras?.sourceMaterial">
          <p v-if="description" class="leading-relaxed text-slate-200" :class="expanded || !more ? 'whitespace-pre-line' : 'line-clamp-3'">{{ description }}</p>
          <dl v-if="expanded" class="mt-2 grid grid-cols-[auto_1fr] gap-x-4 gap-y-1 text-xs">
            <template v-for="alternative in alternatives" :key="alternative.label">
              <dt class="text-slate-300">{{ alternative.label }}</dt><dd>{{ alternative.name }}</dd>
            </template>
            <template v-if="extras?.sourceMaterial"><dt class="text-slate-300">Source</dt><dd>{{ extras.sourceMaterial }}</dd></template>
          </dl>
          <button v-if="more" class="py-1 font-medium text-teal-300 hover:underline" :aria-expanded="expanded" @click="expanded = !expanded">
            {{ expanded ? 'Show less' : alternatives.length ? 'More details and titles' : 'More details' }}
          </button>
        </div>
        <div class="flex flex-wrap items-center gap-x-5 gap-y-2 text-sm font-medium">
          <a v-if="extras?.webUrl" class="inline-flex items-center gap-1 hover:underline" :href="extras.webUrl" target="_blank" rel="noopener noreferrer">Open Shoko <ArrowUpRight class="size-4" /></a>
          <RouterLink v-else-if="extras" to="/settings" class="hover:underline">Set Shoko browser URL</RouterLink>
          <a v-if="series.IDs.AniDB" class="inline-flex items-center gap-1 hover:underline" :href="'https://anidb.net/anime/' + series.IDs.AniDB" target="_blank" rel="noopener noreferrer">AniDB <ArrowUpRight class="size-4" /></a>
        </div>
      </div>
    </div>
  </section>
</template>
