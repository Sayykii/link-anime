<script setup lang="ts">
import { ref, computed, onMounted, watch } from 'vue'
import { useApi } from '@/composables/useApi'
import { useWebSocket } from '@/composables/useWebSocket'
import { useLibraryStore } from '@/stores/library'
import { useRoute, useRouter } from 'vue-router'
import type { DownloadItem, LinkResult, LinkProgress } from '@/lib/types'
import type { BatchRow } from '@/lib/batch'
import { needsLink } from '@/lib/downloads'
import { inferType } from '@/lib/batch'
import { Badge } from '@/components/ui/badge'
import { toast } from 'vue-sonner'
import { ArrowRight } from 'lucide-vue-next'

import SourceStep from '@/components/link-wizard/SourceStep.vue'
import BatchDestinationsStep from '@/components/link-wizard/BatchDestinationsStep.vue'
import ConfirmStep from '@/components/link-wizard/ConfirmStep.vue'
import ProgressStep from '@/components/link-wizard/ProgressStep.vue'
import DoneStep from '@/components/link-wizard/DoneStep.vue'

const api = useApi()
const library = useLibraryStore()
const route = useRoute()
const router = useRouter()
const { connect, on } = useWebSocket()

// Wizard state. Steps: 1 Source, 2 Destinations, 3 Confirm, 4 Progress, 5 Done.
const step = ref(1)
const loading = ref(false)
watch(step, () => document.querySelector('main')?.scrollTo({ top: 0 }), { flush: 'post' })

// Step 1: Source selection
const downloads = ref<DownloadItem[]>([])
const sourceFilter = ref('')
const showLinked = ref(false)
const selectedSources = ref<Set<string>>(new Set())

// Batch draft (steps 2-5)
const batch = ref<BatchRow[]>([])
const linkDirs = ref({ downloadDir: '', mediaDir: '', moviesDir: '' })
const previews = ref<(LinkResult | null)[]>([])
const results = ref<(LinkResult | null)[]>([])

// Progress
const activeIndices = ref<number[]>([])
const activeIndex = ref(0)
const completedCount = ref(0)
const itemPercent = ref(0)
const linkProgress = ref<LinkProgress[]>([])
/** Per-item file progress, retained so the results screen can list skips/failures. */
const progressByItem = ref<LinkProgress[][]>([])

// Shoko folder mapping for poster matching
const folderMap = ref<Record<string, { shokoId: number; name: string; posterUrl?: string }>>({})

const filteredSources = computed(() => {
  let items = downloads.value.filter(item => item.videoCount > 0)
  if (!showLinked.value) {
    items = items.filter(needsLink)
  }
  if (!sourceFilter.value) return items
  const q = sourceFilter.value.toLowerCase().replace(/[.\-_ ]+/g, ' ')
  return items.filter(d =>
    d.name.toLowerCase().replace(/[.\-_ ]+/g, ' ').includes(q)
  )
})

const existingMovies = computed(() => library.movies.map(m => m.name))

const steps = [
  { num: 1, label: 'Source' },
  { num: 2, label: 'Destinations' },
  { num: 3, label: 'Confirm' },
  { num: 4, label: 'Linking' },
  { num: 5, label: 'Done' },
]

const canGoBack = computed(() => step.value < 4)

function goToStep(num: number) {
  if (num < step.value && canGoBack.value) step.value = num
}

// Distinct destination files targeted by more than one row in this batch.
const collisions = computed(() => {
  const byFile = new Map<string, number[]>()
  previews.value.forEach((preview, index) => {
    if (!preview) return
    for (const file of preview.files ?? []) {
      const indices = byFile.get(file) ?? []
      indices.push(index)
      byFile.set(file, indices)
    }
  })
  return [...byFile.entries()]
    .filter(([, indices]) => indices.length > 1)
    .map(([file, rows]) => ({ file, rows }))
})

const overallPercent = computed(() => {
  const total = activeIndices.value.length
  if (!total) return completedCount.value > 0 ? 100 : 0
  const done = completedCount.value + itemPercent.value / 100
  return Math.min(100, Math.round((done / total) * 100))
})

onMounted(async () => {
  connect()
  await loadDownloads()

  // A library or Shoko outage must not abort the wizard.
  try {
    await Promise.all([library.fetchShows(), library.fetchMovies()])
  } catch {
    // ignore — posters and the existing-title list are optional
  }

  try {
    linkDirs.value = await api.getLinkDirs()
  } catch {
    // ignore — destinations still render from the configured dirs once known
  }

  // Poster matching may scan the entire Shoko library. Never block a direct link.
  api.shokoFolderMap().then(map => { folderMap.value = map }).catch(() => {})

  const requested = route.query.source
    ? [String(route.query.source)]
    : library.pendingSources
  library.pendingSources = []
  if (requested.length) {
    const names = new Set(requested)
    const matches = downloads.value.filter(d => names.has(d.name))
    if (matches.length !== names.size) {
      toast.warning('Some downloads are no longer available. Review your selection.')
    }
    selectedSources.value = new Set(matches.map(item => item.path))
    if (matches.length === names.size) buildBatch(matches)
    router.replace('/link')
  }
})

on('link:progress', (data) => {
  if (step.value !== 4) return
  const p = data as LinkProgress
  linkProgress.value.push(p)
  const bucket = progressByItem.value[activeIndex.value]
  if (bucket) bucket.push(p)
  itemPercent.value = p.total ? Math.round((p.current / p.total) * 100) : 0
})

async function loadDownloads() {
  loading.value = true
  try {
    downloads.value = await api.getDownloads()
  } catch (e: unknown) {
    toast.error(e instanceof Error ? e.message : 'Failed to load downloads')
  } finally {
    loading.value = false
  }
}

function toggleSource(item: DownloadItem) {
  const set = new Set(selectedSources.value)
  if (set.has(item.path)) {
    set.delete(item.path)
  } else {
    set.add(item.path)
  }
  selectedSources.value = set
}

/** Build the batch draft from the selected sources, prefilling from release names. */
function buildBatch(items: DownloadItem[]) {
  if (!items.length) return
  batch.value = items.map((source): BatchRow => {
    const { name, season, isEpisode } = source.parsed
    const detectedType = inferType(source, season, isEpisode)
    return {
      source,
      type: detectedType,
      detectedType,
      name: name || source.name,
      season: season ?? 1,
      detectedName: name || source.name,
      detectedSeason: season,
      multiSeasons: source.seasons,
    }
  })
  previews.value = []
  results.value = []
  step.value = 2
}

function startLinking() {
  const queue = downloads.value.filter(d => selectedSources.value.has(d.path))
  buildBatch(queue)
}

function selectSource(item: DownloadItem) {
  selectedSources.value = new Set([item.path])
  buildBatch([item])
}

function onRowsUpdate(rows: BatchRow[]) {
  batch.value = rows
  previews.value = []
}

function applyAll(patch: Partial<Pick<BatchRow, 'name' | 'season' | 'type'>>) {
  batch.value = batch.value.map((row) => {
    // A season pack is linked to the show root; the season field does not apply.
    if (patch.season !== undefined && row.multiSeasons.length) return row
    return { ...row, ...patch }
  })
  previews.value = []
}

function useDetected() {
  batch.value = batch.value.map(row => ({
    ...row,
    name: row.detectedName,
    season: row.detectedSeason ?? 1,
    type: row.detectedType,
    selectedShowId: undefined,
  }))
  previews.value = []
}

function removeRow(index: number) {
  batch.value = batch.value.filter((_, i) => i !== index)
  previews.value = []
  if (!batch.value.length) step.value = 1
}

function linkRequestFor(row: BatchRow, dryRun: boolean) {
  return {
    source: row.source.name,
    type: row.type,
    name: row.name,
    // The backend ignores the season for season packs; send 0 for clarity.
    season: row.type === 'series' && !row.multiSeasons.length ? row.season : 0,
    dryRun,
  }
}

async function goToConfirm() {
  if (!batch.value.length || loading.value) return
  loading.value = true
  previews.value = []
  try {
    const rows = batch.value
    const checked = await Promise.all(rows.map(row =>
      api.linkPreview(linkRequestFor(row, true)).catch(() => null)
    ))
    if (batch.value !== rows || step.value !== 2) return
    previews.value = checked
    step.value = 3
  } finally {
    loading.value = false
  }
}

async function executeBatch(indices?: number[]) {
  if (!indices && (previews.value.length !== batch.value.length || previews.value.some(p => !p) || !previews.value.some(p => p?.linked))) return
  const targets = indices ?? batch.value.map((_, i) => i)
  if (!targets.length) return

  step.value = 4
  activeIndices.value = targets
  activeIndex.value = targets[0] ?? 0
  completedCount.value = 0
  itemPercent.value = 0
  linkProgress.value = []
  if (progressByItem.value.length !== batch.value.length) {
    progressByItem.value = batch.value.map(() => [])
  }
  for (const i of targets) {
    results.value[i] = null
    progressByItem.value[i] = []
  }

  for (const i of targets) {
    const row = batch.value[i]
    if (!row) {
      completedCount.value++
      continue
    }
    activeIndex.value = i
    linkProgress.value = []
    itemPercent.value = 0
    try {
      results.value[i] = await api.link(linkRequestFor(row, false))
    } catch {
      results.value[i] = null
    }
    completedCount.value++
  }

  step.value = 5
  const linked = targets.reduce((sum, i) => sum + (results.value[i]?.linked ?? 0), 0)
  if (linked > 0) {
    toast.success(`Linked ${linked} file${linked !== 1 ? 's' : ''}`)
  }
}

function retryFailed(indices: number[]) {
  if (indices.length) executeBatch(indices)
}

function reset() {
  step.value = 1
  batch.value = []
  previews.value = []
  results.value = []
  activeIndices.value = []
  activeIndex.value = 0
  completedCount.value = 0
  itemPercent.value = 0
  linkProgress.value = []
  progressByItem.value = []
  sourceFilter.value = ''
  selectedSources.value = new Set()
  loadDownloads()
}
</script>

<template>
  <div class="space-y-6">
    <div>
      <h1 class="font-display text-3xl tracking-wider uppercase">Link Wizard</h1>
      <p class="text-muted-foreground text-sm mt-1">Hardlink anime from downloads to your media library</p>
    </div>

    <!-- Step indicator -->
    <p class="text-sm text-muted-foreground sm:hidden" aria-live="polite">
      Step {{ step }} of {{ steps.length }} · {{ steps[step - 1]?.label }}
    </p>
    <div class="hidden flex-wrap items-center text-sm sm:flex sm:gap-2">
      <template v-for="(s, i) in steps" :key="s.num">
        <button
          type="button"
          :disabled="!(s.num < step && canGoBack)"
          :aria-current="s.num === step ? 'step' : undefined"
          class="shrink-0"
          @click="goToStep(s.num)"
        >
          <Badge
            :variant="step >= s.num ? 'default' : 'outline'"
            :class="[
              s.num < step && canGoBack ? 'cursor-pointer hover:bg-primary/80' : '',
              'transition-colors'
            ]"
          >
            {{ s.num }}. {{ s.label }}
          </Badge>
        </button>
        <ArrowRight v-if="i < steps.length - 1" class="h-3 w-3 shrink-0 text-muted-foreground" />
      </template>
    </div>

    <!-- Steps -->
    <SourceStep
      v-if="step === 1"
      :downloads="downloads"
      :loading="loading"
      v-model:source-filter="sourceFilter"
      :show-linked="showLinked"
      :filtered-sources="filteredSources"
      :selected-sources="selectedSources"
      @update:show-linked="showLinked = $event"
      @toggle-source="toggleSource"
      @select-source="selectSource"
      @start-linking="startLinking"
    />

    <BatchDestinationsStep
      v-if="step === 2"
      :rows="batch"
      :shows="library.shows"
      :existing-movies="existingMovies"
      :folder-map="folderMap"
      :media-dir="linkDirs.mediaDir"
      :movies-dir="linkDirs.moviesDir"
      :loading="loading"
      @update:rows="onRowsUpdate"
      @apply-all="applyAll"
      @use-detected="useDetected"
      @remove="removeRow"
      @confirm="goToConfirm"
      @back="step = 1"
    />

    <ConfirmStep
      v-if="step === 3"
      :rows="batch"
      :previews="previews"
      :collisions="collisions"
      :media-dir="linkDirs.mediaDir"
      :movies-dir="linkDirs.moviesDir"
      @execute="executeBatch()"
      @back="step = 2"
    />

    <ProgressStep
      v-if="step === 4"
      :rows="batch"
      :results="results"
      :active-index="activeIndex"
      :completed-count="completedCount"
      :overall-percent="overallPercent"
      :link-progress="linkProgress"
    />

    <DoneStep
      v-if="step === 5"
      :rows="batch"
      :results="results"
      :progress="progressByItem"
      @retry="retryFailed"
      @reset="reset"
      @view-library="router.push('/library')"
    />
  </div>
</template>
