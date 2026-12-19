<script setup lang="ts">
import { ref, computed, watch } from 'vue'
import { useApi } from '@/composables/useApi'
import { usePersistedRef } from '@/composables/usePersistedRef'
import { storeToRefs } from 'pinia'
import { useTransfers } from '@/stores/transfers'
import LocalDownloads from '@/components/LocalDownloads.vue'
import { useRoute, useRouter } from 'vue-router'
import { formatSize, formatSpeed, formatEta } from '@/lib/utils'
import type { TorrentStatus, NyaaResult } from '@/lib/types'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Badge } from '@/components/ui/badge'
import { Progress } from '@/components/ui/progress'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/alert-dialog'

import { toast } from 'vue-sonner'
import {
  Search,
  Download,
  RefreshCw,
  Loader2,
  HardDrive,
  Wifi,
  WifiOff,
  Plus,
  MoreVertical,
  Pause, Play,
  Trash2,
  X,
} from 'lucide-vue-next'
import EmptyState from '@/components/EmptyState.vue'

const api = useApi()
const router = useRouter()
const route = useRoute()
const transfers = useTransfers()
const { live: wsActive, loading: loadingTorrents, torrents } = storeToRefs(transfers)
const activeTab = usePersistedRef('downloads:tab', 'local')
watch(() => route.query.tab, tab => {
  if (tab === 'local' || tab === 'torrents' || tab === 'nyaa') activeTab.value = tab
}, { immediate: true })

// Nyaa search
const nyaaQuery = ref('')
const nyaaResults = ref<NyaaResult[]>([])
const searchingNyaa = ref(false)
const nyaaFilter = ref('all')
const searched = ref(false)

// Magnet link input
const magnetLink = ref('')
const addingMagnet = ref(false)

// Search/filter across all tabs
const searchQuery = ref('')
watch(activeTab, () => {
  searchQuery.value = ''
  if (route.query.tab && route.query.tab !== activeTab.value) router.replace('/downloads')
})

// Sort and filter state
const torrentSort = usePersistedRef('downloads:torrentSort', 'name')
const torrentStatusFilter = usePersistedRef('downloads:torrentStatus', 'all')

// Torrent delete state
const deleteDialogOpen = ref(false)
const deleteTarget = ref<TorrentStatus | null>(null)
watch(() => transfers.status, status => {
  if (status !== 'ready') deleteDialogOpen.value = false
})
const deleteWithFiles = ref(false)
const deleting = ref(false)

// === Filtering logic ===
function normalize(s: string): string {
  return s.toLowerCase().replace(/[._\-]/g, ' ').replace(/\s+/g, ' ').trim()
}

function matchesFilter(candidate: string, query: string): boolean {
  if (!query) return true
  const normCandidate = normalize(candidate)
  const tokens = normalize(query).split(' ').filter(Boolean)
  return tokens.every(token => normCandidate.includes(token))
}

function torrentMatchesStatus(state: string, filter: string): boolean {
  if (filter === 'all') return true
  if (filter === 'downloading') return state === 'forcedDL' || state === 'metaDL' || state === 'downloading' || state === 'stalledDL' || state === 'queuedDL' || state === 'checkingDL'
  if (filter === 'seeding') return state === 'forcedUP' || state === 'uploading' || state === 'stalledUP'
  if (filter === 'paused') return /^(paused|stopped)/.test(state)
  if (filter === 'stalled') return state === 'stalledDL'
  if (filter === 'error') return state === 'error' || state === 'missingFiles'
  return true
}

const filteredTorrents = computed(() => {
  let items = torrents.value
  if (searchQuery.value) {
    items = items.filter(t => matchesFilter(t.name, searchQuery.value))
  }
  if (torrentStatusFilter.value !== 'all') {
    items = items.filter(t => torrentMatchesStatus(t.state, torrentStatusFilter.value))
  }
  const sorted = [...items]
  switch (torrentSort.value) {
    case 'name': sorted.sort((a, b) => a.name.localeCompare(b.name)); break
    case 'progress': sorted.sort((a, b) => b.progress - a.progress); break
    case 'size': sorted.sort((a, b) => b.size - a.size); break
    case 'speed': sorted.sort((a, b) => b.dlSpeed - a.dlSpeed); break
  }
  return sorted
})

const filteredNyaaResults = computed(() => {
  if (!searchQuery.value) return nyaaResults.value
  return nyaaResults.value.filter(r => matchesFilter(r.title, searchQuery.value))
})

let searchRequest = 0
async function searchNyaa() {
  if (!nyaaQuery.value) return
  const current = ++searchRequest
  searchingNyaa.value = true
  nyaaResults.value = []
  searched.value = false
  try {
    const results = await api.searchNyaa(nyaaQuery.value, nyaaFilter.value === 'all' ? undefined : nyaaFilter.value)
    if (current !== searchRequest) return
    nyaaResults.value = results
    searched.value = true
  } catch (e: unknown) {
    toast.error(e instanceof Error ? e.message : 'Nyaa search failed')
  } finally {
    if (current === searchRequest) searchingNyaa.value = false
  }
}

watch(() => route.query.q, q => {
  if (typeof q === 'string' && q.trim() && route.query.tab === 'nyaa') {
    nyaaQuery.value = q
    searchNyaa()
  }
}, { immediate: true })

const submitting = ref(new Set<string>())
function alreadyAdded(result: NyaaResult) {
  return submitting.value.has(result.magnet) || torrents.value.some(t =>
    result.infoHash ? t.hash.toLowerCase() === result.infoHash.toLowerCase() : t.name === result.title)
}

async function addTorrent(result: NyaaResult) {
  if (alreadyAdded(result)) return
  submitting.value.add(result.magnet)
  try {
    await api.addQbitTorrent(result.magnet, undefined, result.infoHash, result.title)
    toast.success('Submitted to qBittorrent')
    await transfers.refresh()
  } catch (e: unknown) {
    toast.error(e instanceof Error ? e.message : 'Failed to add torrent')
    submitting.value.delete(result.magnet)
  }
}

const busy = ref(new Set<string>())
function canResume(t: TorrentStatus) {
  return /^(paused|stopped|error|missingFiles)/.test(t.state)
}
async function control(t: TorrentStatus) {
  if (busy.value.has(t.hash)) return
  busy.value.add(t.hash)
  const action = canResume(t) ? 'resume' : 'pause'
  try {
    await api.control(t.hash, action)
    toast.success(action === 'resume' ? 'Resume requested' : 'Pause requested')
    await transfers.refresh()
  } catch (e) {
    toast.error(e instanceof Error ? e.message : 'Could not change torrent state')
  } finally { busy.value.delete(t.hash) }
}

async function addMagnet() {
  const magnet = magnetLink.value.trim()
  if (!magnet) return
  addingMagnet.value = true
  try {
    await api.addQbitTorrent(magnet)
    toast.success('Torrent added to qBittorrent')
    magnetLink.value = ''
    transfers.refresh()
  } catch (e: unknown) {
    toast.error(e instanceof Error ? e.message : 'Failed to add torrent')
  } finally {
    addingMagnet.value = false
  }
}

// === Torrent delete ===
function promptDelete(torrent: TorrentStatus, withFiles: boolean) {
  deleteTarget.value = torrent
  deleteWithFiles.value = withFiles
  deleteDialogOpen.value = true
}

async function confirmDelete() {
  if (!deleteTarget.value || transfers.status !== 'ready') return
  deleting.value = true
  try {
    await api.deleteQbitTorrent(deleteTarget.value.hash, deleteWithFiles.value)
    toast.success(deleteWithFiles.value ? 'Torrent and files removed' : 'Torrent removed')
    // Remove from local list immediately
    torrents.value = torrents.value.filter(t => t.hash !== deleteTarget.value!.hash)
    transfers.refresh()
  } catch (e: unknown) {
    toast.error(e instanceof Error ? e.message : 'Failed to delete torrent')
  } finally {
    deleting.value = false
    deleteDialogOpen.value = false
    deleteTarget.value = null
  }
}

function torrentStateLabel(state: string): string {
  const map: Record<string, string> = {
    downloading: 'Downloading',
    stalledDL: 'Stalled',
    uploading: 'Seeding',
    stalledUP: 'Seeding',
    stoppedDL: 'Paused',
    stoppedUP: 'Completed',
    pausedDL: 'Paused',
    pausedUP: 'Completed',
    queuedDL: 'Queued',
    checkingDL: 'Checking',
    error: 'Error',
    missingFiles: 'Files missing',
    forcedDL: 'Downloading',
    metaDL: 'Getting metadata',
  }
  return map[state] || state
}

function torrentStateVariant(state: string): 'default' | 'secondary' | 'outline' | 'destructive' {
  if (state === 'downloading') return 'default'
  if (['error', 'missingFiles', 'stalledDL'].includes(state)) return 'destructive'
  if (state.includes('UP') || state === 'uploading') return 'secondary'
  return 'outline'
}

</script>

<template>
  <div class="space-y-6">
    <div>
      <h1 class="font-display text-3xl tracking-wider uppercase">Downloads</h1>
      <p class="text-muted-foreground text-sm mt-1">Manage downloads, search Nyaa, and monitor torrents</p>
    </div>

    <Tabs v-model="activeTab">
      <div class="flex flex-col gap-3 pb-2">
        <div class="flex flex-col sm:flex-row sm:items-center gap-3">
          <TabsList class="max-w-full">
            <TabsTrigger value="local" class="gap-2">
              <HardDrive class="h-4 w-4" />
              <span class="hidden sm:inline">Local Files</span>
              <span class="sm:hidden">Local</span>
            </TabsTrigger>
            <TabsTrigger value="torrents" class="gap-2">
              <Download class="h-4 w-4" />
              Torrents
              <span
                v-if="wsActive"
                class="ml-1 h-2 w-2 rounded-full bg-green-500 animate-pulse"
                title="Live updates active"
              ></span>
            </TabsTrigger>
            <TabsTrigger value="nyaa" class="gap-2">
              <Search class="h-4 w-4" />
              Nyaa
            </TabsTrigger>
          </TabsList>

          <!-- Global filter input -->
          <div class="relative min-w-0 flex-1 max-w-sm">
            <Search class="absolute left-2.5 top-2.5 h-4 w-4 text-muted-foreground" />
            <Input
              v-model="searchQuery"
              placeholder="Filter results..." aria-label="Filter results"
              class="pl-9 h-9"
            />
            <button
              v-if="searchQuery"
              class="absolute right-2.5 top-2.5 text-muted-foreground hover:text-foreground"
              @click="searchQuery = ''"
            >
              <X class="h-4 w-4" />
            </button>
          </div>
        </div>

        <div v-if="activeTab === 'torrents' && transfers.status === 'ready'" class="flex flex-wrap gap-2">
          <select v-model="torrentStatusFilter" class="filter-select" aria-label="Torrent status">
            <option value="all">All statuses</option>
            <option value="downloading">Downloading</option>
            <option value="seeding">Seeding</option>
            <option value="paused">Paused</option>
            <option value="stalled">Stalled</option>
            <option value="error">Error</option>
          </select>
          <select v-model="torrentSort" class="filter-select" aria-label="Sort torrents">
            <option value="name">Name</option>
            <option value="progress">Progress</option>
            <option value="size">Size</option>
            <option value="speed">Speed</option>
          </select>
        </div>
      </div>

      <TabsContent value="local">
        <LocalDownloads :query="searchQuery" :initial-filter="String(route.query.filter ?? '')" @clear="searchQuery = ''" />
      </TabsContent>

      <!-- Torrents (live updates via WebSocket) -->
      <TabsContent value="torrents">
        <p v-if="transfers.status === 'checking'" role="status">Connecting to qBittorrent…</p>
        <EmptyState v-else-if="transfers.status === 'unconfigured'" :icon="WifiOff" heading="Connect qBittorrent"
          description="Add your server in Settings to monitor downloads and add torrents."
          action-label="Open Settings" @action="router.push('/settings')" />
        <div v-else-if="transfers.status === 'offline'" class="space-y-3 rounded-lg border p-5">
          <p role="alert">qBittorrent is unavailable. Reconnecting…</p>
          <p v-if="transfers.lastUpdate" class="text-sm text-muted-foreground">Last checked {{ new Date(transfers.lastUpdate).toLocaleTimeString() }}. Controls are paused.</p>
          <ul v-if="torrents.length" aria-label="Last known progress" class="max-h-64 divide-y overflow-auto text-sm opacity-75">
            <li v-for="t in torrents" :key="t.hash" class="flex gap-3 py-2">
              <span class="min-w-0 flex-1 truncate">{{ t.name }}</span><span class="tabular-nums">{{ Math.round(t.progress * 100) }}%</span>
            </li>
          </ul>
          <Button :disabled="loadingTorrents" @click="transfers.refresh">Retry</Button>
          <Button variant="ghost" @click="router.push('/settings')">Open Settings</Button>
        </div>
        <Card v-else class="gap-4">
          <CardHeader class="flex flex-row flex-wrap gap-2 items-center justify-between">
            <div>
              <CardTitle class="flex items-center gap-2">
                Active Torrents
                <Badge v-if="wsActive" variant="outline" class="gap-1 text-xs font-normal">
                  <Wifi class="h-3 w-3 text-green-500" />
                  Live
                </Badge>
                <Badge v-else variant="outline" class="gap-1 text-xs font-normal text-muted-foreground">
                  <WifiOff class="h-3 w-3" />
                  Snapshot
                </Badge>
              </CardTitle>
              <CardDescription>
                {{ wsActive ? 'Auto-updating every 5 seconds' : transfers.lastUpdate ? 'Last checked ' + new Date(transfers.lastUpdate).toLocaleTimeString() : 'Waiting for an update…' }}
              </CardDescription>
            </div>
            <Button variant="outline" size="sm" @click="transfers.refresh" class="gap-2">
              <RefreshCw class="h-4 w-4" />
              Refresh
            </Button>
          </CardHeader>
          <CardContent class="space-y-4">
            <form @submit.prevent="addMagnet" class="flex gap-2">
              <Input v-model="magnetLink" placeholder="Paste magnet link..." class="flex-1 font-mono text-xs" />
              <Button type="submit" :disabled="addingMagnet || !magnetLink.trim()" variant="outline" class="gap-2 shrink-0">
                <Loader2 v-if="addingMagnet" class="h-4 w-4 animate-spin" />
                <Plus v-else class="h-4 w-4" />
                Add
              </Button>
            </form>
            <div v-if="loadingTorrents && !torrents.length" class="flex items-center gap-2 text-muted-foreground py-8 justify-center">
              <Loader2 class="h-4 w-4 animate-spin" />
            </div>

            <EmptyState v-else-if="!torrents.length" :icon="Download" heading="No active torrents"
              description="Add a magnet link above or search Nyaa" action-label="Search Nyaa"
              action-variant="outline" @action="activeTab = 'nyaa'" />
            <EmptyState v-else-if="!filteredTorrents.length" :icon="Search" heading="No matching torrents"
              action-label="Clear filters" @action="searchQuery = ''; torrentStatusFilter = 'all'" />
            <div v-else class="hidden xl:block">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>Name</TableHead>
                    <TableHead class="w-24">Status</TableHead>
                    <TableHead class="w-36">Progress</TableHead>
                    <TableHead class="w-24">Speed</TableHead>
                    <TableHead class="w-16">ETA</TableHead>
                    <TableHead class="w-20">Size</TableHead>
                    <TableHead class="w-10"></TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  <TableRow v-for="t in filteredTorrents" :key="t.hash">
                    <TableCell class="font-medium max-w-sm truncate" :title="t.name">{{ t.name }}</TableCell>
                    <TableCell>
                      <Badge :variant="torrentStateVariant(t.state)">{{ torrentStateLabel(t.state) }}</Badge>
                    </TableCell>
                    <TableCell>
                      <div class="flex items-center gap-2">
                        <Progress :model-value="t.progress * 100" class="w-20 h-2" />
                        <span class="text-xs tabular-nums">{{ (t.progress * 100).toFixed(1) }}%</span>
                      </div>
                    </TableCell>
                    <TableCell class="text-xs whitespace-nowrap tabular-nums">
                      <span v-if="t.dlSpeed > 0" class="text-green-600 dark:text-green-400">{{ formatSpeed(t.dlSpeed) }}</span>
                      <span v-else class="text-muted-foreground">-</span>
                    </TableCell>
                    <TableCell class="text-xs whitespace-nowrap tabular-nums">
                      <span v-if="t.eta > 0 && t.eta < 8640000">{{ formatEta(t.eta) }}</span>
                      <span v-else class="text-muted-foreground">-</span>
                    </TableCell>
                    <TableCell class="text-xs whitespace-nowrap">{{ formatSize(t.size) }}</TableCell>
                    <TableCell>
                      <DropdownMenu>
                        <DropdownMenuTrigger as-child>
                          <Button :aria-label="'Actions for ' + t.name" variant="ghost" size="sm" class="h-8 w-8 p-0">
                            <MoreVertical class="h-4 w-4" />
                          </Button>
                        </DropdownMenuTrigger>
                        <DropdownMenuContent align="end">
                          <DropdownMenuItem :disabled="busy.has(t.hash)" @click="control(t)">
                            <component :is="canResume(t) ? Play : Pause" class="mr-2 size-4" /> {{ canResume(t) ? 'Resume' : 'Pause' }}
                          </DropdownMenuItem>
                          <DropdownMenuItem @click="promptDelete(t, false)">
                            <Trash2 class="mr-2 h-4 w-4" />
                            Remove torrent
                          </DropdownMenuItem>
                          <DropdownMenuSeparator />
                          <DropdownMenuItem class="text-destructive" @click="promptDelete(t, true)">
                            <Trash2 class="mr-2 h-4 w-4" />
                            Remove + delete files
                          </DropdownMenuItem>
                        </DropdownMenuContent>
                      </DropdownMenu>
                    </TableCell>
                  </TableRow>
                </TableBody>
              </Table>
            </div>

            <!-- Mobile: Stacked card layout -->
            <div class="xl:hidden space-y-3">
              <div
                v-for="t in filteredTorrents"
                :key="'m-' + t.hash"
                class="rounded-lg border p-3 space-y-2"
              >
                <div class="flex items-start justify-between gap-2">
                  <div class="font-medium text-sm leading-tight wrap-anywhere min-w-0 flex-1">{{ t.name }}</div>
                  <DropdownMenu>
                    <DropdownMenuTrigger as-child>
                      <Button :aria-label="'Actions for ' + t.name" variant="ghost" size="sm" class="h-7 w-7 p-0 shrink-0">
                        <MoreVertical class="h-4 w-4" />
                      </Button>
                    </DropdownMenuTrigger>
                    <DropdownMenuContent align="end">
                      <DropdownMenuItem :disabled="busy.has(t.hash)" @click="control(t)">
                        <component :is="canResume(t) ? Play : Pause" class="mr-2 size-4" /> {{ canResume(t) ? 'Resume' : 'Pause' }}
                      </DropdownMenuItem>
                      <DropdownMenuItem @click="promptDelete(t, false)">
                        <Trash2 class="mr-2 h-4 w-4" />
                        Remove torrent
                      </DropdownMenuItem>
                      <DropdownMenuSeparator />
                      <DropdownMenuItem class="text-destructive" @click="promptDelete(t, true)">
                        <Trash2 class="mr-2 h-4 w-4" />
                        Remove + delete files
                      </DropdownMenuItem>
                    </DropdownMenuContent>
                  </DropdownMenu>
                </div>
                <div class="flex items-center gap-2">
                  <Badge :variant="torrentStateVariant(t.state)" class="text-xs">{{ torrentStateLabel(t.state) }}</Badge>
                  <span class="text-xs text-muted-foreground">{{ formatSize(t.size) }}</span>
                </div>
                <div class="flex items-center gap-2">
                  <Progress :model-value="t.progress * 100" class="flex-1 h-2" />
                  <span class="text-xs tabular-nums shrink-0">{{ (t.progress * 100).toFixed(1) }}%</span>
                </div>
                <div class="flex items-center gap-3 text-xs text-muted-foreground">
                  <span v-if="t.dlSpeed > 0" class="text-green-600 dark:text-green-400">{{ formatSpeed(t.dlSpeed) }}</span>
                  <span v-if="t.eta > 0 && t.eta < 8640000">ETA {{ formatEta(t.eta) }}</span>
                </div>
              </div>
            </div>
          </CardContent>
        </Card>
      </TabsContent>

      <!-- Nyaa search -->
      <TabsContent value="nyaa">
        <Card glass>
          <CardHeader>
            <CardTitle>Search Nyaa</CardTitle>
            <CardDescription>Find anime torrents on Nyaa.si</CardDescription>
          </CardHeader>
          <CardContent class="space-y-4">
            <p v-if="transfers.status === 'unconfigured'" class="text-sm text-muted-foreground">
              <RouterLink class="text-primary underline" to="/settings">Connect qBittorrent</RouterLink> to add search results.
            </p>
            <form @submit.prevent="searchNyaa" class="flex flex-col sm:flex-row gap-2">
              <Input v-model="nyaaQuery" placeholder="Search anime..." class="flex-1" />
              <Select v-model="nyaaFilter">
                <SelectTrigger class="w-full sm:w-40">
                  <SelectValue placeholder="All" />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="all">All</SelectItem>
                  <SelectItem value="trusted">Trusted</SelectItem>
                  <SelectItem value="noremakes">No Remakes</SelectItem>
                </SelectContent>
              </Select>
              <Button type="submit" :disabled="searchingNyaa || !nyaaQuery" class="gap-2">
                <Loader2 v-if="searchingNyaa" class="h-4 w-4 animate-spin" />
                <Search v-else class="h-4 w-4" />
                Search
              </Button>
            </form>

            <!-- Desktop table -->
            <div v-if="filteredNyaaResults.length" class="hidden md:block">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>Title</TableHead>
                    <TableHead class="w-20">Size</TableHead>
                    <TableHead class="w-16">S/L</TableHead>
                    <TableHead class="w-24"></TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  <TableRow v-for="(r, i) in filteredNyaaResults" :key="i">
                    <TableCell class="font-medium max-w-md truncate">{{ r.title }}</TableCell>
                    <TableCell class="text-xs whitespace-nowrap">{{ r.size }}</TableCell>
                    <TableCell class="text-xs">
                      <span class="text-green-600">{{ r.seeders }}</span>/<span class="text-red-500">{{ r.leechers }}</span>
                    </TableCell>
                    <TableCell>
                      <Button size="sm" variant="outline" :disabled="transfers.status === 'unconfigured' || alreadyAdded(r)" @click="addTorrent(r)" class="gap-1">
                        <Download class="h-3 w-3" />
                        {{ alreadyAdded(r) ? 'In qBittorrent' : 'Add' }}
                      </Button>
                    </TableCell>
                  </TableRow>
                </TableBody>
              </Table>
            </div>

            <!-- Mobile stacked layout -->
            <div v-if="filteredNyaaResults.length" class="md:hidden space-y-3">
              <div
                v-for="(r, i) in filteredNyaaResults"
                :key="'m-' + i"
                class="rounded-lg border p-3 space-y-2"
              >
                <div class="font-medium text-sm leading-tight wrap-anywhere">{{ r.title }}</div>
                <div class="flex items-center justify-between">
                  <div class="flex items-center gap-3 text-xs text-muted-foreground">
                    <span>{{ r.size }}</span>
                    <span>
                      <span class="text-green-600">{{ r.seeders }}</span>/<span class="text-red-500">{{ r.leechers }}</span>
                    </span>
                  </div>
                  <Button size="sm" variant="outline" :disabled="transfers.status === 'unconfigured' || alreadyAdded(r)" @click="addTorrent(r)" class="gap-1">
                    <Download class="h-3 w-3" />
                    {{ alreadyAdded(r) ? 'In qBittorrent' : 'Add' }}
                  </Button>
                </div>
              </div>
            </div>

            <EmptyState
              v-if="!nyaaResults.length && !searchingNyaa && searched"
              :icon="Search"
              heading="No results found"
              description="Try different search terms or filters"
            />
            <EmptyState
              v-if="!nyaaResults.length && !searchingNyaa && !searched"
              :icon="Search"
              heading="Search for anime"
              description="Enter a search query above to find torrents on Nyaa"
            />
            <EmptyState
              v-if="nyaaResults.length && !filteredNyaaResults.length && searchQuery"
              :icon="Search"
              :heading="`No results for &quot;${searchQuery}&quot;`"
              action-label="Clear filter"
              action-variant="outline"
              @action="searchQuery = ''"
            />
          </CardContent>
        </Card>
      </TabsContent>
    </Tabs>

    <!-- Delete confirmation dialog -->
    <AlertDialog v-model:open="deleteDialogOpen">
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>{{ deleteWithFiles ? 'Remove torrent and delete files?' : 'Remove torrent?' }}</AlertDialogTitle>
          <AlertDialogDescription>
            <template v-if="deleteWithFiles">
              This will remove the torrent from qBittorrent <strong>and permanently delete all downloaded files</strong>.
              This action cannot be undone.
            </template>
            <template v-else>
              This will remove the torrent from qBittorrent. Downloaded files will be kept on disk.
            </template>
            <div v-if="deleteTarget" class="mt-2 p-2 rounded bg-muted text-sm font-mono truncate">
              {{ deleteTarget.name }}
            </div>
          </AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel :disabled="deleting">Cancel</AlertDialogCancel>
          <AlertDialogAction
            :disabled="deleting"
            :class="deleteWithFiles ? 'bg-destructive text-destructive-foreground hover:bg-destructive/90' : ''"
            @click.prevent="confirmDelete"
          >
            <Loader2 v-if="deleting" class="mr-2 h-4 w-4 animate-spin" />
            {{ deleteWithFiles ? 'Delete' : 'Remove' }}
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  </div>
</template>
