<script setup lang="ts">
import { computed } from 'vue'
import type { LinkResult } from '@/lib/types'
import type { BatchRow } from '@/lib/batch'
import { rowDestination } from '@/lib/batch'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Button } from '@/components/ui/button'
import { Badge } from '@/components/ui/badge'
import { Separator } from '@/components/ui/separator'
import { formatSize } from '@/lib/utils'
import { AlertTriangle, Link, Loader2 } from 'lucide-vue-next'

const props = defineProps<{
  rows: BatchRow[]
  previews: (LinkResult | null)[]
  collisions: { file: string; rows: number[] }[]
  mediaDir: string
  moviesDir: string
  loading?: boolean
}>()

defineEmits<{
  execute: []
  back: []
}>()

function previewAt(index: number): LinkResult | null {
  return props.previews[index] ?? null
}

function destination(row: BatchRow, index: number): string {
  return previewAt(index)?.destDir ?? rowDestination(row, props.mediaDir, props.moviesDir)
}

const totals = computed(() => {
  let linked = 0
  let skipped = 0
  let size = 0
  let missing = 0
  for (const preview of props.previews) {
    if (!preview) {
      missing++
      continue
    }
    linked += preview.linked
    skipped += preview.skipped
    size += preview.size
  }
  return { linked, skipped, size, missing }
})

const failedPreviews = computed(() => totals.value.missing)
</script>

<template>
  <Card glass>
    <CardHeader>
      <CardTitle>Confirm Link</CardTitle>
      <CardDescription>Review the batch before linking</CardDescription>
    </CardHeader>
    <CardContent class="space-y-4">
      <!-- Preview failures -->
      <div
        v-if="failedPreviews > 0"
        class="flex items-start gap-2 rounded-md border border-amber-500/40 bg-amber-500/10 p-3 text-sm"
      >
        <AlertTriangle class="mt-0.5 h-4 w-4 shrink-0 text-amber-500" />
        <div>
          <strong>{{ failedPreviews }}</strong>
          source{{ failedPreviews !== 1 ? 's' : '' }} could not be previewed — the download may have
          moved or been renamed. Go back and remove or update the affected sources.
        </div>
      </div>

      <!-- Intra-batch collisions -->
      <div
        v-if="collisions.length"
        class="rounded-md border border-destructive/50 bg-destructive/10 p-3 text-sm"
      >
        <div class="mb-2 flex items-center gap-2 font-medium text-destructive">
          <AlertTriangle class="h-4 w-4" />
          Filename collisions
        </div>
        <p class="mb-2 text-muted-foreground">
          These destination files are targeted by more than one source in this batch. Only the first
          will link; the rest will be skipped.
        </p>
        <ul class="space-y-1">
          <li v-for="c in collisions" :key="c.file" class="font-mono text-xs">
            {{ c.file }}
            <span class="text-muted-foreground">(rows {{ c.rows.map(i => i + 1).join(', ') }})</span>
          </li>
        </ul>
      </div>

      <!-- Per-source rows -->
      <div class="space-y-2">
        <div
          v-for="(row, i) in rows"
          :key="row.source.path"
          class="flex flex-col gap-2 rounded-lg border p-3 sm:flex-row sm:items-center sm:justify-between"
        >
          <div class="min-w-0 flex-1">
            <div class="wrap-anywhere font-medium" :title="row.source.name">{{ row.source.name }}</div>
            <code class="block break-all text-xs text-muted-foreground" :title="destination(row, i)">
              {{ destination(row, i) }}
            </code>
          </div>
          <div v-if="previewAt(i)" class="flex flex-wrap items-center gap-2 text-sm">
            <Badge variant="default" class="text-xs">{{ previewAt(i)!.linked }} to link</Badge>
            <Badge
              v-if="previewAt(i)!.skipped > 0"
              variant="secondary"
              class="text-xs"
            >
              {{ previewAt(i)!.skipped }} skipped
            </Badge>
            <span class="text-xs text-muted-foreground">{{ formatSize(previewAt(i)!.size) }}</span>
          </div>
          <Badge v-else variant="outline" class="shrink-0 gap-1 text-xs text-amber-500">
            <AlertTriangle class="h-3 w-3" />
            No preview
          </Badge>
        </div>
      </div>

      <Separator />

      <!-- Totals -->
      <div class="grid grid-cols-2 gap-3 text-sm sm:grid-cols-4">
        <div>
          <div class="text-lg font-semibold">{{ rows.length }}</div>
          <div class="text-muted-foreground">Source{{ rows.length !== 1 ? 's' : '' }}</div>
        </div>
        <div>
          <div class="text-lg font-semibold">{{ totals.linked }}</div>
          <div class="text-muted-foreground">Files to link</div>
        </div>
        <div>
          <div class="text-lg font-semibold" :class="totals.skipped > 0 ? 'text-amber-500' : ''">
            {{ totals.skipped }}
          </div>
          <div class="text-muted-foreground">Already exist</div>
        </div>
        <div>
          <div class="text-lg font-semibold">{{ formatSize(totals.size) }}</div>
          <div class="text-muted-foreground">Total size</div>
        </div>
      </div>

      <p v-if="!totals.linked && !failedPreviews" role="status" class="text-sm text-muted-foreground">
        Nothing to link. Check the destination or choose a different download.
      </p>
      <p v-else class="text-sm text-muted-foreground">
        Linking creates hardlinks — no extra disk space is used and the originals stay in downloads.
      </p>

      <Separator />
      <div class="flex items-center gap-2">
        <Button variant="ghost" @click="$emit('back')" :disabled="loading">Back</Button>
        <Button class="gap-2" :disabled="loading || !!failedPreviews || !totals.linked" @click="$emit('execute')">
          <Loader2 v-if="loading" class="h-4 w-4 animate-spin" />
          <Link v-else class="h-4 w-4" />
          Link {{ rows.length }} source{{ rows.length !== 1 ? 's' : '' }}
        </Button>
      </div>
    </CardContent>
  </Card>
</template>
