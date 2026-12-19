<script setup lang="ts">
import { computed } from 'vue'
import { useRouter } from 'vue-router'
import { BadgeCheck, Check, Ellipsis, FolderOpen, Layers, ListVideo, Search, Star } from 'lucide-vue-next'
import type { LibraryFolder, SeriesSummary } from '@/lib/types'
import { coverage, seriesType } from '@/lib/collection'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import Poster from './Poster.vue'

const props = defineProps<{
  title: string
  series?: SeriesSummary
  folders: LibraryFolder[]
  list: boolean
  movie: boolean
  online: boolean
  issues: number
  review?: string
}>()
const emit = defineEmits<{ folder: [path: string] }>()
const router = useRouter()
const first = computed(() => props.folders[0])
const fileCount = computed(() => first.value && ('seasons' in first.value ? first.value.episodes : first.value.files))
const complete = computed(() => !!props.series?.total && props.series.local >= props.series.total && !props.series.missing)
function open(files = false) {
  if (props.series) {
    router.push({ path: '/library/series/' + props.series.id, query: files ? { tab: 'files', filter: props.review } : {} })
  } else if (first.value) emit('folder', first.value.path)
}
</script>

<template>
  <article class="group relative min-w-0" :class="list ? 'flex items-center gap-2 py-2.5 pr-1' : ''">
    <button class="w-full min-w-0 rounded-lg text-left outline-offset-4 focus-visible:outline-2 focus-visible:outline-ring"
      :class="list ? 'flex flex-1 items-center gap-3' : 'block'" @click="open(!!review)">
      <Poster :src="series?.posterUrl" :title="title" :movie="movie"
        :class="list ? 'w-14 shrink-0' : 'mb-2 w-full shadow-sm motion-safe:transition-transform motion-safe:group-hover:-translate-y-0.5'">
        <span v-if="series?.rating && !list" class="absolute left-2 top-2 inline-flex items-center gap-1 rounded bg-slate-950/85 px-1.5 py-1 text-xs font-medium tabular-nums text-white">
          <Star class="size-3 fill-amber-400 text-amber-400" />{{ series.rating.toFixed(1) }}
        </span>
        <span v-if="!list && series?.total" class="absolute inset-x-0 bottom-0 flex h-1.5 bg-slate-950/65" aria-hidden="true">
          <span :class="complete ? 'bg-teal-400' : 'bg-amber-400'" :style="{ width: coverage(series.local, series.total) + '%' }" />
        </span>
      </Poster>
      <span class="block min-w-0 flex-1 space-y-1">
        <span v-if="series" class="flex flex-wrap gap-x-2 text-xs text-muted-foreground">
          <span>{{ seriesType(series.type) }}</span>
          <span>{{ series.airDate?.slice(0, 4) }}</span>
          <span v-if="series.rating && list" class="inline-flex items-center gap-1"><Star class="size-3 fill-amber-400 text-amber-500" />{{ series.rating.toFixed(1) }}</span>
        </span>
        <span class="line-clamp-2 wrap-anywhere text-[0.94rem] font-semibold leading-5 group-hover:text-primary" :title="title">{{ title }}</span>
        <span class="flex flex-wrap items-center gap-x-2 gap-y-1 text-xs tabular-nums text-muted-foreground">
          <template v-if="series">
            <span class="inline-flex items-center gap-1" :class="complete && 'text-teal-700 dark:text-teal-400'">
              <Check v-if="complete" class="size-3.5" :stroke-width="3" />{{ series.local }}/{{ series.total || '?' }} {{ movie ? 'local' : 'ep' }}
            </span>
            <span v-if="series.missing" class="text-amber-800 dark:text-amber-300">{{ series.missing }} missing</span>
            <span v-if="series.watched && list">{{ series.watched }} watched</span>
          </template>
          <template v-else>
            <span v-if="first && 'seasons' in first && first.seasons.length">{{ first.seasons.length }} {{ first.seasons.length === 1 ? 'season' : 'seasons' }}</span>
            {{ fileCount }} {{ fileCount === 1 ? 'file' : 'files' }}
            <span v-if="online" class="text-amber-800 dark:text-amber-300">Unmatched</span>
          </template>
          <span v-if="issues" class="font-medium text-amber-800 dark:text-amber-300">{{ issues }} to review</span>
        </span>
      </span>
    </button>
    <DropdownMenu>
      <DropdownMenuTrigger as-child>
        <button class="flex size-9 items-center justify-center rounded-full focus-visible:outline-2 focus-visible:outline-ring"
          :class="list ? 'shrink-0 hover:bg-muted' : 'absolute right-2 top-2 bg-slate-950/80 text-white hover:bg-slate-950'"
          :aria-label="'Actions for ' + title"><Ellipsis class="size-5" /></button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" :collision-padding="8" class="w-56">
        <DropdownMenuItem v-if="series" class="py-2.5" @select="open()"><Layers /> Episodes</DropdownMenuItem>
        <DropdownMenuItem v-if="series" class="py-2.5" @select="open(true)"><FolderOpen /> Files and matches</DropdownMenuItem>
        <DropdownMenuItem v-if="series" class="py-2.5" @select="router.push({ path: '/quality', query: { series: series.id } })"><BadgeCheck /> Release quality</DropdownMenuItem>
        <DropdownMenuItem v-for="folder in folders" :key="folder.path" class="py-2.5" @select="emit('folder', folder.path)">
          <FolderOpen /> <span class="truncate">{{ folders.length === 1 ? 'Manage folder' : folder.name }}</span>
        </DropdownMenuItem>
        <DropdownMenuItem v-if="series?.missing" class="py-2.5" @select="router.push({ path: '/missing', query: { series: series.id } })"><ListVideo /> Missing episodes</DropdownMenuItem>
        <DropdownMenuItem class="py-2.5" @select="router.push({ path: '/downloads', query: { tab: 'nyaa', q: title, series: series?.id } })"><Search /> Find releases</DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  </article>
</template>
