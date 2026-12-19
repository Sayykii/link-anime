<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { History, Loader2, RefreshCw, Search, Wrench, X } from 'lucide-vue-next'
import { useApi } from '@/composables/useApi'
import { usePersistedRef } from '@/composables/usePersistedRef'
import { groupHistory } from '@/lib/history'
import type { HistoryEntry } from '@/lib/types'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import EmptyState from '@/components/EmptyState.vue'
import HistoryGroup from '@/components/history/HistoryGroup.vue'

const router = useRouter()
const api = useApi()
const entries = ref<HistoryEntry[]>([])
const loading = ref(false)
const failed = ref(false)
const search = ref('')
const type = usePersistedRef('history:type', 'all')
const order = usePersistedRef('history:sort', 'newest')
const limit = ref(50)
const version = ref(0)
const batches = computed(() => groupHistory(entries.value))
const visible = computed(() => {
  const q = search.value.toLowerCase().trim()
  // Keep the entire batch visible even if only one of its rows matches.
  const result = batches.value.filter(group => group.entries.some(row =>
    (type.value === 'all' || row.mediaType === type.value)
    && [row.showName, row.source, row.destPath].some(value => value.toLowerCase().includes(q))
  ))
  return order.value === 'oldest' ? result.reverse() : result
})

let request = 0
async function load(refreshDetails = false) {
  const current = ++request
  loading.value = true
  failed.value = false
  try {
    const records = await api.historyBatches(limit.value)
    if (current !== request) return
    entries.value = records
    if (refreshDetails) version.value++
  } catch {
    if (current === request) failed.value = true
  } finally {
    if (current === request) loading.value = false
  }
}
onMounted(() => load())
</script>

<template>
  <div class="mx-auto max-w-6xl space-y-5">
    <header class="flex flex-wrap items-center justify-between gap-3">
      <div>
        <h1 class="text-3xl">History</h1>
        <p class="mt-1 text-sm text-muted-foreground">Expand a batch to inspect its files or undo individual links.</p>
      </div>
      <div class="flex gap-2">
        <Button size="sm" variant="outline" as-child><RouterLink to="/repairs"><Wrench /> Repair center</RouterLink></Button>
        <Button size="sm" variant="outline" :disabled="loading" @click="load(true)"><RefreshCw :class="{ 'animate-spin': loading }" /> Refresh</Button>
      </div>
    </header>
    <div class="flex flex-wrap items-center gap-2">
      <div class="relative min-w-44 flex-1 basis-full sm:max-w-md sm:basis-0">
        <Search class="absolute top-2.5 left-3 size-4 text-muted-foreground" />
        <Input v-model="search" aria-label="Search history" placeholder="Search title, source or folder…" class="px-9" />
        <button v-if="search" class="absolute top-0 right-0 p-2.5" aria-label="Clear search" @click="search = ''"><X class="size-4" /></button>
      </div>
      <select v-model="type" class="filter-select" aria-label="Media type">
        <option value="all">All types</option><option value="series">Shows</option><option value="movie">Movies</option>
      </select>
      <select v-model="order" class="filter-select" aria-label="Sort history">
        <option value="newest">Newest first</option><option value="oldest">Oldest first</option>
      </select>
      <span class="text-xs text-muted-foreground sm:ml-auto" role="status">{{ visible.length }} batch{{ visible.length === 1 ? '' : 'es' }}</span>
    </div>

    <p v-if="failed" class="text-sm text-destructive" role="alert">Couldn’t load history. <button class="underline" @click="load(true)">Retry</button></p>
    <Loader2 v-if="loading && !entries.length" class="mx-auto animate-spin" aria-label="Loading history" />
    <div v-else-if="visible.length" class="divide-y rounded-xl border bg-card">
      <HistoryGroup v-for="batch in visible" :key="batch.id + ':' + version" :batch="batch" @refresh="load()" />
    </div>
    <EmptyState v-else-if="!failed && !entries.length" :icon="History" heading="No links yet" action-label="Link files" @action="router.push('/link')" />
    <EmptyState v-else-if="!failed" :icon="Search" heading="No matching batches" action-label="Clear filters" @action="type = 'all'; search = ''" />
    <div v-if="batches.length >= limit" class="text-center">
      <Button variant="outline" :disabled="loading" @click="limit += 50; load()">Load older batches</Button>
    </div>
  </div>
</template>
