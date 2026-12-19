<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useIntervalFn } from '@vueuse/core'
import { CircleCheck, FolderSync, Loader2, RefreshCw, Search, Tv } from 'lucide-vue-next'
import { toast } from 'vue-sonner'
import { episodeLabel, needsReview as issue, shokoLabels as labels } from '@/lib/repairs'
import { useApi } from '@/composables/useApi'
import { useWebSocket } from '@/composables/useWebSocket'
import type { ImportState, ShokoReview } from '@/lib/types'
import ReleaseLinks from '@/components/quality/ReleaseLinks.vue'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Progress } from '@/components/ui/progress'
import ShokoCorrection from '@/components/ShokoCorrection.vue'

const api = useApi()
const files = ref<ShokoReview[]>([])
const status = ref<ImportState>()
const error = ref('')
const statusError = ref('')
const busy = ref(false)
const loading = ref(false)
const checking = ref(false)
const filter = ref('issues')
const query = ref('')
const limit = ref(50)
const chosen = ref<ShokoReview>()
const queued = ref(false)
const problems = computed(() => files.value.filter(issue).length)
const recognized = computed(() => files.value.filter(f => f.status === 'recognized' && !issue(f)).length)
const active = computed(() => queued.value || status.value?.verification?.pending || ['Waiting', 'Queued', 'Running', 'CancellationRequested'].includes(status.value?.state ?? ''))
const visible = computed(() => {
  const q = query.value.toLowerCase().trim()
  return files.value.filter(f =>
    (filter.value === 'all' || (filter.value === 'issues' ? issue(f) : filter.value === 'duplicates' ? f.duplicates?.length : f.status === filter.value))
    && (!q || [f.path, f.expected, ...f.matches.map(episodeLabel)].some(v => v?.toLowerCase().includes(q))))
})
watch([query, filter], () => { limit.value = 50 })
async function load(refresh = false) {
  if (loading.value) return
  loading.value = true
  try {
    files.value = await api.review(refresh)
    error.value = ''
  } catch (e) {
    error.value = e instanceof Error ? e.message : 'Couldn’t load files from Shoko.'
  } finally { loading.value = false }
}
async function check() {
  if (checking.value) return
  checking.value = true
  const running = active.value
  try {
    status.value = await api.importStatus()
    statusError.value = ''
    queued.value = false
    if (running && !active.value) load(true)
  } catch (e) {
    statusError.value = e instanceof Error ? e.message : 'Import status unavailable.'
    queued.value = false
  } finally { checking.value = false }
}
async function queue() {
  busy.value = true
  try {
    await api.importFiles()
    queued.value = true
    toast.success('Import queued. Recognition can take longer.')
  } catch (e) { toast.error(e instanceof Error ? e.message : 'Couldn’t queue an import') }
  finally { busy.value = false }
}
onMounted(() => { check(); load(true) })
useWebSocket().on('resync', () => { check(); load() })
useWebSocket().on('shoko_verified', () => { check(); load() })
useWebSocket().on('shoko_import', data => { if ((data as { queued: boolean }).queued) queued.value = true })
useIntervalFn(() => { if (!document.hidden && active.value) check() }, 5000)
</script>

<template>
  <section class="space-y-5">
    <div class="space-y-3 rounded-xl border bg-card p-4">
      <div class="flex flex-wrap items-center justify-between gap-3">
        <h2 class="flex items-center gap-2 font-semibold"><FolderSync class="size-5 text-primary" /> Import new files</h2>
        <div class="flex flex-wrap gap-2">
          <Button size="sm" variant="outline" :disabled="loading || checking" @click="check(); load(true)"><RefreshCw :class="{ 'animate-spin': loading }" /> Refresh</Button>
          <Button size="sm" :disabled="busy || active || checking || !status || !!statusError" @click="queue"><Loader2 v-if="busy || active" class="animate-spin" /> Queue import</Button>
        </div>
      </div>
      <p v-if="statusError" role="status" class="text-sm text-amber-700 dark:text-amber-400">{{ statusError }}</p>
      <div v-else class="flex flex-wrap items-center gap-3 text-sm text-muted-foreground" role="status">
        <span>{{ queued ? 'Queued' : status?.verification?.pending && status.state === 'Idle' ? 'Checking matches' : status?.state ?? 'Checking…' }}</span>
        <template v-if="active && status?.state !== 'Idle' && status?.progress != null">
          <Progress class="max-w-60 flex-1" :model-value="status.progress" /> {{ Math.round(status.progress) }}%
        </template>
        <span v-else-if="status?.lastRunAt">Last run {{ new Date(status.lastRunAt).toLocaleString() }}</span>
      </div>
      <p v-if="!statusError && !queued && status?.verification?.message" role="status" class="flex items-center gap-2 text-sm" :class="status.verification.failed ? 'text-amber-700 dark:text-amber-400' : 'text-muted-foreground'">
        <Loader2 v-if="status.verification.pending" class="size-4 shrink-0 animate-spin" />
        <span>{{ status.verification.pending ? 'Verifying' : 'Last import check' }} · {{ status.verification.message }}</span>
      </p>
      <p v-else class="text-sm text-muted-foreground">Identification can continue after a scan finishes. Recent links are checked automatically after an import.</p>
    </div>

    <div v-if="error" class="space-y-2 text-sm" role="alert">
      <p>{{ error }}</p><RouterLink class="text-primary underline" to="/settings">Check Shoko settings</RouterLink>
    </div>
    <p v-else-if="loading && !files.length" class="flex items-center gap-2 text-sm"><Loader2 class="size-4 animate-spin" /> Comparing your library with Shoko…</p>
    <template v-else>
      <header class="space-y-1">
        <div class="flex flex-wrap justify-between gap-2">
          <h2 class="font-semibold">{{ problems }} to review · {{ recognized }} verified</h2>
          <RouterLink class="text-sm text-primary hover:underline" to="/repairs">Open repair center</RouterLink>
        </div>
        <p class="text-sm text-muted-foreground">Includes links in History and unmatched files from Shoko. “Check series” means the match differs from your chosen series or the folder title.</p>
      </header>
      <div class="flex flex-wrap gap-2">
        <select v-model="filter" class="filter-select max-w-full" aria-label="Filter Shoko files">
          <option value="issues">Needs review</option>
          <option value="duplicates">Duplicate episodes</option>
          <option value="all">All files</option>
          <option v-for="(label, name) in labels" :key="name" :value="name">{{ label }}</option>
        </select>
        <div class="relative min-w-0 flex-1 basis-52 sm:max-w-sm">
          <Search class="absolute left-3 top-2.5 size-4 text-muted-foreground" />
          <Input v-model="query" class="pl-9" placeholder="Search title or path…" aria-label="Search Shoko files" />
        </div>
      </div>
      <div v-if="!visible.length" class="rounded-xl border bg-card p-8 text-center text-sm text-muted-foreground">
        <CircleCheck v-if="!problems && !query" class="mx-auto mb-2 size-6 text-emerald-500" />
        {{ !problems && filter === 'issues' ? 'No file matches need review.' : 'No files match these filters.' }}
      </div>
      <div v-else class="divide-y rounded-xl border bg-card">
        <article v-for="file in visible.slice(0, limit)" :key="file.path + file.id" class="flex flex-wrap items-center gap-3 p-4 text-sm">
          <div class="min-w-0 flex-1 basis-72 space-y-1.5">
            <strong :class="issue(file) ? 'text-amber-700 dark:text-amber-400' : 'text-muted-foreground'">{{ labels[file.status] }}</strong>
            <strong v-if="file.reviewed" class="ml-2 text-teal-700 dark:text-teal-300">Versions reviewed</strong>
            <strong v-else-if="file.duplicates?.length" class="ml-2 text-amber-700 dark:text-amber-400">Duplicate episode</strong>
            <code class="block wrap-anywhere text-xs">{{ file.path }}</code>
            <code v-for="other in file.duplicates" :key="other" class="block wrap-anywhere text-xs text-muted-foreground">Same episode · {{ other }}</code>
            <p v-if="file.expected && file.status === 'different'" class="wrap-anywhere text-xs">Expected {{ file.expected }}</p>
            <RouterLink v-for="match in file.matches" :key="match.episode" :to="'/library/series/' + match.series" class="flex items-center gap-1 wrap-anywhere text-xs text-primary hover:underline">
              <Tv class="size-4 shrink-0" /> {{ episodeLabel(match) }}
            </RouterLink>
          </div>
          <ReleaseLinks v-if="file.duplicates?.length" :file="file" />
          <Button v-if="file.id && file.status !== 'ignored'" size="sm" variant="outline" @click="chosen = file">Review match</Button>
          <Button v-else-if="file.status === 'missing-local'" size="sm" variant="outline" as-child><RouterLink to="/repairs">Review links</RouterLink></Button>
        </article>
      </div>
      <Button v-if="visible.length > limit" size="sm" variant="outline" @click="limit += 50">Show more files</Button>
    </template>
    <ShokoCorrection v-if="chosen" :file="chosen" @close="chosen = undefined" @saved="chosen = undefined; load(true)" />
  </section>
</template>
