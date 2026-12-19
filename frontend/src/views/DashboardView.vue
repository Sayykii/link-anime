<script setup lang="ts">
import { computed } from 'vue'
import { useAsyncState, useTimestamp } from '@vueuse/core'
import { useRouter } from 'vue-router'
import { useLibraryStore } from '@/stores/library'
import { feedLabel, type Task } from '@/lib/system'
import { useTransfers } from '@/stores/transfers'
import { ApiError, useApi } from '@/composables/useApi'
import { useWebSocket } from '@/composables/useWebSocket'
import { formatSize, formatSpeed, formatEta, dashboardPosterUrl } from '@/lib/utils'
import { groupDownloads } from '@/lib/downloads'
import { readyToLink, downloadId, hidden } from '@/lib/inbox'
import type { DownloadItem } from '@/lib/types'
import { Button } from '@/components/ui/button'
import { Progress } from '@/components/ui/progress'
import { Skeleton } from '@/components/ui/skeleton'
import { ArrowRight, CalendarDays, CheckCircle, Clock, Download, FileVideo, FolderOpen, Inbox, Layers, Link, RefreshCw, Tv } from 'lucide-vue-next'

const api = useApi()
const router = useRouter()
const library = useLibraryStore()
const transfers = useTransfers()
const { on } = useWebSocket()

// Failures are rendered per panel instead of being reported as uncaught exceptions.
const panel = { onError: () => {}, resetOnExecute: false }

// Load each panel independently. Optional integrations can take much longer than local scans.
const { state: downloads, error: downloadError, execute: readDownloads } = useAsyncState(api.getDownloads, null, panel)
const { state: history, error: historyError, execute: readHistory } = useAsyncState(() => api.getHistory(5), null, panel)
const { state: localResult, error: localError, execute: readStats } = useAsyncState(api.getStats, null, panel)
const { state: dashboard, error: shokoError, execute: readShoko } = useAsyncState(api.shokoDashboard, null, panel)
const { state: rules, error: rssError, execute: readRules } = useAsyncState(api.rssStatus, null, panel)
const local = computed(() => localResult.value?.data)

const { state: inbox, error: inboxError, execute: readInbox } = useAsyncState(api.inbox, null, panel)
const { state: alerts, execute: readAttention } = useAsyncState(() => api.activity(true, '', 0, 12), [], panel)
const attention = computed(() => alerts.value.filter(a => a.matchStatus !== 'pending' || !inbox.value || inboxError.value))
const now = useTimestamp({ interval:30_000 })
const approvals = computed(() => inbox.value?.pending.filter(m => !hidden(inbox.value?.marks['rss/' + m.id],now.value/1000)).length)
on('rss_match', () => { readAttention(); readRules(); readInbox() })
on('shoko_import', () => readAttention())
on('shoko_verified', () => { readAttention(); readShoko() })

function refresh() {
  readInbox()
  readAttention()
  readDownloads()
  readStats()
  readHistory()
  readShoko()
  readRules()
  transfers.refresh()
}
on('resync', refresh)
on('tasks_changed', data => {
  const task = data as Task
  if (task.status !== 'completed' && task.status !== 'failed') return
  if (task.kind === 'scan' || task.kind === 'rescan') { readStats(); readDownloads() }
  if (task.kind === 'sync') readShoko()
  if (task.kind === 'recovery') { readRules(); readAttention(); readInbox() }
})
on('download_complete', () => readDownloads())
on('autolink_complete', () => { readDownloads(); readHistory(); readStats() })

const checkingLinks = computed(() => ['offline','checking'].includes(transfers.status))
const ready = computed(() => downloadError.value || checkingLinks.value ? [] : readyToLink(downloads.value ?? [],transfers.torrents)
  .filter(item => !hidden(inbox.value?.marks[downloadId(item)],now.value/1000)))
const groups = computed(() => groupDownloads(ready.value))
const stats = computed(() => shokoOff.value ? undefined : dashboard.value?.stats)
const missing = computed(() => stats.value?.MissingEpisodesCollecting)
const unavailable = computed(() => dashboard.value?.unavailable ?? [])
const shokoOff = computed(() => shokoError.value instanceof ApiError && shokoError.value.status === 400)
const shokoStatus = computed(() => {
  if (shokoOff.value) return 'Not configured'
  if (shokoError.value || unavailable.value.length === 4) return 'Unavailable'
  if (!dashboard.value) return 'Checking'
  return unavailable.value.length ? 'Partial data' : 'Connected'
})
const rssStatus = computed(() => rssError.value ? 'Unavailable' : rules.value ? feedLabel(rules.value) : 'Checking')
const integrations = computed(() => [
  { name: 'Shoko', text: shokoStatus.value, to: shokoOff.value ? '/settings' : '/activity?tab=shoko', ok: shokoStatus.value === 'Connected' },
  { name: 'qBittorrent', text: { checking: 'Checking', ready: transfers.live ? 'Live' : 'Connected', unconfigured: 'Not configured', offline: 'Unavailable' }[transfers.status],
    to: transfers.status === 'ready' ? '/downloads?tab=torrents' : '/settings', ok: transfers.status === 'ready' },
  { name: 'RSS', text: rssStatus.value, to: rules.value?.paused ? '/backups' : '/rss', ok: !rssError.value && rules.value?.status === 'ok' },
])
const counts = computed(() => stats.value ? [
  ['Series', stats.value.SeriesCount], ['Files', stats.value.FileCount],
  ['Watched episodes', stats.value.WatchedEpisodes], ['Library size', formatSize(stats.value.FileSize)],
] : local.value ? [
  ['Shows', local.value.shows], ['Seasons', local.value.seasons], ['Episodes', local.value.episodes],
  ['Movies', local.value.movies], ['Library size', formatSize(local.value.size)],
] : [])

function start(items: DownloadItem[]) {
  library.pendingSources = items.map(item => item.name)
  router.push('/link')
}

function dateLabel(value?: string) {
  if (!value) return 'TBA'
  const date = new Date(value.length === 10 ? value + 'T00:00:00' : value)
  if (Number.isNaN(date.getTime())) return value
  if (date.toDateString() === new Date().toDateString()) return 'Today'
  return date.toLocaleDateString(undefined, { month: 'short', day: 'numeric' })
}
</script>

<template>
  <div class="mx-auto max-w-[1500px] space-y-5">
    <header class="flex flex-wrap items-center justify-between gap-3">
      <h1 class="text-3xl">Dashboard</h1>
      <div class="flex items-center gap-2">
        <Button size="icon" variant="outline" aria-label="Refresh dashboard" @click="refresh"><RefreshCw /></Button>
        <Button @click="router.push('/link')"><Link /> Link files</Button>
      </div>
    </header>

    <nav aria-label="Integrations" class="flex flex-wrap gap-x-5 gap-y-2 text-xs">
      <RouterLink v-for="service in integrations" :key="service.name" :to="service.to" class="flex items-center gap-2 hover:underline">
        <span class="size-2 rounded-full" :class="service.ok ? 'bg-emerald-500' : ['Unavailable', 'Partial data', 'Check overdue', 'Paused after recovery'].includes(service.text) ? 'bg-amber-500' : 'bg-muted-foreground/50'" />
        <span class="font-medium">{{ service.name }}</span>
        <span class="text-muted-foreground">{{ service.text }}</span>
      </RouterLink>
      <RouterLink class="font-medium text-primary hover:underline" to="/system">System health</RouterLink>
    </nav>

    <p v-if="localResult?.stale.length || localError" role="alert" class="rounded-lg border border-amber-500/40 bg-amber-500/5 p-3 text-sm">
      Couldn’t verify {{ localResult?.stale.join(' and ') || 'library storage' }}. Local counts may be out of date.
      <RouterLink class="underline" to="/system">Check storage</RouterLink>
    </p>

    <p v-if="!shokoOff && (shokoError || unavailable.length)" role="status" class="text-sm text-amber-800 dark:text-amber-400">
      {{ shokoError && dashboard ? 'Shoko unavailable. Saved data may be out of date.'
        : stats ? 'Some Shoko sections are unavailable.' : local ? 'Shoko stats unavailable. Using the local library.' : 'Shoko stats unavailable.' }}
      <button class="ml-1 underline" @click="readShoko()">Retry</button>
    </p>
    <RouterLink to="/activity?tab=inbox" class="group flex items-center gap-3 rounded-xl border bg-card px-4 py-3 hover:border-primary">
      <Inbox class="size-5 shrink-0 text-primary" />
      <div class="min-w-0 flex-1">
        <h2 class="font-semibold group-hover:underline">Review inbox</h2>
        <p class="text-xs leading-5 text-muted-foreground">
          <span v-if="approvals != null && !inboxError">{{ approvals }} awaiting approval · </span>
          <span v-if="downloads && !downloadError && !checkingLinks">{{ ready.length }} ready to link · </span>
          Check matches and upgrades
        </p>
      </div>
      <ArrowRight class="size-4 shrink-0 text-primary" />
    </RouterLink>
    <section v-if="attention.length" class="rounded-xl border border-amber-500/40 bg-card p-4">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <h2 class="font-semibold">Needs attention</h2>
        <RouterLink class="text-sm text-primary hover:underline" to="/activity?attention=true">View all</RouterLink>
      </div>
      <RouterLink v-for="event in attention.slice(0, 3)" :key="event.id" :to="event.target" class="mt-3 flex items-center gap-3 text-sm hover:text-primary">
        <span class="size-2 shrink-0 rounded-full bg-amber-500" />
        <span class="min-w-0 flex-1"><span class="block truncate">{{ event.title }}</span><span class="block truncate text-xs text-muted-foreground">{{ event.detail }}</span></span>
        <ArrowRight class="size-4" />
      </RouterLink>
    </section>
    <div v-if="counts.length" class="grid grid-cols-2 gap-4 rounded-xl border bg-card p-4 sm:flex sm:flex-wrap sm:justify-between sm:px-6">
      <div v-for="[label, value] in counts" :key="label">
        <p class="text-xs text-muted-foreground">{{ label }}</p>
        <p class="mt-1 text-xl font-semibold tabular-nums">{{ value }}</p>
      </div>
      <RouterLink v-if="missing != null" to="/missing" class="group">
        <p class="text-xs text-muted-foreground">Missing episodes</p>
        <p class="mt-1 flex items-center gap-2 text-xl font-semibold group-hover:underline">{{ missing }} <ArrowRight class="size-4 text-primary" /></p>
      </RouterLink>
    </div>
    <Skeleton v-else-if="!localError" class="h-24" />

    <div class="grid items-start gap-5 lg:grid-cols-[minmax(0,3fr)_minmax(0,2fr)]">
      <div class="min-w-0 space-y-5">
        <section class="rounded-xl border bg-card">
          <div class="flex flex-wrap items-center justify-between gap-2 border-b px-4 py-3">
            <h2 class="flex items-center gap-2 font-semibold"><Link class="size-4 text-primary" /> Ready to link
              <span v-if="downloads && !downloadError && !checkingLinks" class="text-muted-foreground">{{ ready.length }}</span>
            </h2>
            <RouterLink to="/downloads?tab=local&filter=unlinked" class="text-sm text-primary hover:underline">View downloads</RouterLink>
          </div>
          <p v-if="downloadError" role="alert" class="p-5 text-sm">Couldn’t verify downloads. <RouterLink class="mr-1 underline" to="/system">Check storage</RouterLink> <button class="underline" @click="readDownloads()">Retry</button></p>
          <Skeleton v-else-if="!downloads" class="m-4 h-16" />
          <div v-else-if="checkingLinks" class="p-5 text-sm text-muted-foreground">
            {{ transfers.status === 'checking' ? 'Checking active transfers…' : 'Waiting for qBittorrent to verify active downloads.' }}
          </div>
          <div v-else-if="!ready.length" class="flex items-center gap-3 p-5 text-sm text-muted-foreground">
            <CheckCircle class="size-5 shrink-0 text-emerald-500" /> No open linking reminders.
          </div>
          <div v-else class="divide-y">
            <div v-for="group in groups.slice(0, 6)" :key="group.items[0]!.path" class="flex items-center gap-3 px-4 py-3">
              <component :is="group.items.length > 1 ? Layers : group.items[0]!.isDir ? FolderOpen : FileVideo" class="size-5 shrink-0 text-muted-foreground" />
              <div class="min-w-0 flex-1">
                <p class="truncate text-sm font-medium" :title="group.name">{{ group.name }}</p>
                <p class="truncate text-xs text-muted-foreground" :title="group.items[0]!.name">
                  {{ group.items.length > 1 ? group.items.length + ' episodes' : group.items[0]!.name }}
                </p>
              </div>
              <Button size="sm" variant="secondary" @click="start(group.items)">Link{{ group.items.length > 1 ? ' ' + group.items.length : '' }}</Button>
            </div>
          </div>
        </section>

        <section v-if="transfers.status !== 'unconfigured'" class="space-y-4 rounded-xl border bg-card p-4">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <h2 class="flex items-center gap-2 font-semibold"><Download class="size-4 text-primary" /> Downloading</h2>
            <RouterLink to="/downloads?tab=torrents" class="text-sm text-primary hover:underline">All torrents</RouterLink>
          </div>
          <p v-if="transfers.status === 'offline'" role="alert" class="text-sm">qBittorrent is unavailable. <button class="underline" @click="transfers.refresh">Retry</button></p>
          <Skeleton v-else-if="transfers.status === 'checking'" class="h-10" />
          <p v-else-if="!transfers.active.length" class="text-sm text-muted-foreground">No active downloads.</p>
          <div v-for="t in transfers.active.slice(0, 4)" :key="t.hash" class="space-y-2 text-sm">
            <div class="flex gap-2"><span class="flex-1 truncate" :title="t.name">{{ t.name }}</span>{{ (t.progress * 100).toFixed(1) }}%</div>
            <Progress :model-value="t.progress * 100" :aria-label="t.name" class="h-1.5" />
            <p class="flex justify-between text-xs text-muted-foreground">{{ formatSpeed(t.dlSpeed) }} <span v-if="formatEta(t.eta)">ETA {{ formatEta(t.eta) }}</span></p>
          </div>
        </section>
      </div>

      <div class="min-w-0 space-y-5">
        <section class="rounded-xl border bg-card p-4">
          <div class="mb-3 flex items-center justify-between gap-2">
            <h2 class="flex items-center gap-2 font-semibold"><Clock class="size-4 text-primary" /> Recently linked</h2>
            <RouterLink to="/history" class="text-sm text-primary hover:underline">History</RouterLink>
          </div>
          <p v-if="historyError" role="alert" class="text-sm">Couldn’t load history.</p>
          <Skeleton v-else-if="!history" class="h-16" />
          <p v-else-if="!history.length" class="text-sm text-muted-foreground">Your first link will appear here.</p>
          <div v-for="entry in history" :key="entry.id" class="flex items-center gap-2 py-2 text-sm">
            <div class="min-w-0 flex-1">
              <p class="truncate font-medium" :title="entry.destPath">{{ entry.showName }}<span v-if="entry.season != null"> · S{{ entry.season }}</span></p>
              <p class="truncate text-xs text-muted-foreground" :title="entry.source">{{ entry.source }}</p>
            </div>
            <time :datetime="entry.timestamp" :title="new Date(entry.timestamp).toLocaleString()" class="text-xs text-muted-foreground">{{ dateLabel(entry.timestamp) }}</time>
          </div>
        </section>
        <section v-if="dashboard?.calendar?.length" class="rounded-xl border bg-card p-4">
          <h2 class="mb-3 flex items-center gap-2 font-semibold"><CalendarDays class="size-4 text-primary" /> Airing this week</h2>
          <div v-for="ep in dashboard.calendar.slice(0, 8)" :key="ep.IDs.ID" class="flex items-center gap-2 py-2 text-sm">
            <time class="w-14 shrink-0 text-xs text-muted-foreground">{{ dateLabel(ep.AirDate) }}</time>
            <RouterLink v-if="ep.IDs.ShokoSeries" :to="'/library/series/' + ep.IDs.ShokoSeries" class="flex-1 truncate hover:underline">{{ ep.SeriesTitle }}</RouterLink>
            <span v-else class="flex-1 truncate">{{ ep.SeriesTitle }}</span>
            <span class="shrink-0 text-xs text-muted-foreground">Ep {{ ep.Number }}</span>
          </div>
        </section>
      </div>
    </div>

    <template v-for="shelf in [{ name: 'Continue watching', episodes: dashboard?.continueWatching }, { name: 'Recently added', episodes: dashboard?.recentlyAdded }]" :key="shelf.name">
      <section v-if="shelf.episodes?.length">
        <h2 class="mb-3 font-semibold">{{ shelf.name }}</h2>
        <div class="flex gap-4 overflow-x-auto pb-2">
          <button v-for="ep in shelf.episodes" :key="ep.IDs.ID" class="w-32 shrink-0 text-left hover:text-primary" :disabled="!ep.IDs.ShokoSeries"
            @click="router.push('/library/series/' + ep.IDs.ShokoSeries)">
            <span class="mb-2 flex aspect-[2/3] items-center justify-center overflow-hidden rounded-lg bg-muted">
              <img v-if="ep.SeriesPoster?.UID" :src="dashboardPosterUrl(ep.SeriesPoster)!" alt="" class="size-full object-cover" loading="lazy" />
              <Tv v-else class="text-muted-foreground" />
            </span>
            <span class="block truncate text-sm font-medium">{{ ep.SeriesTitle }}</span>
            <span class="block truncate text-xs text-muted-foreground">Ep {{ ep.Number }} · {{ ep.Title }}</span>
          </button>
        </div>
      </section>
    </template>
    <RouterLink to="/library" class="inline-flex items-center gap-2 text-sm text-primary hover:underline">Browse library <ArrowRight class="size-4" /></RouterLink>
  </div>
</template>
