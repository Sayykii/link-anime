<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { FileVideo, FolderOpen, Layers, Link, RefreshCw, Search, X } from 'lucide-vue-next'
import { Button } from '@/components/ui/button'
import EmptyState from '@/components/EmptyState.vue'
import { useApi } from '@/composables/useApi'
import { useWebSocket } from '@/composables/useWebSocket'
import { useLibraryStore } from '@/stores/library'
import { groupDownloads, linkStatus, needsLink } from '@/lib/downloads'
import { formatSize } from '@/lib/utils'
import type { Task } from '@/lib/system'
import type { DownloadItem } from '@/lib/types'
import { usePersistedRef } from '@/composables/usePersistedRef'

const props = defineProps<{ query: string; initialFilter?: string }>()
const emit = defineEmits<{ clear: [] }>()
const api = useApi()
const router = useRouter()
const library = useLibraryStore()
const downloads = ref<DownloadItem[]>([])
const linkedSources = ref<Awaited<ReturnType<typeof api.getLinkedSources>>>({})
const loading = ref(true)
const error = ref(false)
const stale = ref(false)
const selected = ref(new Set<string>())
const sort = usePersistedRef('downloads:localSort', 'name-asc')
const type = ref('all')
const filter = ref(props.initialFilter === 'unlinked' ? 'unlinked' : 'all')
const groups = computed(() => groupDownloads(visible.value))
const visible = computed(() => {
  const tokens = props.query.toLowerCase().split(/[.\s_-]+/).filter(Boolean)
  const items = downloads.value.filter(d => {
    if (type.value === 'folders' && !d.isDir || type.value === 'files' && d.isDir) return false
    if (filter.value === 'unlinked' && !needsLink(d)) return false
    if (filter.value === 'partial' && !(d.linked && needsLink(d))) return false
    if (filter.value === 'linked' && !(d.linked && !needsLink(d))) return false
    return tokens.every(token => d.name.toLowerCase().includes(token))
  })
  const direction = sort.value.endsWith('desc') ? -1 : 1
  return items.sort((a, b) => direction * (
    sort.value.startsWith('size') ? a.size - b.size :
    sort.value.startsWith('videos') ? a.videoCount - b.videoCount :
    a.name.localeCompare(b.name, undefined, { numeric: true })
  ))
})
const selectable = computed(() => visible.value.filter(d => d.videoCount > 0))
const allSelected = computed(() => selectable.value.length > 0 && selectable.value.every(d => selected.value.has(d.name)))

function toggle(items: DownloadItem[]) {
  const remove = items.every(item => selected.value.has(item.name))
  for (const item of items) {
    if (remove) selected.value.delete(item.name)
    else selected.value.add(item.name)
  }
}

function destination(item: DownloadItem) {
  const entry = linkedSources.value[item.name]
  if (!item.linked || !entry) return ''
  return entry.showName + (entry.season != null && item.seasons.length < 2 ? ' S' + entry.season : '')
}

function link(names: string[]) {
  if (stale.value || error.value) return
  library.pendingSources = names
  router.push('/link')
}

let revision = 0
async function refresh(force = false) {
  const current = ++revision
  loading.value = true
  try {
    const [snapshot, links] = await Promise.all([api.downloadSnapshot(force), api.getLinkedSources().catch(() => ({}))])
    if (current !== revision) return
    const items = snapshot.data
    stale.value = snapshot.stale.length > 0
    downloads.value = items
    linkedSources.value = links
    selected.value = new Set(items.filter(d => selected.value.has(d.name)).map(d => d.name))
    error.value = false
  } catch {
    if (current === revision) error.value = true
  } finally {
    if (current === revision) loading.value = false
  }
}

function clearFilters() {
  type.value = filter.value = 'all'
  emit('clear')
}

const { on } = useWebSocket()
for (const event of ['download_complete', 'autolink_complete', 'resync']) on(event, () => refresh())
on('tasks_changed', data => {
  const task = data as Task
  if (['scan', 'rescan'].includes(task.kind) && ['completed', 'failed'].includes(task.status)) refresh()
})
onMounted(() => refresh())
</script>

<template>
  <div class="space-y-3">
    <div class="flex flex-wrap items-center gap-2">
      <select v-model="filter" class="filter-select" aria-label="Link status">
        <option value="all">All statuses</option>
        <option value="unlinked">Ready to link</option>
        <option value="partial">Partially linked</option>
        <option value="linked">Fully linked</option>
      </select>
      <select v-model="type" class="filter-select" aria-label="Source type">
        <option value="all">All types</option>
        <option value="folders">Folders</option>
        <option value="files">Files</option>
      </select>
      <select v-model="sort" class="filter-select" aria-label="Sort downloads">
        <option value="name-asc">Name A–Z</option>
        <option value="name-desc">Name Z–A</option>
        <option value="size-desc">Largest first</option>
        <option value="size-asc">Smallest first</option>
        <option value="videos-desc">Most videos</option>
        <option value="videos-asc">Fewest videos</option>
      </select>
      <Button class="ml-auto" size="sm" variant="outline" :disabled="loading" @click="refresh(true)">
        <RefreshCw :class="{ 'animate-spin': loading }" />Refresh
      </Button>
    </div>

    <p v-if="error || stale" role="alert" class="rounded-lg border border-amber-500/40 p-3 text-sm">
      Download storage is unavailable. {{ downloads.length ? 'Showing the last scan in read-only mode.' : '' }}
      <RouterLink to="/system" class="underline">Check storage</RouterLink>
    </p>
    <p v-if="loading && !downloads.length" role="status">Reading downloads…</p>
    <EmptyState v-else-if="!downloads.length && !error && !stale" :icon="FolderOpen" heading="No downloads yet" description="Completed downloads will appear here." />
    <EmptyState v-else-if="!visible.length && downloads.length" :icon="Search" heading="No matching downloads" action-label="Clear filters" @action="clearFilters" />
    <fieldset v-else-if="downloads.length" :disabled="stale || error" class="min-w-0 rounded-xl border bg-card">
      <label class="flex items-center gap-3 rounded-t-xl bg-muted/50 px-4 py-3 text-sm">
        <input type="checkbox" class="size-4 accent-primary" :checked="allSelected"
          :indeterminate="!allSelected && selectable.some(d => selected.has(d.name))"
          :disabled="!selectable.length" @change="toggle(selectable)" />
        Select all visible
        <span class="ml-auto text-xs text-muted-foreground">{{ visible.length }} source{{ visible.length === 1 ? '' : 's' }}</span>
      </label>
      <div v-for="group in groups" :key="group.items[0]!.path" class="border-t">
        <div v-if="group.items.length > 1" class="flex items-center gap-3 px-4 pt-3">
          <label class="flex min-w-0 flex-1 items-center gap-3 font-medium">
            <input type="checkbox" class="size-4 shrink-0 accent-primary"
              :checked="group.items.every(d => selected.has(d.name))"
              :indeterminate="group.items.some(d => selected.has(d.name)) && !group.items.every(d => selected.has(d.name))"
              @change="toggle(group.items)" />
            <Layers class="size-4 shrink-0 text-primary" /><span class="truncate">{{ group.name }}</span>
          </label>
          <Button size="sm" variant="secondary" @click="link(group.items.map(d => d.name))">
            {{ group.items.some(needsLink) ? 'Link' : 'Re-link' }} {{ group.items.length }}
          </Button>
        </div>
        <div v-for="item in group.items" :key="item.path"
          class="flex items-center gap-2 rounded-lg px-4 py-3 hover:bg-muted/40"
          :class="[selected.has(item.name) && 'bg-primary/10', group.items.length > 1 && 'sm:pl-11']">
          <label class="flex min-w-0 flex-1 items-center gap-3">
            <input type="checkbox" class="size-4 shrink-0 accent-primary" :disabled="!item.videoCount"
              :checked="selected.has(item.name)" :aria-label="'Select ' + item.name" @change="toggle([item])" />
            <component :is="item.isDir ? FolderOpen : FileVideo" class="hidden size-5 shrink-0 text-muted-foreground sm:block" />
            <span class="min-w-0">
              <span class="block wrap-anywhere text-sm font-medium" :title="item.name">{{ item.name }}</span>
              <span class="mt-1 flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted-foreground">
                <span v-if="item.isDir && item.videoCount">{{ item.videoCount }} video{{ item.videoCount === 1 ? '' : 's' }}</span>
                <span v-if="item.excludedVideos">{{ item.excludedVideos }} outside link folders</span>
                <span>{{ formatSize(item.size) }}</span>
                <span :class="item.linked ? needsLink(item) ? 'text-amber-700 dark:text-amber-400' : 'text-emerald-700 dark:text-emerald-400' : ''">{{ linkStatus(item) }}</span>
                <span class="truncate">{{ destination(item) }}</span>
              </span>
            </span>
          </label>
          <Button v-if="item.videoCount" size="sm" variant="ghost" @click="link([item.name])">
            <Link class="hidden sm:block" />{{ needsLink(item) ? 'Link' : 'Re-link' }}
          </Button>
        </div>
      </div>
    </fieldset>
    <div v-if="selected.size && !stale && !error" class="sticky bottom-2 z-10 flex items-center justify-between gap-2 rounded-lg border border-primary/40 bg-card p-3 shadow-lg">
      <Button variant="ghost" size="sm" @click="selected.clear()"><X /> Clear</Button>
      <Button @click="link([...selected])"><Link /> Link {{ selected.size }} selected</Button>
    </div>
  </div>
</template>
