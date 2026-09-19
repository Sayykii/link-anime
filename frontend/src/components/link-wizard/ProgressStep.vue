<script setup lang="ts">
import type { LinkResult, LinkProgress } from '@/lib/types'
import type { BatchRow } from '@/lib/batch'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Badge } from '@/components/ui/badge'
import { Progress } from '@/components/ui/progress'
import { Check, Loader2 } from 'lucide-vue-next'

const props = defineProps<{
  rows: BatchRow[]
  results: (LinkResult | null)[]
  activeIndex: number
  completedCount: number
  overallPercent: number
  linkProgress: LinkProgress[]
}>()

function isDone(index: number): boolean {
  return props.results[index] != null
}
</script>

<template>
  <Card glass>
    <CardHeader>
      <CardTitle class="flex items-center gap-2">
        <Loader2 class="h-5 w-5 animate-spin" />
        Linking...
      </CardTitle>
    </CardHeader>
    <CardContent class="space-y-4">
      <div class="space-y-1">
        <Progress :model-value="overallPercent" />
        <div class="flex items-center justify-between text-xs text-muted-foreground">
          <span>{{ completedCount }} of {{ rows.length }} source{{ rows.length !== 1 ? 's' : '' }} complete</span>
          <span>{{ overallPercent }}%</span>
        </div>
      </div>

      <!-- Per-source status -->
      <div class="max-h-48 space-y-1 overflow-auto">
        <div
          v-for="(row, i) in rows"
          :key="row.source.path"
          class="flex items-center gap-2 text-sm"
        >
          <Check v-if="isDone(i)" class="h-4 w-4 shrink-0 text-green-600" />
          <Loader2 v-else-if="i === activeIndex" class="h-4 w-4 shrink-0 animate-spin text-primary" />
          <span v-else class="h-4 w-4 shrink-0 rounded-full border border-muted-foreground/30" />
          <span class="min-w-0 flex-1 truncate" :title="row.source.name">{{ row.source.name }}</span>
          <span v-if="results[i]" class="shrink-0 text-xs text-muted-foreground">
            {{ results[i]!.linked }} linked<template v-if="results[i]!.skipped">, {{ results[i]!.skipped }} skipped</template><template v-if="results[i]!.failed">, {{ results[i]!.failed }} failed</template>
          </span>
        </div>
      </div>

      <!-- Current item's files -->
      <div class="max-h-40 space-y-1 overflow-auto font-mono text-sm">
        <div v-for="(p, i) in linkProgress" :key="i" class="flex items-center gap-2">
          <Badge
            :variant="p.status === 'linked' ? 'default' : p.status === 'skipped' ? 'secondary' : 'destructive'"
            class="w-16 justify-center text-xs"
          >
            {{ p.status }}
          </Badge>
          <span class="truncate" :title="p.file">{{ p.file }}</span>
        </div>
      </div>
    </CardContent>
  </Card>
</template>