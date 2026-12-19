<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import ReleaseLinks from '@/components/quality/ReleaseLinks.vue'
import { CircleCheck, FolderSync, Loader2, RefreshCw, Search, Undo2, X } from 'lucide-vue-next'
import { toast } from 'vue-sonner'
import { useRouter } from 'vue-router'
import { ApiError, useApi } from '@/composables/useApi'
import { actionLabels, episodeLabel, findings, matchesQuery, needsReview, type RepairSelection } from '@/lib/repairs'
import type { HealthReport, RepairPlan, ShokoReview } from '@/lib/types'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import RepairDialog from '@/components/history/RepairDialog.vue'
import ShokoCorrection from '@/components/ShokoCorrection.vue'

const api = useApi()
const router = useRouter()
const report = ref<HealthReport>()
const reviews = ref<ShokoReview[]>([])
const localError = ref('')
const shokoError = ref('')
const checking = ref(false)
const comparing = ref(false)
const selection = ref<RepairSelection>()
const correction = ref<ShokoReview>()
const focusedFile = ref(Number(router.currentRoute.value.query.file) || 0)
const tab = ref<'review' | 'tracked' | 'outside' | 'undo'>(focusedFile.value ? 'tracked' : 'review')
const filter = ref('')
const query = ref('')
const limit = ref(30)
const groups = computed(() => findings(report.value, reviews.value))
const repairs = computed(() => report.value?.repairs ?? [])
const tabs = computed(() => [
  { id: 'review', label: 'To review', count: groups.value.review.length },
  { id: 'tracked', label: 'All links', count: groups.value.tracked.length },
  { id: 'outside', label: 'Untracked', count: groups.value.outside.length },
  { id: 'undo', label: 'Undo', count: repairs.value.length },
] as const)
const linked = computed(() => report.value?.files.filter(f => f.status === 'linked').length)
const recognized = computed(() => reviews.value.filter(f => f.batch && f.status === 'recognized').length)
const rows = computed(() => tab.value === 'undo' ? [] : groups.value[tab.value])
const filters = computed(() => {
  const counts = new Map<string, number>()
  for (const row of rows.value) for (const label of row.labels) counts.set(label, 1 + (counts.get(label) ?? 0))
  return counts
})
const visible = computed(() => rows.value.filter(r =>
  (!focusedFile.value || r.file?.id === focusedFile.value) && (!filter.value || r.labels.includes(filter.value)) && matchesQuery(r, query.value)))
const history = computed(() => repairs.value.filter(r =>
  [r.oldPath, r.newPath, r.newSource, r.oldSource, actionLabels[r.action]]
    .some(field => field.toLowerCase().includes(query.value.trim().toLowerCase()))))
const count = computed(() => tab.value === 'undo' ? history.value.length : visible.value.length)
watch([query, filter, tab], () => { limit.value = 30 })
watch(tab, () => {
  filter.value = ''
  query.value = ''
  if (focusedFile.value) clearFocus()
})
function clearFocus() {
  focusedFile.value = 0
  router.replace('/repairs')
}

async function scanDisk() {
  checking.value = true
  localError.value = ''
  try {
    report.value = await api.health()
  } catch (e) {
    report.value = undefined
    localError.value = e instanceof Error ? e.message : 'Could not read the library.'
  } finally { checking.value = false }
}
let reviewRequest = 0
async function scanShoko() {
  const request = ++reviewRequest
  comparing.value = true
  shokoError.value = ''
  try {
    const files = await api.review(true)
    if (request === reviewRequest) reviews.value = files
  } catch (e) {
    if (request !== reviewRequest) return
    reviews.value = []
    shokoError.value = e instanceof ApiError && e.status === 400 ? 'Connect Shoko to check episodes.'
      : e instanceof Error ? e.message : 'Shoko is unavailable.'
  } finally { if (request === reviewRequest) comparing.value = false }
}
async function scan() {
  await Promise.all([scanDisk(), scanShoko()])
  if (!filters.value.has(filter.value)) filter.value = ''
}
async function saved(plan: RepairPlan) {
  selection.value = undefined
  if (focusedFile.value && plan.action === 'archive') clearFocus()
  const moved = !shokoError.value && (plan.action === 'move' || plan.action === 'restore' && !plan.undo)
  toast.success(plan.undo ? 'Repair undone' : 'Library repaired', moved ? {
    description: 'Queue an import to let Shoko check the library.',
    action: { label: 'Open Shoko', onClick: () => router.push('/activity?tab=shoko') },
  } : {})
  if (plan.action === 'reconnect') {
    await scanDisk()
    if (!filters.value.has(filter.value)) filter.value = ''
  } else await scan()
}
onMounted(scan)
</script>

<template>
  <div class="mx-auto max-w-6xl space-y-5">
    <header class="flex flex-wrap items-center justify-between gap-3">
      <div>
        <h1 class="text-3xl">Repair center</h1>
        <p class="mt-1 text-sm text-muted-foreground">Scans are read-only. Preview and confirm each change.</p>
      </div>
      <div class="flex flex-wrap gap-2">
        <Button size="sm" variant="outline" as-child><RouterLink to="/activity?tab=shoko"><FolderSync /> Shoko import</RouterLink></Button>
        <Button size="sm" :disabled="checking || comparing" @click="scan"><RefreshCw :class="{ 'animate-spin': checking || comparing }" /> Scan again</Button>
      </div>
    </header>

    <div class="flex flex-wrap gap-x-6 gap-y-2 border-y py-3 text-sm text-muted-foreground" role="status">
      <span v-if="checking" class="inline-flex items-center gap-2"><Loader2 class="size-4 animate-spin" /> Checking hardlinks…</span>
      <span v-else-if="report"><b class="font-semibold text-foreground">{{ linked }} of {{ report.checked }}</b> hardlinks verified</span>
      <span v-if="comparing" class="inline-flex items-center gap-2"><Loader2 class="size-4 animate-spin" /> Comparing Shoko episodes…</span>
      <span v-else-if="!shokoError"><b class="font-semibold text-foreground">{{ recognized }}</b> tracked {{ recognized === 1 ? 'file' : 'files' }} recognized by Shoko</span>
      <span v-if="localError" class="wrap-anywhere text-destructive">Disk scan failed. {{ localError }}</span>
      <span v-if="shokoError" class="wrap-anywhere text-amber-700 dark:text-amber-400">Shoko check unavailable. {{ shokoError }} <RouterLink class="underline" to="/settings">Settings</RouterLink></span>
    </div>

    <div class="grid grid-cols-2 gap-1 sm:flex sm:flex-wrap" role="group" aria-label="Repair views">
      <Button v-for="item in tabs" :key="item.id" size="sm" :variant="tab === item.id ? 'secondary' : 'ghost'"
        :aria-pressed="tab === item.id" @click="tab = item.id">
        {{ item.label }} <span class="tabular-nums text-muted-foreground">{{ item.count }}</span>
      </Button>
    </div>
    <div class="flex flex-wrap items-center gap-2">
      <div class="relative min-w-0 flex-1 basis-64 sm:max-w-md">
        <Search class="absolute left-3 top-2.5 size-4 text-muted-foreground" />
        <Input v-model="query" class="px-9" placeholder="Search title, file or path…" aria-label="Search repair center" />
        <button v-if="query" class="absolute right-0 top-0 p-2.5" aria-label="Clear search" @click="query = ''"><X class="size-4" /></button>
      </div>
      <select v-if="filters.size || filter" v-model="filter" class="filter-select w-full max-w-full sm:w-auto" aria-label="Filter findings">
        <option value="">All findings</option>
        <option v-for="[label, total] in filters" :key="label" :value="label">{{ label }} ({{ total }})</option>
        <option v-if="filter && !filters.has(filter)" :value="filter">{{ filter }} (0)</option>
      </select>
    </div>
    <Button v-if="focusedFile" size="sm" variant="outline" @click="clearFocus"><X /> Show all links</Button>
    <p v-if="tab === 'outside'" class="text-sm text-muted-foreground">These videos have no active link record. They may be intentional imports. Check them manually before changing anything.</p>
    <p v-else-if="tab === 'undo'" class="text-sm text-muted-foreground">The latest local repair for each file appears here. Undo it to see earlier repairs. Shoko changes are managed separately.</p>

    <div v-if="!count" class="rounded-xl border bg-card p-8 text-center text-sm text-muted-foreground">
      <template v-if="checking || comparing">Waiting for scan results…</template>
      <template v-else-if="query || filter">No results match your filters. <button class="text-primary underline" @click="query = filter = ''">Clear filters</button></template>
      <template v-else-if="tab === 'undo'">No repairs available to undo.</template>
      <template v-else-if="localError">Check the library settings and scan again.</template>
      <template v-else-if="tab === 'review'">
        <CircleCheck class="mx-auto mb-2 size-6 text-emerald-500" />
        {{ shokoError ? 'No local link issues found. Shoko was not checked.' : 'No link or episode issues found.' }}
      </template>
      <template v-else>No files in this view.</template>
    </div>

    <div v-else-if="tab === 'undo'" class="divide-y rounded-xl border bg-card">
      <article v-for="record in history.slice(0, limit)" :key="record.id" class="flex flex-wrap items-center gap-3 p-4 text-sm">
        <div class="min-w-0 flex-1 basis-72 space-y-1">
          <strong>{{ actionLabels[record.action] }}</strong>
          <span class="ml-2 text-xs text-muted-foreground">{{ new Date(record.created).toLocaleString() }}</span>
          <code class="block wrap-anywhere text-xs">{{ record.newPath }}</code>
          <code v-if="record.action === 'reconnect'" class="block wrap-anywhere text-xs text-muted-foreground">{{ record.newSource }}</code>
        </div>
        <Button variant="outline" size="sm" :disabled="checking" @click="selection = { record }"><Undo2 /> Review undo</Button>
      </article>
    </div>
    <div v-else class="divide-y rounded-xl border bg-card">
      <article v-for="row in visible.slice(0, limit)" :key="row.path + (row.file?.id ?? row.shoko?.id ?? row.labels[0])"
        class="flex flex-wrap items-start gap-3 p-4 text-sm sm:p-5">
        <div class="min-w-0 flex-1 basis-80 space-y-2">
          <div class="flex flex-wrap items-center gap-x-3 gap-y-1">
            <strong v-if="!row.labels.length" class="text-emerald-700 dark:text-emerald-400">Linked</strong>
            <strong v-for="label in row.labels" :key="label" :class="tab === 'outside' ? 'text-muted-foreground' : 'text-amber-700 dark:text-amber-400'">{{ label }}</strong>
            <span v-if="row.file" class="wrap-anywhere font-semibold">{{ row.file.name }}{{ row.file.season >= 0 ? ' · Season ' + row.file.season : '' }}</span>
          </div>
          <p v-if="row.note" class="text-muted-foreground">{{ row.note }}</p>
          <p v-if="row.file?.filenameSeason != null && !row.shoko?.seasonConfirmed" class="text-muted-foreground">Filename suggests season {{ row.file.filenameSeason }}. Release numbering can differ.</p>
          <div class="space-y-1 text-xs">
            <code class="block wrap-anywhere">{{ row.path }}</code>
            <code v-if="row.file?.sourcePath" class="block wrap-anywhere text-muted-foreground">Source · {{ row.file.sourcePath }}</code>
            <code v-if="row.related" class="block wrap-anywhere">Also · {{ row.related }}</code>
            <code v-for="other in row.file?.otherLinks" :key="other" class="block wrap-anywhere">Existing link · {{ other }}</code>
            <code v-for="other in row.shoko?.duplicates" :key="other" class="block wrap-anywhere">Same episode · {{ other }}</code>
          </div>
          <p v-if="row.shoko?.status === 'different'" class="wrap-anywhere text-xs">Expected {{ row.shoko.expected }}</p>
          <RouterLink v-for="match in row.shoko?.matches" :key="match.episode" :to="'/library/series/' + match.series"
            class="block wrap-anywhere text-xs text-primary hover:underline">{{ episodeLabel(match) }}</RouterLink>
          <p v-if="row.shoko?.status === 'ignored'" class="text-xs text-muted-foreground">Ignored by Shoko</p>
        </div>
        <div class="flex flex-wrap gap-2">
          <Button v-for="action in row.actions" :key="action" size="sm" :disabled="checking"
            :variant="action === 'restore' || action === 'reconnect' ? 'default' : 'outline'"
            @click="selection = { file: row.file!, action }">{{ actionLabels[action] }}</Button>
          <ReleaseLinks v-if="row.shoko?.duplicates?.length" :file="row.shoko" />
          <Button v-if="row.shoko?.id && row.shoko.status !== 'ignored'" size="sm" :disabled="comparing" variant="outline" @click="correction = row.shoko">
            {{ needsReview(row.shoko) ? 'Review match' : 'Edit match' }}
          </Button>
        </div>
      </article>
    </div>
    <Button v-if="count > limit" size="sm" variant="outline" @click="limit += 30">Show more · {{ count - limit }} left</Button>
    <RepairDialog v-if="selection" :selection="selection" @close="selection = undefined" @saved="saved" />
    <ShokoCorrection v-if="correction" :file="correction" @close="correction = undefined" @saved="correction = undefined; scanShoko()" />
  </div>
</template>
