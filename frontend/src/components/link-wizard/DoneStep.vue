<script setup lang="ts">
import { computed, ref } from 'vue'
import { CheckCircle, CircleAlert, History, RotateCcw, Undo2 } from 'lucide-vue-next'
import type { LinkBatch } from '@/lib/types'
import type { BatchRow } from '@/lib/batch'
import { formatSize } from '@/lib/utils'
import { Button } from '@/components/ui/button'
import UndoDialog from '@/components/history/UndoDialog.vue'

const props = defineProps<{ rows: BatchRow[]; batch: LinkBatch }>()
defineEmits<{ retry: [indices: number[]]; reset: [] }>()
const undoOpen = ref(false)
const removed = ref(new Set<string>())
const linked = computed(() => props.batch.results.reduce((s, row) => s + row.linked, 0))
const remaining = computed(() => props.batch.results.map(row => row.files.filter(path => !removed.value.has(path)).length))
const size = computed(() => props.batch.results.flatMap(row => row.details ?? [])
  .reduce((sum, file) => file.status === 'linked' && !removed.value.has(file.destination) ? sum + file.size : sum, 0))
const failed = computed(() => props.batch.results.flatMap((row, i) => row.failed ? [i] : []))
</script>

<template>
  <section class="space-y-4 rounded-xl border bg-card p-4 sm:p-6">
    <header class="flex flex-wrap items-center justify-between gap-3">
      <div>
        <h2 class="flex items-center gap-2 text-xl font-semibold">
          <CircleAlert v-if="failed.length" class="size-5 text-destructive" /><CheckCircle v-else class="size-5 text-emerald-600" />
          {{ failed.length ? 'Some files need attention' : removed.size === linked ? 'Batch undone' : 'Linking complete' }}
        </h2>
        <p class="mt-1 text-sm text-muted-foreground">{{ linked - removed.size }} linked · {{ formatSize(size) }}<span v-if="removed.size"> · {{ removed.size }} removed</span></p>
      </div>
      <Button v-if="batch.id && removed.size < linked" variant="outline" size="sm" @click="undoOpen = true"><Undo2 /> Undo batch</Button>
    </header>
    <div class="divide-y border-y">
      <details v-for="(result, i) in batch.results" :key="i" :open="!!result.failed" class="py-3 text-sm">
        <summary class="cursor-pointer wrap-anywhere">
          <strong>{{ rows[i]?.source.name }}</strong>
          <span class="ml-1 text-muted-foreground">{{ remaining[i] }} linked · {{ result.skipped }} skipped</span>
          <span v-if="result.failed" class="text-destructive"> · {{ result.failed }} failed</span>
          <code class="mt-1 block text-xs text-muted-foreground">{{ result.destDir }}</code>
        </summary>
        <p v-for="file in result.details" :key="file.source" class="mt-2 wrap-anywhere text-xs">
          {{ file.destination }} · {{ removed.has(file.destination) ? 'Removed' : file.reason || (file.status === 'same' ? 'Already linked' : 'Linked') }}
        </p>
      </details>
    </div>
    <div class="flex flex-wrap gap-2">
      <Button v-if="failed.length" @click="$emit('retry', failed)"><RotateCcw /> Review failed sources</Button>
      <Button :variant="failed.length ? 'outline' : 'default'" @click="$emit('reset')">Link another batch</Button>
      <Button variant="outline" as-child><RouterLink to="/library">View Library</RouterLink></Button>
      <Button variant="ghost" as-child><RouterLink to="/history"><History /> History</RouterLink></Button>
      <Button v-if="batch.id && removed.size < linked" variant="ghost" as-child><RouterLink to="/activity?tab=shoko">Check Shoko</RouterLink></Button>
    </div>
    <UndoDialog v-if="undoOpen && batch.id" :batch-id="batch.id" @close="undoOpen = false" @complete="removed = new Set([...removed, ...$event])" />
  </section>
</template>
