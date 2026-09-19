<script setup lang="ts">
import { ref, computed } from 'vue'
import type { LinkResult, LinkProgress } from '@/lib/types'
import type { BatchRow } from '@/lib/batch'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Button } from '@/components/ui/button'
import { Badge } from '@/components/ui/badge'
import { Separator } from '@/components/ui/separator'
import { formatSize } from '@/lib/utils'
import { Check, ChevronDown, ChevronUp, RotateCcw } from 'lucide-vue-next'

const props = defineProps<{
  rows: BatchRow[]
  results: (LinkResult | null)[]
  progress: LinkProgress[][]
}>()

defineEmits<{
  retry: [indices: number[]]
  reset: []
  'view-library': []
}>()

const expanded = ref<Set<number>>(new Set())

function toggle(index: number) {
  const next = new Set(expanded.value)
  if (next.has(index)) next.delete(index)
  else next.add(index)
  expanded.value = next
}

function filesFor(index: number, status: 'failed' | 'skipped'): LinkProgress[] {
  return (props.progress[index] ?? []).filter(p => p.status === status)
}

function rowHasIssues(index: number): boolean {
  const result = props.results[index]
  if (!result) return true
  return result.failed > 0 || result.skipped > 0
}

const totals = computed(() => {
  let linked = 0
  let skipped = 0
  let failed = 0
  let size = 0
  for (const result of props.results) {
    if (!result) {
      failed++
      continue
    }
    linked += result.linked
    skipped += result.skipped
    failed += result.failed
    size += result.size
  }
  return { linked, skipped, failed, size }
})

/** Rows that produced no result or had failures — candidates for a retry. */
const failedIndices = computed(() =>
  props.results
    .map((result, index) => (result == null || result.failed > 0 ? index : -1))
    .filter(index => index >= 0)
)
</script>

<template>
  <Card glass>
    <CardHeader>
      <CardTitle class="flex items-center gap-2 text-green-600">
        <Check class="h-5 w-5" />
        Link Complete
      </CardTitle>
    </CardHeader>
    <CardContent class="space-y-4">
      <!-- Aggregate -->
      <div class="grid grid-cols-2 gap-4 text-center sm:grid-cols-4">
        <div>
          <div class="text-2xl font-bold">{{ totals.linked }}</div>
          <div class="text-sm text-muted-foreground">Linked</div>
        </div>
        <div>
          <div class="text-2xl font-bold" :class="totals.skipped > 0 ? 'text-amber-500' : ''">
            {{ totals.skipped }}
          </div>
          <div class="text-sm text-muted-foreground">Skipped</div>
        </div>
        <div>
          <div class="text-2xl font-bold" :class="totals.failed > 0 ? 'text-destructive' : ''">
            {{ totals.failed }}
          </div>
          <div class="text-sm text-muted-foreground">Failed</div>
        </div>
        <div>
          <div class="text-2xl font-bold">{{ formatSize(totals.size) }}</div>
          <div class="text-sm text-muted-foreground">Size</div>
        </div>
      </div>

      <!-- Per-source results -->
      <div class="space-y-2">
        <div
          v-for="(row, i) in rows"
          :key="row.source.path"
          class="rounded-lg border p-3"
        >
          <div class="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
            <div class="min-w-0 flex-1">
              <div class="truncate font-medium" :title="row.source.name">{{ row.source.name }}</div>
              <code class="block truncate text-xs text-muted-foreground">
                {{ results[i]?.destDir ?? 'No result — source missing?' }}
              </code>
            </div>
            <div class="flex shrink-0 items-center gap-2 text-sm">
              <template v-if="results[i]">
                <Badge variant="default" class="text-xs">{{ results[i]!.linked }} linked</Badge>
                <Badge v-if="results[i]!.skipped > 0" variant="secondary" class="text-xs">
                  {{ results[i]!.skipped }} skipped
                </Badge>
                <Badge v-if="results[i]!.failed > 0" variant="destructive" class="text-xs">
                  {{ results[i]!.failed }} failed
                </Badge>
              </template>
              <Badge v-else variant="destructive" class="text-xs">Failed</Badge>
            </div>
          </div>

          <button
            v-if="rowHasIssues(i)"
            type="button"
            class="mt-2 flex items-center gap-1 text-sm text-muted-foreground transition-colors hover:text-foreground"
            @click="toggle(i)"
          >
            <ChevronDown v-if="!expanded.has(i)" class="h-4 w-4" />
            <ChevronUp v-else class="h-4 w-4" />
            View file details
          </button>

          <div v-if="expanded.has(i)" class="mt-2 space-y-3">
            <div v-if="filesFor(i, 'failed').length">
              <div class="mb-1 text-xs font-medium text-destructive">Failed</div>
              <div class="max-h-32 space-y-0.5 overflow-auto rounded border bg-muted/30 p-2">
                <div
                  v-for="(f, fi) in filesFor(i, 'failed')"
                  :key="fi"
                  class="truncate font-mono text-xs text-muted-foreground"
                  :title="f.file"
                >
                  {{ f.file }}
                </div>
              </div>
            </div>
            <div v-if="filesFor(i, 'skipped').length">
              <div class="mb-1 text-xs font-medium text-amber-500">Skipped (already exist)</div>
              <div class="max-h-32 space-y-0.5 overflow-auto rounded border bg-muted/30 p-2">
                <div
                  v-for="(f, fi) in filesFor(i, 'skipped')"
                  :key="fi"
                  class="truncate font-mono text-xs text-muted-foreground"
                  :title="f.file"
                >
                  {{ f.file }}
                </div>
              </div>
            </div>
          </div>
        </div>
      </div>

      <Separator />
      <div class="flex flex-wrap items-center gap-2">
        <Button
          v-if="failedIndices.length"
          class="gap-2"
          @click="$emit('retry', failedIndices)"
        >
          <RotateCcw class="h-4 w-4" />
          Retry failed ({{ failedIndices.length }})
        </Button>
        <Button :variant="failedIndices.length ? 'outline' : 'default'" @click="$emit('reset')">
          Link another batch
        </Button>
        <Button variant="outline" @click="$emit('view-library')">View Library</Button>
      </div>
    </CardContent>
  </Card>
</template>