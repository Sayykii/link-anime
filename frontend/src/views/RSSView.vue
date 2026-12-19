<script setup lang="ts">
import { useRoute } from 'vue-router'
import { useWebSocket } from '@/composables/useWebSocket'
import { useTransfers } from '@/stores/transfers'
import { transferLabel } from '@/lib/episodes'
import { useDebounceFn } from '@vueuse/core'
import { ref, onMounted, computed, watch } from 'vue'
import { useApi } from '@/composables/useApi'
import type { RSSRule, RSSMatch, Decision } from '@/lib/types'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Badge } from '@/components/ui/badge'
import { Separator } from '@/components/ui/separator'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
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
import {
  Rss,
  Plus,
  Pencil,
  Trash2,
  RefreshCw,
  Power,
  PowerOff,
  Loader2,
  Eraser,
  Search,
  X,
  Link,
  FlaskConical,
} from 'lucide-vue-next'
import { toast } from 'vue-sonner'

const api = useApi()

const rules = ref<RSSRule[]>([])
const matches = ref<RSSMatch[]>([])
const loading = ref(true)
const polling = ref(false)
const paused = ref(false)
const statusKnown = ref(false)
const overdue = ref(false)
const route = useRoute()
const activeTab = ref(route.query.tab === 'matches' ? 'matches' : 'rules')
const transfers = useTransfers()
const busy = ref(0)
const needsReview = ref(false)
const limit = ref(100)
const progress = computed(() => new Map((transfers.status === 'ready' ? transfers.torrents : []).map(t => [t.hash.toLowerCase(), transferLabel(t)])))
const requiresAction = (m: RSSMatch) => m.status === 'pending' || m.status.endsWith('failed')
const statusText: Record<RSSMatch['status'], string> = {
  legacy: 'Earlier match', pending: 'Awaiting approval', queued: 'Queued', downloading: 'In qBittorrent', complete: 'Downloaded',
  linked: 'Linked', failed: 'Submission failed', transfer_failed: 'Transfer failed', link_failed: 'Link failed',
  dismissed: 'Dismissed', skipped: 'Skipped',
}
const labels: Record<Decision['action'], string> = { queue: 'Queue', review: 'Review', skip: 'Skip' }
const refreshMatches = useDebounceFn(() => loadData(false), 350)
useWebSocket().on('rss_match', refreshMatches)
useWebSocket().on('resync', refreshMatches)
async function act(match: RSSMatch, action: 'approve' | 'dismiss' | 'retry') {
  busy.value = match.id
  try {
    await api.actOnMatch(match, action)
    await loadData(false)
    const result = matches.value.find(m => m.id === match.id)
    if (result && requiresAction(result)) toast.warning(result.reason)
  } catch (e) {
    toast.error(e instanceof Error ? e.message : 'Could not update this match')
  } finally { busy.value = 0 }
}
const filterRuleId = ref<number | null>(null)

// Dialog state
const showRuleDialog = ref(false)
const editingRule = ref<RSSRule | null>(null)
const savingRule = ref(false)

// Delete confirmation
const showDeleteDialog = ref(false)
const deletingRule = ref<RSSRule | null>(null)

// Clear matches confirmation
const showClearDialog = ref(false)
const clearingRule = ref<RSSRule | null>(null)

// Test query
const testResults = ref<Decision[] | null>(null)
const testLoading = ref(false)

// Form fields
const form = ref({
  name: '',
  query: '',
  showName: '',
  season: 1,
  mediaType: 'series' as 'series' | 'movie',
  minSeeders: 1,
  resolution: '',
  filter: 'noremakes',
  category: '1_2',
  groups: '',
  approval: true,
  autoLink: true,
  enabled: true,
})

// Search and date filter for matches
const matchSearch = ref('')
const matchDateFilter = ref('all') // 'all' | '24h' | '7d' | '30d'

const filteredMatches = computed(() => {
  let items = needsReview.value ? matches.value.filter(requiresAction) : matches.value
  if (filterRuleId.value) {
    items = items.filter(m => m.ruleId === filterRuleId.value)
  }
  if (matchSearch.value) {
    const q = matchSearch.value.toLowerCase()
    items = items.filter(m => m.title.toLowerCase().includes(q))
  }
  if (matchDateFilter.value !== 'all') {
    const now = Date.now()
    const cutoffs: Record<string, number> = { '24h': 86400000, '7d': 604800000, '30d': 2592000000 }
    const cutoff = cutoffs[matchDateFilter.value]
    if (cutoff) {
      items = items.filter(m => m.matched && now - new Date(m.matched).getTime() < cutoff)
    }
  }
  return items
})

onMounted(async () => {
  await loadData()
})

let request = 0
async function loadData(showLoader = true) {
  const current = ++request
  if (showLoader) loading.value = true
  try {
    const [rulesData, matchesData, feed] = await Promise.all([
      api.listRSSRules(),
      api.listRSSMatches(undefined, limit.value),
      api.rssStatus().catch(() => undefined),
    ])
    if (current !== request) return
    rules.value = rulesData
    statusKnown.value = !!feed && feed.status !== 'unavailable'
    paused.value = !!feed?.paused
    overdue.value = feed?.status === 'overdue'
    matches.value = matchesData
  } catch (err: any) {
    if (current !== request) return
    statusKnown.value = false
    toast.error('Failed to load RSS data', { description: err.message })
  } finally {
    if (current === request) loading.value = false
  }
}

function openCreateDialog() {
  editingRule.value = null
  testResults.value = null
  form.value = {
    name: '',
    query: '',
    showName: '',
    season: 1,
    mediaType: 'series',
    minSeeders: 1,
    resolution: '',
    filter: 'noremakes',
    category: '1_2',
    groups: '',
    approval: true,
    autoLink: true,
    enabled: true,
  }
  showRuleDialog.value = true
}

function openEditDialog(rule: RSSRule) {
  editingRule.value = rule
  testResults.value = null
  form.value = {
    name: rule.name,
    query: rule.query,
    showName: rule.showName,
    season: rule.season,
    mediaType: rule.mediaType as 'series' | 'movie',
    minSeeders: rule.minSeeders,
    resolution: rule.resolution,
    filter: rule.filter || 'noremakes',
    category: rule.category || '1_2',
    groups: rule.groups || '',
    approval: rule.approval,
    autoLink: rule.autoLink,
    enabled: rule.enabled,
  }
  showRuleDialog.value = true
}

async function saveRule() {
  if (!form.value.name || !form.value.query || !form.value.showName) {
    toast.error('Please fill in name, query, and show name')
    return
  }

  savingRule.value = true
  try {
    if (editingRule.value) {
      await api.updateRSSRule({
        ...editingRule.value,
        ...form.value,
      })
      toast.success('Rule updated')
    } else {
      await api.createRSSRule(form.value)
      toast.success('Rule created')
    }
    showRuleDialog.value = false
    await loadData()
  } catch (err: any) {
    toast.error('Failed to save rule', { description: err.message })
  } finally {
    savingRule.value = false
  }
}

let previewRequest = 0
watch(form, () => { previewRequest++; testResults.value = null; testLoading.value = false }, { deep: true })
async function testQuery() {
  if (!form.value.query) {
    toast.error('Enter a query first')
    return
  }
  testLoading.value = true
  testResults.value = null
  try {
    const current = ++previewRequest
    const results = await api.testRSSRule(form.value)
    if (current === previewRequest) testResults.value = results
  } catch (err: any) {
    toast.error('Test failed', { description: err.message })
  } finally {
    testLoading.value = false
  }
}

async function toggleRule(rule: RSSRule) {
  try {
    await api.toggleRSSRule(rule.id, !rule.enabled)
    rule.enabled = !rule.enabled
    toast.success(rule.enabled ? 'Rule enabled' : 'Rule disabled')
  } catch (err: any) {
    toast.error('Failed to toggle rule', { description: err.message })
  }
}

function confirmDelete(rule: RSSRule) {
  deletingRule.value = rule
  showDeleteDialog.value = true
}

async function deleteRule() {
  if (!deletingRule.value) return
  try {
    await api.deleteRSSRule(deletingRule.value.id)
    toast.success('Rule deleted')
    showDeleteDialog.value = false
    await loadData()
  } catch (err: any) {
    toast.error('Failed to delete rule', { description: err.message })
  }
}

function confirmClear(rule: RSSRule) {
  clearingRule.value = rule
  showClearDialog.value = true
}

async function clearMatches() {
  if (!clearingRule.value) return
  try {
    await api.clearRSSMatches(clearingRule.value.id)
    toast.success('Matches cleared')
    showClearDialog.value = false
    await loadData()
  } catch (err: any) {
    toast.error('Failed to clear matches', { description: err.message })
  }
}

async function pollNow() {
  polling.value = true
  try {
    await api.rssPollNow()
    toast.success('Poll triggered — checking feeds now')
    // Refresh data after a short delay to allow poll to complete
    setTimeout(() => loadData(), 3000)
  } catch (err: any) {
    toast.error('Failed to trigger poll', { description: err.message })
  } finally {
    polling.value = false
  }
}

function formatDate(dateStr: string | undefined) {
  if (!dateStr) return 'Never'
  const d = new Date(dateStr)
  return d.toLocaleString()
}

const filterLabel: Record<string, string> = {
  'all': 'All',
  'noremakes': 'No Remakes',
  'trusted': 'Trusted Only',
}

const categoryLabel: Record<string, string> = {
  '1_2': 'English',
  '1_0': 'All Anime',
  '1_3': 'Non-English',
  '1_4': 'Raw',
}
</script>

<template>
  <div class="space-y-6">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div>
        <h1 class="font-display text-3xl tracking-wider uppercase">RSS Watch</h1>
        <p class="text-muted-foreground text-sm mt-1">
          Choose releases to review or queue automatically.
        </p>
      </div>
      <div class="flex gap-2">
        <Button variant="outline" size="sm" :disabled="polling || paused || !statusKnown" @click="pollNow">
          <Loader2 v-if="polling" class="mr-2 h-4 w-4 animate-spin" />
          <RefreshCw v-else class="mr-2 h-4 w-4" />
          Poll Now
        </Button>
        <Button size="sm" @click="openCreateDialog">
          <Plus class="mr-2 h-4 w-4" />
          New Rule
        </Button>
      </div>
    </div>

    <p v-if="!loading && !statusKnown" role="alert" class="rounded-lg border border-amber-500/40 bg-amber-500/10 p-4 text-sm">
      Couldn’t verify RSS status. Saved results may be out of date. <button class="underline" @click="loadData()">Retry</button>
    </p>
    <p v-else-if="overdue" role="status" class="rounded-lg border border-amber-500/40 bg-amber-500/10 p-4 text-sm">
      An RSS check is overdue. <RouterLink class="underline" to="/system">Check system health</RouterLink>
    </p>
    <p v-else-if="paused" role="status" class="rounded-lg border border-amber-500/40 bg-amber-500/10 p-4 text-sm">
      Automatic downloads and linking are paused after recovery. Review your rules and
      <RouterLink class="font-medium underline" to="/backups">resume RSS in Backups</RouterLink> when ready.
    </p>
    <Tabs v-model="activeTab">
      <TabsList>
        <TabsTrigger value="rules">
          <Rss class="mr-2 h-4 w-4" />
          Rules ({{ rules.length }})
        </TabsTrigger>
        <TabsTrigger value="matches">
          Matches ({{ matches.length }})
        </TabsTrigger>
      </TabsList>

      <!-- Rules Tab -->
      <TabsContent value="rules" class="space-y-4">
        <div v-if="loading" class="flex items-center justify-center py-12">
          <Loader2 class="h-8 w-8 animate-spin text-muted-foreground" />
        </div>

        <div v-else-if="rules.length === 0" class="text-center py-12 text-muted-foreground">
          <Rss class="h-12 w-12 mx-auto mb-4 opacity-40 animate-float" />
          <p class="font-medium text-foreground">No RSS rules yet</p>
          <p class="text-sm mt-1">Create a rule to auto-download new episodes from Nyaa</p>
          <Button class="mt-4" @click="openCreateDialog">
            <Plus class="mr-2 h-4 w-4" />
            Create First Rule
          </Button>
        </div>

        <div v-else class="grid gap-4">
          <Card v-for="rule in rules" :key="rule.id" glass :class="{ 'opacity-50': !rule.enabled }">
            <CardHeader class="pb-3">
              <div class="flex flex-wrap items-center justify-between gap-2">
                <div class="flex min-w-0 flex-wrap items-center gap-2">
                  <CardTitle class="wrap-anywhere text-base">{{ rule.name }}</CardTitle>
                  <Badge v-if="rule.enabled" variant="default" class="text-xs">Active</Badge>
                  <Badge v-else variant="secondary" class="text-xs">Disabled</Badge>
                  <Badge v-if="rule.approval" variant="outline">Review first</Badge>
                  <Badge v-if="rule.autoLink" variant="outline" class="text-xs gap-1">
                    <Link class="h-3 w-3" />
                    Auto-link
                  </Badge>
                  <Badge v-if="rule.matchCount > 0" variant="outline" class="text-xs">
                    {{ rule.matchCount }} match{{ rule.matchCount !== 1 ? 'es' : '' }}
                  </Badge>
                </div>
                <div class="flex gap-1">
                  <Button variant="ghost" size="icon" class="h-8 w-8" @click="toggleRule(rule)"
                    :title="rule.enabled ? 'Disable' : 'Enable'">
                    <Power v-if="rule.enabled" class="h-4 w-4" />
                    <PowerOff v-else class="h-4 w-4" />
                  </Button>
                  <Button variant="ghost" size="icon" class="h-8 w-8" @click="openEditDialog(rule)" title="Edit">
                    <Pencil class="h-4 w-4" />
                  </Button>
                  <Button variant="ghost" size="icon" class="h-8 w-8" @click="confirmClear(rule)"
                    title="Clear matches" :disabled="rule.matchCount === 0">
                    <Eraser class="h-4 w-4" />
                  </Button>
                  <Button variant="ghost" size="icon" class="h-8 w-8 text-destructive hover:text-destructive"
                    @click="confirmDelete(rule)" title="Delete">
                    <Trash2 class="h-4 w-4" />
                  </Button>
                </div>
              </div>
              <CardDescription class="mt-1 wrap-anywhere">
                Query: <code class="bg-muted px-1 py-0.5 rounded text-xs">{{ rule.query }}</code>
                <span v-if="rule.resolution" class="ml-2">
                  Res: <code class="bg-muted px-1 py-0.5 rounded text-xs">{{ rule.resolution }}</code>
                </span>
                <span v-if="rule.groups" class="ml-2">
                  Groups: <code class="bg-muted px-1 py-0.5 rounded text-xs">{{ rule.groups }}</code>
                </span>
                <span class="ml-2">
                  Filter: <code class="bg-muted px-1 py-0.5 rounded text-xs">{{ filterLabel[rule.filter] || rule.filter || 'No Remakes' }}</code>
                </span>
                <span v-if="rule.category && rule.category !== '1_2'" class="ml-2">
                  Category: <code class="bg-muted px-1 py-0.5 rounded text-xs">{{ categoryLabel[rule.category] || rule.category }}</code>
                </span>
                <span class="ml-2">
                  Min seeders: <code class="bg-muted px-1 py-0.5 rounded text-xs">{{ rule.minSeeders }}</code>
                </span>
              </CardDescription>
            </CardHeader>
            <CardContent class="pt-0">
              <div class="flex flex-wrap gap-x-6 gap-y-2 wrap-anywhere text-sm text-muted-foreground">
                <div>
                  <span class="font-medium text-foreground">Show:</span> {{ rule.showName }}
                </div>
                <div v-if="rule.mediaType === 'series'">
                  <span class="font-medium text-foreground">Season:</span> {{ rule.season }}
                </div>
                <div>
                  <span class="font-medium text-foreground">Type:</span> {{ rule.mediaType }}
                </div>
                <div>
                  <span class="font-medium text-foreground">Last check:</span> {{ formatDate(rule.lastCheck) }}
                </div>
              </div>
            </CardContent>
          </Card>
        </div>
      </TabsContent>

      <!-- Matches Tab -->
      <TabsContent value="matches" class="space-y-4">
        <div class="flex flex-wrap items-center justify-between gap-2 text-sm">
          <label class="flex items-center gap-2"><input v-model="needsReview" type="checkbox" class="size-4 accent-primary" /> Needs review ({{ matches.filter(requiresAction).length }})</label>
          <Button size="sm" variant="outline" @click="loadData(false)"><RefreshCw /> Refresh</Button>
        </div>
        <!-- Filter bar -->
        <div class="sticky-filter flex flex-col lg:flex-row lg:items-center gap-3">
          <div class="relative flex-1 max-w-sm">
            <Search class="absolute left-2.5 top-2.5 h-4 w-4 text-muted-foreground" />
            <Input v-model="matchSearch" placeholder="Search matches..." class="pl-9 h-9" />
            <button
              v-if="matchSearch"
              class="absolute right-2.5 top-2.5 text-muted-foreground hover:text-foreground"
              @click="matchSearch = ''"
            >
              <X class="h-4 w-4" />
            </button>
          </div>
          <Select v-model="filterRuleId as any">
            <SelectTrigger class="w-48 h-9">
              <SelectValue placeholder="All rules" />
            </SelectTrigger>
            <SelectContent>
              <SelectItem :value="null as any">All rules</SelectItem>
              <SelectItem v-for="rule in rules" :key="rule.id" :value="rule.id as any">
                {{ rule.name }}
              </SelectItem>
            </SelectContent>
          </Select>
          <div class="flex rounded-md border">
            <Button
              v-for="opt in [{ value: 'all', label: 'All' }, { value: '24h', label: '24h' }, { value: '7d', label: '7 days' }, { value: '30d', label: '30 days' }]"
              :key="opt.value"
              :variant="matchDateFilter === opt.value ? 'default' : 'ghost'"
              size="sm"
              class="rounded-none first:rounded-l-md last:rounded-r-md h-8 px-3 text-xs"
              @click="matchDateFilter = opt.value"
            >
              {{ opt.label }}
            </Button>
          </div>
          <Button v-if="filterRuleId || matchSearch || matchDateFilter !== 'all'" variant="outline" size="sm" @click="filterRuleId = null; matchSearch = ''; matchDateFilter = 'all'">
            Clear filters
          </Button>
        </div>

        <div v-if="loading" class="flex items-center justify-center py-12">
          <Loader2 class="h-8 w-8 animate-spin text-muted-foreground" />
        </div>

        <div v-else-if="filteredMatches.length === 0" class="text-center py-12 text-muted-foreground">
          <Rss class="h-12 w-12 mx-auto mb-4 opacity-40 animate-float" />
          <p class="font-medium text-foreground">No matches yet</p>
          <p class="text-sm mt-1">Matches appear when RSS polls find new torrents matching your rules</p>
        </div>

        <div v-else class="divide-y rounded-xl border bg-card">
          <article v-for="match in filteredMatches" :key="match.id" class="flex flex-wrap items-center gap-3 px-4 py-4">
            <div class="min-w-0 flex-1 basis-72 space-y-1">
              <div class="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
                <Badge :variant="match.status.endsWith('failed') ? 'destructive' : 'secondary'">{{ statusText[match.status] }}</Badge>
                <span class="wrap-anywhere">{{ match.ruleName }}</span>
                <time>{{ formatDate(match.matched) }}</time>
              </div>
              <p class="wrap-anywhere text-sm font-medium">{{ match.title }}</p>
              <p class="wrap-anywhere text-xs text-muted-foreground">{{ match.reason }}</p>
            </div>
            <div class="flex flex-wrap items-center gap-2">
              <RouterLink v-if="['legacy','queued','downloading','transfer_failed'].includes(match.status)" to="/downloads?tab=torrents" class="text-sm text-primary hover:underline">
                {{ progress.get(match.infoHash) ?? 'View transfers' }}
              </RouterLink>
              <Button v-if="match.status === 'complete' || match.status === 'link_failed'" size="sm" variant="outline" as-child>
                <RouterLink :to="{ path: '/link', query: { source: match.torrentName } }">Review links</RouterLink>
              </Button>
              <template v-if="requiresAction(match)">
                <Button size="sm" variant="ghost" :disabled="!!busy" @click="act(match, 'dismiss')">Dismiss</Button>
                <Button size="sm" :disabled="!!busy" @click="act(match, match.status === 'pending' ? 'approve' : 'retry')">
                  <Loader2 v-if="busy === match.id" class="animate-spin" />
                  {{ match.status === 'pending' ? 'Approve download' : match.status === 'link_failed' ? 'Retry link' : 'Retry download' }}
                </Button>
              </template>
            </div>
          </article>
        </div>
        <Button v-if="matches.length >= limit" variant="outline" @click="limit += 100; loadData(false)">Load older matches</Button>
      </TabsContent>
    </Tabs>

    <!-- Create/Edit Rule Dialog -->
    <Dialog v-model:open="showRuleDialog">
      <DialogContent class="sm:max-w-lg max-h-[90vh] overflow-y-auto">
        <DialogHeader>
          <DialogTitle>{{ editingRule ? 'Edit Rule' : 'Create Rule' }}</DialogTitle>
          <DialogDescription>
            {{ editingRule ? 'Update this RSS watch rule.' : 'Create a new RSS watch rule to auto-download from Nyaa.' }}
          </DialogDescription>
        </DialogHeader>

        <div class="grid gap-4 py-4">
          <div class="grid gap-2">
            <Label for="name">Rule Name</Label>
            <Input id="name" v-model="form.name" placeholder="e.g. Dandadan Weekly" />
          </div>

          <div class="grid gap-2">
            <Label for="query">Nyaa Search Query</Label>
            <Input id="query" v-model="form.query" placeholder="e.g. Dandadan 1080p" />
            <p class="text-xs text-muted-foreground">Same query you'd type on nyaa.si search</p>
          </div>

          <div class="grid gap-4 sm:grid-cols-2">
            <div class="grid gap-2">
              <Label>Nyaa Filter</Label>
              <Select v-model="form.filter">
                <SelectTrigger>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="noremakes">No Remakes</SelectItem>
                  <SelectItem value="all">All</SelectItem>
                  <SelectItem value="trusted">Trusted Only</SelectItem>
                </SelectContent>
              </Select>
            </div>
            <div class="grid gap-2">
              <Label>Category</Label>
              <Select v-model="form.category">
                <SelectTrigger>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="1_2">Anime - English</SelectItem>
                  <SelectItem value="1_0">Anime - All</SelectItem>
                  <SelectItem value="1_3">Anime - Non-English</SelectItem>
                  <SelectItem value="1_4">Anime - Raw</SelectItem>
                </SelectContent>
              </Select>
            </div>
          </div>

          <div class="grid gap-2">
            <Label for="groups">Release Groups</Label>
            <Input id="groups" v-model="form.groups" placeholder="e.g. SubsPlease, VARYG, Erai-raws" />
            <p class="text-xs text-muted-foreground">Enter accepted groups in order of preference. Leave empty for any group.</p>
          </div>

          <Separator />

          <div class="grid gap-2">
            <Label for="showName">Show Name (Library folder)</Label>
            <Input id="showName" v-model="form.showName" placeholder="e.g. Dandadan" />
            <p class="text-xs text-muted-foreground">The folder name in your media library</p>
          </div>

          <div class="grid gap-4 sm:grid-cols-2">
            <div class="grid gap-2">
              <Label>Media Type</Label>
              <Select v-model="form.mediaType">
                <SelectTrigger>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="series">Series</SelectItem>
                  <SelectItem value="movie">Movie</SelectItem>
                </SelectContent>
              </Select>
            </div>
            <div v-if="form.mediaType === 'series'" class="grid gap-2">
              <Label for="season">Season Number</Label>
              <Input id="season" type="number" v-model.number="form.season" min="1" />
            </div>
          </div>

          <Separator />

          <div class="grid gap-4 sm:grid-cols-2">
            <div class="grid gap-2">
              <Label for="minSeeders">Min Seeders</Label>
              <Input id="minSeeders" type="number" v-model.number="form.minSeeders" min="0" />
            </div>
            <div class="grid gap-2">
              <Label for="resolution">Preferred quality</Label>
              <Input id="resolution" v-model="form.resolution" placeholder="1080p, 720p" />
            </div>
          </div>

          <p class="text-xs text-muted-foreground">List qualities in order, separated by commas. Group takes priority, then quality, then seeders. Unclear episode numbers always go to review.</p>
          <label class="flex cursor-pointer items-center justify-between gap-3 rounded-lg border p-3">
            <span class="text-sm font-medium">Approve each download first</span>
            <input v-model="form.approval" type="checkbox" class="size-4 accent-primary" />
          </label>
          <label class="flex items-center justify-between rounded-lg border p-3 cursor-pointer">
            <div>
              <span class="text-sm font-medium">Auto-link</span>
              <p class="text-xs text-muted-foreground">Automatically link to your library when download completes</p>
            </div>
            <input type="checkbox" v-model="form.autoLink" class="h-4 w-4 rounded border-border accent-primary" />
          </label>

          <!-- Test Query Results -->
          <div v-if="testResults !== null" class="space-y-2">
            <Separator />
            <div class="flex items-center justify-between">
              <Label class="text-sm">Test Results ({{ testResults.length }})</Label>
              <Button variant="ghost" size="sm" @click="testResults = null" class="h-6 px-2">
                <X class="h-3 w-3" />
              </Button>
            </div>
            <div v-if="testResults.length === 0" class="text-center py-4 text-sm text-muted-foreground">
              No results match this query and filters
            </div>
            <div v-else class="max-h-64 divide-y overflow-y-auto rounded-lg border">
              <div v-for="(r, i) in testResults" :key="i" class="space-y-1 p-3 text-xs">
                <p class="wrap-anywhere font-medium">{{ r.title }}</p>
                <p><strong :class="r.action !== 'skip' && 'text-primary'">{{ labels[r.action] }}</strong> · {{ r.reason }}</p>
                <p class="text-muted-foreground">{{ r.size }} · {{ r.seeders }} seeders</p>
              </div>
            </div>
          </div>
        </div>

        <DialogFooter class="gap-2 sm:gap-0">
          <Button variant="outline" @click="testQuery" :disabled="testLoading || !form.query" class="mr-auto gap-2">
            <Loader2 v-if="testLoading" class="h-4 w-4 animate-spin" />
            <FlaskConical v-else class="h-4 w-4" />
            Test Query
          </Button>
          <Button variant="outline" @click="showRuleDialog = false">Cancel</Button>
          <Button @click="saveRule" :disabled="savingRule">
            <Loader2 v-if="savingRule" class="mr-2 h-4 w-4 animate-spin" />
            {{ editingRule ? 'Update' : 'Create' }}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>

    <!-- Delete Confirmation -->
    <AlertDialog v-model:open="showDeleteDialog">
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>Delete Rule</AlertDialogTitle>
          <AlertDialogDescription>
            Are you sure you want to delete "{{ deletingRule?.name }}"?
            This will also delete all {{ deletingRule?.matchCount || 0 }} match records.
          </AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel>Cancel</AlertDialogCancel>
          <AlertDialogAction @click="deleteRule" class="bg-destructive text-destructive-foreground hover:bg-destructive/90">
            Delete
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>

    <!-- Clear Matches Confirmation -->
    <AlertDialog v-model:open="showClearDialog">
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>Clear Matches</AlertDialogTitle>
          <AlertDialogDescription>
            Clear all match history for "{{ clearingRule?.name }}"?
            The poller will re-detect previously matched torrents on the next poll.
          </AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel>Cancel</AlertDialogCancel>
          <AlertDialogAction @click="clearMatches">Clear</AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  </div>
</template>
