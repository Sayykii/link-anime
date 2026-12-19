<script setup lang="ts">
import { computed, ref } from 'vue'
import { ChevronRight, Film, Layers, Loader2, Tv, Undo2 } from 'lucide-vue-next'
import { Button } from '@/components/ui/button'
import { useRouter } from 'vue-router'
import { useLibraryStore } from '@/stores/library'
import { useApi } from '@/composables/useApi'
import { formatSize } from '@/lib/utils'
import { fileLabels, type HistoryBatch } from '@/lib/history'
import type { HistoryFile } from '@/lib/types'
import UndoDialog from './UndoDialog.vue'

const props = defineProps<{ batch: HistoryBatch }>()
const emit = defineEmits<{ refresh: [] }>()
const router = useRouter()
const library = useLibraryStore()
const api = useApi()
const open = ref(false)
const loading = ref(false)
const failed = ref(false)
const files = ref<HistoryFile[]>([])
const selected = ref(new Set<number>())
const undo = ref<{ ids?: number[] }>()
const groups = computed(() => {
  const map = new Map<number, HistoryFile[]>()
  for (const file of files.value) {
    const group = map.get(file.historyId)
    if (group) group.push(file)
    else map.set(file.historyId, [file])
  }
  return props.batch.entries.map(entry => ({ entry, files: map.get(entry.id) ?? [] }))
})
const timestamp = computed(() => new Date(props.batch.timestamp))
const removed = computed(() => props.batch.undone === props.batch.files)

async function load() {
  if (loading.value) return
  selected.value.clear()
  loading.value = true
  failed.value = false
  try {
    files.value = await api.batchFiles(props.batch.id)
  } catch {
    failed.value = true
  } finally {
    loading.value = false
  }
}

function toggle() {
  open.value = !open.value
  if (open.value) load()
}

function reviewAgain() {
  library.pendingSources = [...new Set(props.batch.entries.map(e => e.source).filter(Boolean))]
  router.push('/link')
}

function afterUndo() {
  if (open.value) load()
  emit('refresh')
}
</script>

<template>
  <article>
    <div class="flex flex-wrap items-center gap-2 p-3 sm:flex-nowrap sm:gap-4 sm:px-5 sm:py-4">
      <button class="flex min-w-0 flex-1 basis-full items-center gap-3 rounded-md text-left hover:text-primary focus-visible:ring-2 focus-visible:ring-ring sm:basis-0"
        :aria-expanded="open" :aria-controls="'files-' + batch.id" @click="toggle">
        <ChevronRight class="size-4 shrink-0 text-muted-foreground" :class="{ 'rotate-90': open }" />
        <component :is="batch.sources > 1 ? Layers : batch.entries[0]!.mediaType === 'movie' ? Film : Tv"
          class="hidden size-5 shrink-0 sm:block" :class="removed ? 'text-muted-foreground' : 'text-primary'" />
        <span class="min-w-0">
          <span class="block wrap-anywhere text-sm font-semibold">{{ batch.title }}</span>
          <span class="mt-1 flex flex-wrap gap-x-2 gap-y-1 text-xs text-muted-foreground">
            <time :datetime="batch.timestamp" :title="timestamp.toLocaleString()">{{ timestamp.toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' }) }}</time>
            <span v-if="batch.id.startsWith('legacy-')">Earlier entry</span>
            <span v-if="batch.sources > 1">{{ batch.sources }} sources</span>
            <span v-else-if="batch.seasons.length">{{ batch.seasons.map(n => 'S' + n).join(', ') }}</span>
            <span v-else>Movie</span>
          </span>
        </span>
      </button>
      <div class="ml-7 flex flex-1 items-center justify-between gap-2 sm:ml-0 sm:flex-none sm:gap-6">
        <div class="text-xs sm:text-right">
          <p class="font-medium">{{ batch.files }} file{{ batch.files === 1 ? '' : 's' }} · {{ formatSize(batch.size) }}</p>
          <p v-if="batch.undone" class="mt-1 text-muted-foreground">{{ removed ? 'All removed' : batch.undone + ' removed' }}</p>
        </div>
        <div class="sm:w-32 sm:text-right">
          <Button v-if="!removed" size="sm" variant="outline" @click="undo = {}"><Undo2 /> Undo batch</Button>
          <Button v-else-if="batch.entries.some(e => e.source)" size="sm" variant="ghost" @click="reviewAgain">Review again</Button>
        </div>
      </div>
    </div>

    <div v-if="open" :id="'files-' + batch.id" class="border-t bg-muted/30 px-3 py-4 sm:px-6">
      <p v-if="loading" role="status" class="flex items-center gap-2 text-sm"><Loader2 class="size-4 animate-spin" /> Checking files…</p>
      <p v-else-if="failed" role="alert" class="text-sm">Couldn’t load file details. <button class="underline" @click="load">Retry</button></p>
      <template v-else>
        <div class="divide-y">
          <section v-for="group in groups" :key="group.entry.id" class="space-y-2 py-3 first:pt-0 last:pb-0">
            <div class="wrap-anywhere text-sm">
              <h3 class="font-semibold">{{ group.entry.showName }}<span v-if="group.entry.season != null"> · Season {{ group.entry.season }}</span></h3>
              <p class="text-xs text-muted-foreground">{{ group.entry.source }}</p>
            </div>
            <p v-if="!group.files.length" class="text-sm text-muted-foreground">No individual file records are available for this entry.</p>
            <div v-else class="max-h-80 divide-y overflow-auto rounded-lg border bg-card">
              <label v-for="file in group.files" :key="file.id" class="flex items-start gap-3 p-3 text-xs" :class="file.status === 'linked' && 'cursor-pointer hover:bg-muted/40'">
                <input v-model="selected" type="checkbox" class="size-4 shrink-0 accent-primary" :value="file.id"
                  :aria-label="'Select ' + file.filePath" :disabled="file.status !== 'linked'" />
                <span class="flex min-w-0 flex-1 flex-wrap items-start gap-2">
                  <span class="min-w-0 flex-1 basis-full space-y-1 wrap-anywhere sm:basis-0">
                    <code class="block">{{ file.filePath }}</code>
                    <span v-if="file.sourcePath" class="block text-muted-foreground">From {{ file.sourcePath }}</span>
                  </span>
                  <span class="font-medium" :class="file.status === 'linked' ? 'text-emerald-700 dark:text-emerald-400' : file.status === 'undone' ? 'text-muted-foreground' : 'text-amber-700 dark:text-amber-400'">
                    {{ fileLabels[file.status] }}
                  </span>
                </span>
              </label>
            </div>
          </section>
        </div>
        <div v-if="selected.size" class="sticky bottom-2 mt-4 flex flex-wrap items-center justify-end gap-2 rounded-lg border bg-card p-2 shadow">
          <Button size="sm" variant="ghost" @click="selected.clear()">Clear</Button>
          <Button size="sm" @click="undo = { ids: [...selected] }"><Undo2 /> Undo selected ({{ selected.size }})</Button>
        </div>
      </template>
    </div>
    <UndoDialog v-if="undo" :batch-id="batch.id" :selected-ids="undo.ids" @close="undo = undefined" @complete="afterUndo" />
  </article>
</template>
