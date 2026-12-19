<script setup lang="ts">
import { computed, ref } from 'vue'
import type { Show } from '@/lib/types'
import type { BatchRow } from '@/lib/batch'
import { rowDestination, rowStatus, rowStatusLabel, seasonLabel } from '@/lib/batch'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Badge } from '@/components/ui/badge'
import ShowPicker from '@/components/link-wizard/ShowPicker.vue'
import { formatSize } from '@/lib/utils'
import {
  ArrowRight,
  FileVideo,
  FolderOpen,
  Layers,
  Loader2,
  RotateCcw,
  Trash2,
} from 'lucide-vue-next'

const props = defineProps<{
  rows: BatchRow[]
  shows: Show[]
  existingMovies: string[]
  folderMap: Record<string, { shokoId: number; name: string; posterUrl?: string }>
  mediaDir: string
  moviesDir: string
  loading?: boolean
}>()

const emit = defineEmits<{
  'update:rows': [rows: BatchRow[]]
  'apply-all': [patch: Partial<Pick<BatchRow, 'name' | 'season' | 'type'>>]
  'use-detected': []
  remove: [index: number]
  confirm: []
  back: []
}>()

// Bulk controls. The picker's bound value is cleared after each apply so it
// acts as an action rather than a persisted field.
const bulkShowName = ref('')
const bulkSeason = ref(1)

function updateRow(index: number, patch: Partial<BatchRow>) {
  emit('update:rows', props.rows.map((row, i) => (i === index ? { ...row, ...patch } : row)))
}

function onSelectShow(index: number, show: Show) {
  updateRow(index, {
    name: show.name,
    type: 'series',
    selectedShowId: props.folderMap[show.name]?.shokoId,
  })
}

function onApplyShow(value: string) {
  const name = value.trim()
  if (!name) return
  emit('apply-all', { name })
  bulkShowName.value = ''
}

function applySeason() {
  emit('apply-all', { season: Number(bulkSeason.value) })
}

const readyCount = computed(() => props.rows.filter(r => rowStatus(r) !== 'needs-name').length)
const totalFiles = computed(() => props.rows.reduce((sum, r) => sum + r.source.videoCount, 0))
const totalSize = computed(() => props.rows.reduce((sum, r) => sum + r.source.size, 0))
const missingNames = computed(() => props.rows.filter(r => rowStatus(r) === 'needs-name').length)
const blockedReason = computed(() => {
  if (!props.rows.length) return 'Select at least one download'
  if (missingNames.value > 0) {
    return `${missingNames.value} row${missingNames.value !== 1 ? 's' : ''} need a name`
  }
  return ''
})

function statusVariant(status: ReturnType<typeof rowStatus>): 'default' | 'secondary' | 'outline' | 'destructive' {
  if (status === 'needs-name') return 'destructive'
  if (status === 'multi-season') return 'outline'
  if (status === 'already-linked') return 'secondary'
  return 'default'
}
</script>

<template>
  <Card glass>
    <CardHeader>
      <CardTitle>Destinations</CardTitle>
      <CardDescription>
        Set where each download goes. Use the bulk controls to assign the whole batch at once.
      </CardDescription>
    </CardHeader>
    <CardContent class="space-y-4">
      <!-- Bulk actions -->
      <div class="flex flex-wrap items-center gap-2 rounded-lg border bg-muted/30 p-3">
        <span class="text-sm font-medium text-muted-foreground">Apply to all:</span>

        <div class="w-full sm:w-56">
          <ShowPicker
            :model-value="bulkShowName"
            media-type="series"
            :shows="shows"
            :existing-movies="existingMovies"
            :folder-map="folderMap"
            placeholder="Set show for all"
            @update:model-value="onApplyShow"
          />
        </div>

        <div class="flex items-center gap-1">
          <Input v-model.number="bulkSeason" aria-label="Season for all series" type="number" min="0" max="99" class="h-9 w-20" />
          <Button variant="outline" size="sm" class="h-9" @click="applySeason">Set season</Button>
        </div>

        <div class="flex rounded-md border">
          <Button
            variant="ghost"
            size="sm"
            class="h-9 rounded-none rounded-l-md"
            @click="emit('apply-all', { type: 'series' })"
          >
            Series
          </Button>
          <Button
            variant="ghost"
            size="sm"
            class="h-9 rounded-none rounded-r-md border-l"
            @click="emit('apply-all', { type: 'movie' })"
          >
            Movie
          </Button>
        </div>

        <Button variant="ghost" size="sm" class="h-9 gap-1.5" @click="emit('use-detected')">
          <RotateCcw class="h-3.5 w-3.5" />
          Use detected values
        </Button>
      </div>

      <!-- Desktop table -->
      <div class="hidden overflow-x-auto rounded-lg border xl:block">
        <table class="w-full table-fixed text-sm">
          <thead class="border-b bg-muted/30 text-left text-xs text-muted-foreground">
            <tr>
              <th class="p-3 font-medium">Source</th>
              <th class="w-32 p-3 font-medium">Type</th>
              <th class="w-44 p-3 font-medium">Show</th>
              <th class="w-26 p-3 font-medium">Season</th>
              <th class="p-3 font-medium">Destination</th>
              <th class="w-34 p-3 font-medium">Status</th>
              <th class="w-14 p-3"></th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="(row, i) in rows" :key="row.source.path" class="border-b last:border-b-0">
              <td class="p-3">
                <div class="flex items-center gap-2">
                  <FolderOpen v-if="row.source.isDir" class="h-4 w-4 shrink-0 text-muted-foreground" />
                  <FileVideo v-else class="h-4 w-4 shrink-0 text-muted-foreground" />
                  <div class="min-w-0">
                    <div class="line-clamp-2 wrap-anywhere font-medium" :title="row.source.name">{{ row.source.name }}</div>
                    <div class="text-xs text-muted-foreground">
                      {{ row.source.videoCount }} video{{ row.source.videoCount !== 1 ? 's' : '' }}
                      &middot; {{ formatSize(row.source.size) }}
                    </div>
                  </div>
                </div>
              </td>

              <td class="p-3">
                <div class="flex w-fit rounded-md border">
                  <button
                    type="button"
                    class="px-2 py-1 text-xs transition-colors"
                    :class="row.type === 'series' ? 'bg-primary text-primary-foreground' : 'hover:bg-accent'"
                    @click="updateRow(i, { type: 'series' })"
                  >
                    Series
                  </button>
                  <button
                    type="button"
                    class="border-l px-2 py-1 text-xs transition-colors"
                    :class="row.type === 'movie' ? 'bg-primary text-primary-foreground' : 'hover:bg-accent'"
                    @click="updateRow(i, { type: 'movie' })"
                  >
                    Movie
                  </button>
                </div>
              </td>

              <td class="p-3">
                <ShowPicker
                  :model-value="row.name"
                  :media-type="row.type"
                  :shows="shows"
                  :existing-movies="existingMovies"
                  :folder-map="folderMap"
                  @update:model-value="updateRow(i, { name: $event })"
                  @select-show="onSelectShow(i, $event)"
                />
              </td>

              <td class="p-3">
                <span v-if="row.type === 'movie'" class="text-xs text-muted-foreground">—</span>
                <Badge v-else-if="row.multiSeasons.length" variant="outline" class="gap-1">
                  <Layers class="h-3 w-3" />
                  {{ seasonLabel(row) }}
                </Badge>
                <Input
                  v-else
                  :aria-label="'Season for ' + row.source.name"
                  :model-value="row.season"
                  type="number"
                  min="0"
                  max="99"
                  class="h-9 w-20"
                  @update:model-value="updateRow(i, { season: Number($event) })"
                />
              </td>

              <td class="p-3">
                <code class="block wrap-anywhere text-xs text-muted-foreground" :title="rowDestination(row, mediaDir, moviesDir, shows)">
                  {{ rowDestination(row, mediaDir, moviesDir, shows) }}
                </code>
              </td>

              <td class="p-3">
                <Badge :variant="statusVariant(rowStatus(row))" class="text-xs">
                  {{ rowStatusLabel(rowStatus(row)) }}
                </Badge>
              </td>

              <td class="p-3">
                <Button
                  variant="ghost"
                  size="icon"
                  class="h-7 w-7 text-muted-foreground hover:text-destructive"
                  aria-label="Remove from batch"
                  @click="emit('remove', i)"
                >
                  <Trash2 class="h-3.5 w-3.5" />
                </Button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <!-- Stacked cards for narrower screens -->
      <div class="space-y-3 xl:hidden">
        <div v-for="(row, i) in rows" :key="row.source.path" class="space-y-3 rounded-lg border p-3">
          <div class="flex items-start gap-2">
            <FolderOpen v-if="row.source.isDir" class="mt-0.5 h-4 w-4 shrink-0 text-muted-foreground" />
            <FileVideo v-else class="mt-0.5 h-4 w-4 shrink-0 text-muted-foreground" />
            <div class="min-w-0 flex-1">
              <div class="wrap-anywhere text-sm font-medium">{{ row.source.name }}</div>
              <div class="text-xs text-muted-foreground">
                {{ row.source.videoCount }} video{{ row.source.videoCount !== 1 ? 's' : '' }}
                &middot; {{ formatSize(row.source.size) }}
              </div>
            </div>
            <Button
              variant="ghost"
              size="icon"
              class="h-7 w-7 shrink-0 text-muted-foreground hover:text-destructive"
              aria-label="Remove from batch"
              @click="emit('remove', i)"
            >
              <Trash2 class="h-3.5 w-3.5" />
            </Button>
          </div>

          <div class="flex items-center gap-2">
            <div class="flex rounded-md border">
              <button
                type="button"
                class="px-2 py-1 text-xs"
                :class="row.type === 'series' ? 'bg-primary text-primary-foreground' : ''"
                @click="updateRow(i, { type: 'series' })"
              >
                Series
              </button>
              <button
                type="button"
                class="border-l px-2 py-1 text-xs"
                :class="row.type === 'movie' ? 'bg-primary text-primary-foreground' : ''"
                @click="updateRow(i, { type: 'movie' })"
              >
                Movie
              </button>
            </div>
            <Badge :variant="statusVariant(rowStatus(row))" class="text-xs">
              {{ rowStatusLabel(rowStatus(row)) }}
            </Badge>
          </div>

          <ShowPicker
            :model-value="row.name"
            :media-type="row.type"
            :shows="shows"
            :existing-movies="existingMovies"
            :folder-map="folderMap"
            @update:model-value="updateRow(i, { name: $event })"
            @select-show="onSelectShow(i, $event)"
          />

          <div class="flex items-center gap-2">
            <span v-if="row.type === 'movie'" class="text-xs text-muted-foreground">—</span>
            <Badge v-else-if="row.multiSeasons.length" variant="outline" class="gap-1">
              <Layers class="h-3 w-3" />
              {{ seasonLabel(row) }}
            </Badge>
            <Input
              v-else
              :aria-label="'Season for ' + row.source.name"
              :model-value="row.season"
              type="number"
              min="0"
              max="99"
              class="h-9 w-20"
              @update:model-value="updateRow(i, { season: Number($event) })"
            />
            <code class="min-w-0 flex-1 wrap-anywhere text-xs text-muted-foreground">
              {{ rowDestination(row, mediaDir, moviesDir, shows) }}
            </code>
          </div>
        </div>
      </div>

      <!-- Footer -->
      <div class="flex flex-col gap-3 border-t pt-4 sm:flex-row sm:items-center sm:justify-between">
        <div class="text-sm text-muted-foreground">
          <strong class="text-foreground">{{ readyCount }}</strong> of
          <strong class="text-foreground">{{ rows.length }}</strong>
          source{{ rows.length !== 1 ? 's' : '' }}
          &middot; {{ totalFiles }} file{{ totalFiles !== 1 ? 's' : '' }}
          &middot; {{ formatSize(totalSize) }}
        </div>
        <div class="flex items-center gap-2">
          <Button variant="ghost" @click="emit('back')">Back</Button>
          <Button :disabled="!!blockedReason || loading" class="gap-2" @click="emit('confirm')">
            <Loader2 v-if="loading" class="h-4 w-4 animate-spin" />
            <ArrowRight v-else class="h-4 w-4" />
            {{ loading ? 'Checking...' : 'Preview & confirm' }}
          </Button>
        </div>
      </div>
      <p v-if="blockedReason" class="text-sm text-destructive">{{ blockedReason }}</p>
    </CardContent>
  </Card>
</template>
