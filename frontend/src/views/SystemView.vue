<script setup lang="ts">
import { computed, onMounted, ref, shallowRef } from 'vue'
import {
  CheckCircle2, ChevronRight, CircleAlert, Database, DatabaseBackup, Download,
  FileDown, HardDrive, ListChecks, RefreshCw, Rss, Tv,
} from 'lucide-vue-next'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { useApi } from '@/composables/useApi'
import { useWebSocket } from '@/composables/useWebSocket'
import { duration, feedLabel, percent, shortDate, type ServiceStatus, type SystemReport, type Task } from '@/lib/system'
import { formatSize } from '@/lib/utils'

const api = useApi()
const system = shallowRef<SystemReport>()
const loading = ref(false)
const error = ref('')
const storageNames = { shows: 'Shows', movies: 'Movies', downloads: 'Downloads', data: 'App data', backups: 'Backups' }
const serviceNames = { ok: 'Connected', unconfigured: 'Not configured', timeout: 'Timed out', unavailable: 'Unavailable' }
const backupNames = { ok: 'Available', empty: 'No backups', warning: 'Needs review', unavailable: 'Unavailable' }
const storageState = { low: 'Low space', unavailable: 'Unavailable', changed: 'Mount changed', ok: 'Available' }
function serviceDetail(item: ServiceStatus) {
  if (item.status === 'ok') return item.latency + ' ms response'
  if (item.status === 'unconfigured') return 'Connect in Settings'
  return 'Check the connection in Settings'
}

const checks = computed(() => {
  const report = system.value
  if (!report) return []
  const { shoko, qbit, backups, rss, database } = report
  return [
    { name: 'Shoko', icon: Tv, status: serviceNames[shoko.status], detail: serviceDetail(shoko),
      ok: shoko.status === 'ok', optional: shoko.status === 'unconfigured', path: '/settings' },
    { name: 'qBittorrent', icon: Download, status: serviceNames[qbit.status], detail: serviceDetail(qbit),
      ok: qbit.status === 'ok', optional: qbit.status === 'unconfigured', path: '/settings' },
    { name: 'RSS Watch', icon: Rss, status: feedLabel(rss), ok: rss.status === 'ok',
      detail: rss.paused ? 'Review rules before resuming in Backups' : rss.lastCheck ? 'Last check ' + shortDate(rss.lastCheck) : rss.rules + ' rules saved',
      optional: !rss.paused && ['idle', 'waiting'].includes(rss.status), path: rss.paused ? '/backups' : '/rss' },
    { name: 'SQLite', icon: Database, status: database.status === 'ok' ? 'Quick check passed' : 'Check failed',
      detail: formatSize(database.bytes) + ' on disk, schema ' + database.schema, ok: database.status === 'ok', path: '/backups' },
    { name: 'Backups', icon: DatabaseBackup, status: backupNames[backups.status], ok: backups.status === 'ok',
      detail: backups.latest ? 'Last saved ' + shortDate(backups.latest) : 'Open Backups to review your copies', path: '/backups' },
  ]
})
const issues = computed(() => [
  ...checks.value.filter(row => !row.ok && !row.optional).map(row => row.name),
  ...(system.value?.storage ?? []).filter(row => row.status !== 'ok').map(row => storageNames[row.kind] + ' storage'),
])
const storageWarning = computed(() => system.value?.storage.some(d => d.status === 'unavailable' || d.status === 'changed'))

async function refresh() {
  if (loading.value) return
  loading.value = true
  try {
    system.value = await api.systemHealth()
    error.value = ''
  } catch (e) {
    error.value = e instanceof Error ? e.message : 'Couldn’t check the server.'
  } finally { loading.value = false }
}
onMounted(refresh)
const { on } = useWebSocket()
on('resync', refresh)
on('tasks_changed', data => {
  const task = data as Task
  if (!task.automatic && ['failed', 'completed'].includes(task.status)) refresh()
})
</script>

<template>
  <div class="mx-auto max-w-5xl space-y-5 sm:space-y-7">
    <header class="flex flex-wrap items-center justify-between gap-2">
      <h1 class="text-2xl min-[380px]:text-3xl sm:text-4xl">System health</h1>
      <Button variant="outline" aria-label="Check system health" :disabled="loading" @click="refresh">
        <RefreshCw :class="{ 'motion-safe:animate-spin': loading }" />
        <span class="hidden min-[480px]:inline">{{ loading ? 'Checking…' : 'Check now' }}</span>
      </Button>
    </header>
    <p v-if="error" role="alert" class="rounded-lg border border-amber-500/40 p-3 text-sm">
      {{ error }} {{ system ? 'Showing previous results.' : '' }} <button class="underline" @click="refresh">Retry</button>
    </p>
    <div v-if="loading && !system" role="status" class="space-y-5">
      <p class="text-sm text-muted-foreground">Checking connections and storage…</p>
      <Skeleton class="h-20" /><Skeleton class="h-64" />
    </div>
    <template v-if="system">
      <section class="flex flex-wrap items-center gap-4 rounded-xl border bg-card p-4 sm:px-5" aria-label="Server summary">
        <div class="flex min-w-0 flex-1 basis-64 items-start gap-3">
          <CircleAlert v-if="issues.length || error" class="mt-0.5 size-6 shrink-0 text-amber-700 dark:text-amber-400" />
          <CheckCircle2 v-else class="mt-0.5 size-6 shrink-0 text-teal-700 dark:text-teal-300" />
          <div class="min-w-0">
            <h2 class="font-semibold" role="status">
              {{ error ? 'Status out of date' : issues.length ? issues.length + (issues.length === 1 ? ' check needs attention' : ' checks need attention') : 'All configured services healthy' }}
            </h2>
            <p v-if="issues.length" class="mt-1 text-sm text-muted-foreground">{{ issues.join(', ') }}</p>
            <p v-else class="mt-1 text-sm text-muted-foreground">Checked {{ shortDate(system.checked) }}</p>
          </div>
        </div>
        <div class="flex flex-wrap items-center gap-x-4 gap-y-1 text-xs tabular-nums text-muted-foreground">
          <span>Checked <time :datetime="system.checked" class="text-foreground">{{ shortDate(system.checked) }}</time></span>
          <span>Version <strong class="font-medium text-foreground">{{ system.version }}</strong></span>
          <span>Uptime <strong class="font-medium text-foreground">{{ duration(system.uptime) }}</strong></span>
        </div>
      </section>

      <div class="grid items-start gap-6 lg:grid-cols-[1.25fr_1fr] lg:gap-10">
        <section>
          <h2 class="mb-1.5 text-lg font-semibold">Services and recovery</h2>
          <div class="divide-y border-y">
            <RouterLink v-for="check in checks" :key="check.name" :to="check.path"
              class="group flex items-center gap-3 py-4 hover:text-primary">
              <component :is="check.icon" class="size-5 shrink-0 text-primary" />
              <div class="min-w-0 flex-1 text-sm">
                <div class="flex flex-wrap items-center justify-between gap-x-3 gap-y-1">
                  <span class="font-semibold">{{ check.name }}</span>
                  <span class="text-xs font-medium" :class="check.ok ? 'text-teal-700 dark:text-teal-300' : check.optional ? 'text-muted-foreground' : 'text-amber-800 dark:text-amber-300'">{{ check.status }}</span>
                </div>
                <p class="mt-1 text-xs leading-relaxed tabular-nums text-muted-foreground">{{ check.detail }}</p>
              </div>
              <ChevronRight class="size-4 shrink-0 text-muted-foreground group-hover:text-primary" />
            </RouterLink>
          </div>
          <p v-if="system.backups.next" class="mt-3 text-xs text-muted-foreground">Next scheduled backup {{ shortDate(system.backups.next) }}</p>
        </section>

        <section class="min-w-0">
          <h2 class="mb-1.5 flex items-center gap-2 text-lg font-semibold"><HardDrive class="size-5 text-primary" /> Storage</h2>
          <div class="space-y-5 border-t pt-4">
            <div v-for="disk in system.storage" :key="disk.kind" class="space-y-1.5">
              <div class="flex flex-wrap items-center justify-between gap-2 text-sm">
                <span class="font-medium">{{ storageNames[disk.kind] }}</span>
                <span v-if="disk.status !== 'ok'" class="text-xs font-medium text-amber-800 dark:text-amber-300">{{ storageState[disk.status] }}</span>
                <span v-else class="text-xs tabular-nums text-muted-foreground">{{ formatSize(disk.free) }} free</span>
              </div>
              <template v-if="disk.total">
                <div class="h-1.5 overflow-hidden rounded-full bg-muted" role="meter" :aria-label="storageNames[disk.kind] + ' space used'"
                  aria-valuemin="0" aria-valuemax="100" :aria-valuenow="percent(disk.total - disk.free, disk.total)">
                  <div class="h-full rounded-full" :class="disk.status === 'low' ? 'bg-amber-500' : 'bg-primary/80'"
                    :style="{ width: percent(disk.total - disk.free, disk.total) + '%' }" />
                </div>
                <p class="flex flex-wrap justify-between gap-x-2 gap-y-1 text-xs tabular-nums text-muted-foreground">
                  <span>{{ disk.status === 'low' ? formatSize(disk.free) + ' free of ' : '' }}{{ formatSize(disk.total) }} total</span>
                  <span v-if="disk.indexed">Scanned {{ shortDate(disk.indexed) }}</span>
                </p>
              </template>
              <p v-else-if="disk.indexed" class="text-xs text-muted-foreground">Last good scan {{ shortDate(disk.indexed) }}</p>
            </div>
          </div>
          <p v-if="storageWarning" class="mt-4 rounded-lg border border-amber-500/40 p-3 text-sm">
            Check the mount and path before starting a full rescan. Saved results are kept while storage is unavailable.
          </p>
          <p v-else class="mt-4 text-xs leading-relaxed text-muted-foreground">Folders on the same drive share its free space.</p>
        </section>
      </div>

      <footer class="flex flex-wrap items-center gap-3 border-t pt-4">
        <p class="mr-auto min-w-0 flex-1 basis-64 text-xs leading-relaxed text-muted-foreground">
          Diagnostics include check results, capacities and timestamps. Credentials, addresses, paths and library titles are excluded.
        </p>
        <Button variant="outline" class="grow min-[360px]:grow-0" as-child><RouterLink to="/tasks"><ListChecks /> Tasks</RouterLink></Button>
        <Button variant="outline" class="grow min-[360px]:grow-0" as-child><a href="/api/system/diagnostics" download><FileDown /> Download diagnostics</a></Button>
      </footer>
    </template>
  </div>
</template>
