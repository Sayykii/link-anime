<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { ArrowLeft, ArrowRight, Bookmark, ChevronRight, CircleAlert, FileVideo, FolderOpen, Layers, Link, Loader2, RotateCcw, Trash2 } from 'lucide-vue-next'
import { useApi } from '@/composables/useApi'
import { formatSize } from '@/lib/utils'
import { requestFor, sameRelease, type BatchRow } from '@/lib/batch'
import type { LinkBatch, Show } from '@/lib/types'
import { Button } from '@/components/ui/button'
import ShowPicker from './ShowPicker.vue'

defineProps<{
  shows: Show[]
  movies: string[]
  folderMap: Record<string, { shokoId: number; name: string; posterUrl?: string }>
}>()
const rows = defineModel<BatchRow[]>({ required: true })
const emit = defineEmits<{ back: []; confirm: [batch: LinkBatch]; edited: [] }>()
const api = useApi()
const preview = ref<LinkBatch>()
const error = ref('')
const refresh = ref(0)
const bulkSeason = ref(1)
const bulkType = ref<'movie' | 'series'>('series')
const requests = computed(() => rows.value.map(requestFor))
const results = computed(() => preview.value?.results ?? [])
const count = computed(() => results.value.reduce((sum, r) => sum + r.linked, 0))
const size = computed(() => results.value.reduce((sum, r) => sum + r.size, 0))
const skipped = computed(() => results.value.reduce((sum, r) => sum + r.skipped, 0))
const blocked = computed(() => results.value.some(r => r.failed || r.conflicts) || rows.value.some(r => r.match === 'Ambiguous'))
const labels = { ready: 'New link', same: 'Already linked', collision: 'Batch collision', conflict: 'Name conflict', failed: 'Failed', linked: 'Linked' }

function validSeason(n: number) {
  return Number.isSafeInteger(n) && n >= 0
}

watch([requests, refresh], ([items], _, cleanup) => {
  preview.value = undefined
  error.value = ''
  if (items.some(item => !validSeason(item.season) || Object.values(item.seasonMap ?? {}).some(n => !validSeason(n)))) {
    error.value = 'Enter a whole season number of zero or higher.'
    return
  }
  let stale = false
  const timer = setTimeout(async () => {
    try {
      const checked = await api.previewBatch(items)
      if (!stale) preview.value = checked
    } catch (e) {
      if (!stale) error.value = e instanceof Error ? e.message : 'Couldn’t check these destinations.'
    }
  }, 200)
  cleanup(() => { stale = true; clearTimeout(timer) })
}, { immediate: true, flush: 'sync' })

function update(index: number, patch: Partial<BatchRow>) {
  rows.value = rows.value.map((row, i) => {
    if (i !== index) return row
    const unresolved = row.match === 'Ambiguous' && patch.name == null && !patch.type
    return { ...row, match: unresolved ? 'Ambiguous' : 'Manual', ...patch }
  })
  emit('edited')
}

function remember(index: number) {
  const chosen = rows.value[index]!
  rows.value = rows.value.map((row, i) => {
    if (!sameRelease(chosen.source, row.source)) return row
    return { ...row, remember: i === index && !row.remember }
  })
}

function remove(index: number) {
  const next = rows.value.filter((_, i) => i !== index)
  rows.value = next
  if (!next.length) emit('back')
  emit('edited')
}

function original(row: BatchRow): BatchRow {
  return { ...row, name: row.detectedName, season: row.detectedSeason ?? 1, type: row.detectedType,
    seasonMap: undefined, remember: false, match: 'Filename' }
}

function applyAll(patch: Partial<BatchRow>) {
  rows.value = rows.value.map(row => {
    if (patch.season != null && (row.multiSeasons.length || row.type === 'movie')) return row
    return { ...row, ...patch, match: row.match === 'Ambiguous' && !patch.name && !patch.type ? 'Ambiguous' : 'Manual' }
  })
  emit('edited')
}
</script>

<template>
  <div class="space-y-4">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <div>
        <h2 class="text-xl font-semibold">Review destinations</h2>
        <p class="mt-1 text-sm text-muted-foreground">Change any folder or season here. Existing files are never overwritten.</p>
      </div>
      <Button variant="outline" size="sm" @click="emit('back')"><ArrowLeft /> Edit selection</Button>
    </div>

    <details v-if="rows.length > 1" class="group rounded-lg border bg-card px-4">
      <summary class="flex cursor-pointer items-center gap-2 py-3 text-sm font-medium">
        <Layers class="size-4 text-primary" /> Edit all {{ rows.length }} sources
        <ChevronRight class="ml-auto size-4 group-open:rotate-90" />
      </summary>
      <div class="flex flex-wrap items-center gap-2 pb-4">
        <select v-model="bulkType" aria-label="Bulk media type" class="filter-select">
          <option value="series">Series</option><option value="movie">Movie</option>
        </select>
        <Button size="sm" variant="outline" @click="applyAll({ type: bulkType })">Set type</Button>
        <div class="w-52 max-w-full">
          <ShowPicker model-value="" :media-type="bulkType" :shows="shows" :existing-movies="movies" :folder-map="folderMap"
            placeholder="Set folder for all" @update:model-value="applyAll({ name: $event, type: bulkType })" />
        </div>
        <input v-model.number="bulkSeason" type="number" min="0" aria-label="Season for all series" class="filter-select w-20" />
        <Button size="sm" variant="outline" :disabled="!validSeason(bulkSeason)" @click="applyAll({ season: bulkSeason })">Set season</Button>
        <Button size="sm" variant="ghost" @click="rows = rows.map(original); emit('edited')"><RotateCcw /> Use filenames</Button>
      </div>
    </details>

    <div class="divide-y rounded-xl border bg-card">
      <article v-for="(row, i) in rows" :key="row.source.path" class="space-y-3 p-4 sm:p-5">
        <div class="grid min-w-0 items-center gap-3 lg:grid-cols-[minmax(0,2fr)_auto_minmax(0,3fr)]">
          <div class="flex min-w-0 items-start gap-3">
            <component :is="row.source.isDir ? FolderOpen : FileVideo" class="mt-0.5 size-5 shrink-0 text-muted-foreground" />
            <div class="min-w-0">
              <h3 class="wrap-anywhere text-sm font-semibold">{{ row.source.name }}</h3>
              <p class="mt-1 text-xs text-muted-foreground">{{ formatSize(row.source.size) }} · {{ row.source.videoCount }} video{{ row.source.videoCount === 1 ? '' : 's' }}</p>
            </div>
          </div>
          <ArrowRight class="hidden size-5 text-muted-foreground lg:block" />
          <div class="min-w-0 space-y-2">
            <div class="flex flex-wrap items-center gap-2">
              <select :value="row.type" :aria-label="'Type for ' + row.source.name" class="filter-select"
                @change="update(i, { type: ($event.target as HTMLSelectElement).value as BatchRow['type'] })">
                <option value="series">Series</option><option value="movie">Movie</option>
              </select>
              <div class="min-w-[min(100%,9rem)] flex-1">
                <ShowPicker :model-value="row.name" :media-type="row.type" :shows="shows" :existing-movies="movies" :folder-map="folderMap"
                  @update:model-value="update(i, { name: $event })" />
              </div>
              <label v-if="row.type === 'series' && !row.multiSeasons.length" class="flex items-center gap-2 text-xs text-muted-foreground">
                Season
                <input type="number" min="0" :value="row.season" :aria-label="'Season for ' + row.source.name" class="filter-select w-[4.5rem]"
                  @input="update(i, { season: ($event.target as HTMLInputElement).valueAsNumber })" />
              </label>
            </div>
            <div v-if="row.type === 'series' && row.multiSeasons.length" class="flex flex-wrap gap-3">
              <label v-for="n in row.multiSeasons" :key="n" class="flex items-center gap-1.5 text-xs">
                S{{ n }} <ArrowRight class="size-3" />
                <input type="number" min="0" :value="row.seasonMap?.[n] ?? n" class="filter-select w-16"
                  :aria-label="'Destination for season ' + n + ' of ' + row.source.name"
                  @input="update(i, { seasonMap: { ...row.seasonMap, [n]: ($event.target as HTMLInputElement).valueAsNumber } })" />
              </label>
            </div>
            <p class="wrap-anywhere font-mono text-xs text-muted-foreground">{{ results[i]?.destDir || (error ? '' : 'Checking destination…') }}</p>
          </div>
        </div>
        <div v-if="results[i]?.error || results[i]?.failed || results[i]?.conflicts" role="alert" class="space-y-2 rounded-md bg-destructive/10 p-3 text-sm">
          <p class="flex items-start gap-2 font-medium"><CircleAlert class="mt-0.5 size-4 shrink-0 text-destructive" />
            {{ results[i]?.error ?? 'Change the folder or season, or remove this source.' }}</p>
          <p v-for="file in results[i]?.details?.filter(f => f.reason)" :key="file.source" class="wrap-anywhere text-xs">
            {{ file.reason }} · {{ file.destination }}
          </p>
        </div>
        <p v-if="row.match === 'Ambiguous'" class="text-sm text-amber-700 dark:text-amber-400">Several library titles match. Choose a folder or select “Use filename” to create a new one.</p>
        <div class="flex flex-wrap items-center gap-x-4 gap-y-2 text-xs">
          <span class="flex items-center gap-1 text-muted-foreground"><Bookmark v-if="row.match === 'Saved'" class="size-3.5" />{{ row.match === 'Ambiguous' ? 'Check folder' : row.match }}</span>
          <details v-if="results[i]?.details?.length" class="group min-w-0 open:order-last open:w-full">
            <summary class="flex cursor-pointer items-center gap-1 font-medium text-primary">
              <ChevronRight class="size-3.5 group-open:rotate-90" />
              {{ results[i]!.linked }} new · {{ results[i]!.skipped }} already linked
            </summary>
            <ul class="mt-2 max-h-56 divide-y overflow-auto rounded-md border bg-muted/30 px-3">
              <li v-for="file in results[i]!.details" :key="file.source" class="flex flex-wrap justify-between gap-1 py-2">
                <span class="wrap-anywhere font-mono">{{ file.destination }}</span><strong>{{ labels[file.status] }}</strong>
              </li>
            </ul>
          </details>
          <label v-if="row.source.parsed.name && (row.remember || results[i]?.linked)" class="flex cursor-pointer items-center gap-2 sm:ml-auto">
            <input type="checkbox" :aria-label="'Remember destination for ' + row.source.name" class="size-4 accent-primary" :checked="row.remember" @change="remember(i)" /> Remember
          </label>
          <button v-if="row.match !== 'Filename'" class="flex items-center gap-1 text-muted-foreground hover:underline" @click="update(i, original(row))">
            <RotateCcw class="size-3.5" /> Use filename
          </button>
          <Button size="icon-sm" variant="ghost" class="text-muted-foreground hover:text-destructive" :aria-label="'Remove ' + row.source.name" @click="remove(i)">
            <Trash2 />
          </Button>
        </div>
        <p v-if="row.remember" class="wrap-anywhere text-xs text-muted-foreground">
          Future releases of {{ row.source.parsed.name }}{{ row.source.parsed.season == null ? ' with no season marker' : ' S' + row.source.parsed.season }} will suggest this destination after linking.
        </p>
      </article>
    </div>
    <footer class="sticky bottom-2 z-10 flex flex-wrap items-center justify-between gap-3 rounded-xl border bg-card p-4 shadow-lg">
      <div class="text-sm" role="status">
        <p v-if="error" class="text-destructive">{{ error }} <button class="underline" @click="refresh++">Retry</button></p>
        <p v-else-if="!preview" class="flex items-center gap-2"><Loader2 class="size-4 animate-spin" /> Checking files…</p>
        <p v-else-if="blocked" class="font-medium text-destructive">Resolve the issues above to continue.</p>
        <p v-else-if="!count">All files are already linked.</p>
        <p v-else><strong>{{ count }} new link{{ count === 1 ? '' : 's' }}</strong> · {{ formatSize(size) }}<span v-if="skipped"> · {{ skipped }} skipped</span></p>
      </div>
      <Button :disabled="!preview || !count || blocked" @click="preview && emit('confirm', preview)">
        <Link /> Link {{ count }} file{{ count === 1 ? '' : 's' }}
      </Button>
    </footer>
  </div>
</template>
