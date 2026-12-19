<script setup lang="ts">
import { computed, onMounted, ref, shallowRef, watch } from 'vue'
import { useDebounceFn, useIntervalFn } from '@vueuse/core'
import { useRoute, useRouter } from 'vue-router'
import {
  AlarmClock,
  ArrowUpRight,
  CheckCircle,
  Link,
  Loader2,
  RefreshCw,
  Rss,
  Search,
  TrendingUp,
  TriangleAlert,
  X,
} from 'lucide-vue-next'
import { toast } from 'vue-sonner'
import { ApiError, useApi } from '@/composables/useApi'
import { useWebSocket } from '@/composables/useWebSocket'
import { useLibraryStore } from '@/stores/library'
import { useTransfers } from '@/stores/transfers'
import { qualityEpisodes, type QualityEpisode } from '@/lib/quality'
import { readyToLink, reviewItems, visibleItems, type ReviewItem } from '@/lib/inbox'
import type { DownloadItem, InboxAction, ReviewInbox } from '@/lib/types'
import { Button } from '@/components/ui/button'
import {
  AlertDialog,
  AlertDialogContent,
  AlertDialogTitle,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogCancel,
} from '@/components/ui/alert-dialog'

const api = useApi()
const router = useRouter()
const route = useRoute()
const transfers = useTransfers()
const library = useLibraryStore()
const inbox = shallowRef<ReviewInbox>({ pending: [], marks: {} })
const downloads = shallowRef<DownloadItem[]>([])
const episodes = shallowRef<QualityEpisode[]>([])
const loading = ref(false)
const inspecting = ref(false)
const issue = ref('')
const inboxUnavailable = ref(false)
const libraryError = ref('')
const working = ref(false)
const selected = shallowRef<ReviewItem>()
const showHidden = ref(false)
const category = ref('all')
const limit = ref(30)
const now = ref(Date.now() / 1000)
const labels = { approval: 'Approval', ambiguous: 'Check match', link: 'Ready to link', upgrade: 'Possible upgrade' }
const icons = { approval: Rss, ambiguous: TriangleAlert, link: Link, upgrade: TrendingUp }
const busy = computed(() => loading.value || working.value || inboxUnavailable.value)
const ready = computed(() =>
  ['offline', 'checking'].includes(transfers.status) ? [] : readyToLink(downloads.value, transfers.torrents)
)
const items = computed(() =>
  reviewItems(inbox.value.pending, ready.value, libraryError.value ? [] : library.files, episodes.value)
)
const open = computed(() => visibleItems(items.value, inbox.value.marks, false, now.value))
const hidden = computed(() => visibleItems(items.value, inbox.value.marks, true, now.value))
const shown = computed(() =>
  (showHidden.value ? hidden.value : open.value).filter((i) => category.value === 'all' || i.kind === category.value)
)
watch([category, showHidden], () => {
  limit.value = 30
})
useIntervalFn(() => {
  now.value = Date.now() / 1000
}, 30_000)

let revision = 0
async function load() {
  const request = ++revision
  loading.value = true
  const [results, local] = await Promise.allSettled([api.inbox(), api.getDownloads()])
  if (request !== revision) return
  const notices: string[] = []
  inboxUnavailable.value = results.status === 'rejected'
  if (results.status === 'fulfilled') {
    inbox.value = results.value
    // Follow an exact match from search, even if its reminder is hidden.
    // Opening the dialog never changes the match or reminder.
    if (route.query.match) {
      selected.value = items.value.find((i) => i.match?.id === Number(route.query.match))
      if (!selected.value) toast.info('That RSS match is no longer pending.')
      router.replace({ path: '/activity', query: { tab: 'inbox' } })
    } else if (selected.value && !items.value.some((i) => i.id === selected.value?.id)) {
      selected.value = undefined
    }
  } else notices.push('Couldn’t load approvals or saved reminders.')
  downloads.value = local.status === 'fulfilled' ? local.value : []
  if (local.status === 'rejected') notices.push('Couldn’t verify local downloads.')
  issue.value = notices.join(' ')
  now.value = Date.now() / 1000
  loading.value = false
}
async function inspect(refresh = false) {
  if (inspecting.value) return
  inspecting.value = true
  libraryError.value = ''
  episodes.value = []
  try {
    const [catalog, profiles] = await Promise.all([api.catalog(refresh), api.qualityProfiles()])
    await library.inspect(refresh)
    if (!library.inspected || library.inspectionError) throw new Error()
    episodes.value = qualityEpisodes(library.files, catalog, profiles)
  } catch (e) {
    libraryError.value =
      e instanceof ApiError && e.status === 400
        ? 'Connect Shoko to check upgrades and file matches.'
        : 'Couldn’t check upgrades and Shoko matches.'
  } finally {
    inspecting.value = false
  }
}
function refresh(force = false) {
  if (force) transfers.refresh()
  load()
  inspect(force)
}
onMounted(() => refresh())
const { on } = useWebSocket()
const reload = useDebounceFn(() => {
  if (!working.value) load()
}, 500)
const resync = useDebounceFn(() => refresh(), 500)
for (const event of ['rss_match', 'download_complete']) on(event, reload)
for (const event of ['resync', 'autolink_complete', 'shoko_verified', 'link:complete']) on(event, resync)

async function mark(item: ReviewItem, action: InboxAction) {
  if (busy.value) return
  working.value = true
  try {
    const until = await api.markReview(item.id, action)
    inbox.value = { ...inbox.value, marks: { ...inbox.value.marks, [item.id]: until } }
    toast.success(
      action === 'restore' ? 'Reminder restored' : action === 'snooze' ? 'Snoozed for 24 hours' : 'Reminder dismissed'
    )
  } catch (e) {
    toast.error(e instanceof Error ? e.message : 'Could not save your preference')
  } finally {
    working.value = false
  }
}
function link(download: DownloadItem) {
  library.pendingSources = [download.name]
  router.push('/link')
}
async function approve() {
  const match = selected.value?.match
  if (!match || busy.value) return
  working.value = true
  try {
    await api.actOnMatch(match, 'approve')
    selected.value = undefined
    await load()
    await transfers.refresh()
    toast.success('Approval processed. Check RSS Watch for the outcome.')
  } catch (e) {
    toast.error(e instanceof Error ? e.message : 'Approval failed')
    await load()
  } finally {
    working.value = false
  }
}
</script>

<template>
  <section aria-label="Review inbox" class="space-y-3">
    <div class="flex flex-wrap items-center gap-1 sm:gap-2">
      <Button size="sm" class="px-2 max-[380px]:text-xs" :variant="showHidden ? 'ghost' : 'secondary'" :aria-pressed="!showHidden" @click="showHidden=false">Open ({{ open.length }})</Button>
      <Button size="sm" class="px-2 max-[380px]:text-xs" :variant="showHidden ? 'secondary' : 'ghost'" :aria-pressed="showHidden" @click="showHidden=true">Hidden ({{ hidden.length }})</Button>
      <select v-model="category" aria-label="Review type" class="filter-select max-w-44 grow basis-24 max-[380px]:text-xs">
        <option value="all">All reviews</option>
        <option v-for="(label,kind) in labels" :key="kind" :value="kind">{{ label }}</option>
      </select>
      <Button variant="outline" size="icon" aria-label="Refresh inbox" class="ml-auto" :disabled="loading || inspecting || working" @click="refresh(true)"><RefreshCw :class="{'animate-spin':loading || inspecting}" /></Button>
    </div>
    <p class="text-sm text-muted-foreground">Snooze for 24 hours or dismiss a reminder. Restore it from Hidden. Your downloads and files stay unchanged.</p>
    <p v-if="transfers.status === 'offline'" role="status" class="text-sm text-amber-800 dark:text-amber-300">Link reminders paused until qBittorrent can verify active downloads. <button class="underline" @click="transfers.refresh()">Retry</button></p>
    <p v-if="issue || libraryError" role="alert" class="text-sm text-amber-800 dark:text-amber-300">{{ issue }} {{ libraryError }} <RouterLink class="underline" to="/system">System health</RouterLink></p>
    <p v-if="loading || inspecting" role="status" class="flex items-center gap-2 text-sm"><Loader2 class="size-4 animate-spin" /> {{ loading ? 'Reading approvals and downloads…' : 'Checking releases in Shoko…' }}</p>
    <div v-if="shown.length" class="divide-y rounded-xl border bg-card">
      <article v-for="item in shown.slice(0,limit)" :key="item.id" class="flex flex-wrap items-center gap-3 p-3 sm:p-4">
        <div class="min-w-0 flex-1 basis-72 space-y-1">
          <p class="flex items-center gap-1.5 text-xs font-medium text-primary"><component :is="icons[item.kind]" class="size-4" /> {{ labels[item.kind] }}</p>
          <p class="text-sm font-semibold wrap-anywhere">{{ item.title }}</p>
          <p class="text-xs text-muted-foreground wrap-anywhere">{{ item.detail }}</p>
          <p v-if="showHidden" class="text-xs">{{ inbox.marks[item.id] === -1 ? 'Dismissed' : 'Snoozed until ' + new Date(inbox.marks[item.id]! * 1000).toLocaleString() }}</p>
        </div>
        <Button v-if="showHidden" size="sm" variant="outline" :disabled="busy" @click="mark(item,'restore')">Restore</Button>
        <div v-else class="flex flex-wrap items-center gap-1 max-[380px]:[&>*]:text-xs max-[380px]:[&_svg]:hidden">
          <Button v-if="item.match" size="sm" variant="outline" :disabled="busy" @click="selected=item">Review</Button>
          <Button v-if="item.entry" size="sm" variant="outline" as-child>
            <RouterLink :to="{path:'/quality',query:{series:item.entry.series,episode:item.entry.ref.episode,search:'true'}}"><Search /> Find upgrade</RouterLink>
          </Button>
          <Button v-if="item.download" size="sm" variant="outline" @click="link(item.download)"><Link /> Link</Button>
          <Button v-if="item.file" size="sm" variant="outline" as-child><RouterLink :to="{path:'/missing',query:{tab:'unidentified',q:item.file.path}}">Check file<ArrowUpRight /></RouterLink></Button>
          <Button variant="ghost" size="sm" :disabled="busy" @click="mark(item,'snooze')"><AlarmClock /> Snooze</Button>
          <Button variant="ghost" size="sm" :disabled="busy" @click="mark(item,'dismiss')"><X /> Dismiss</Button>
        </div>
      </article>
    </div>
    <div v-else-if="!loading && !inspecting" class="flex items-center justify-center gap-2 rounded-xl border bg-card p-6 text-sm text-muted-foreground">
      <CheckCircle v-if="!issue && !libraryError" class="size-4" />{{ showHidden ? 'No matching hidden reminders.' : issue || libraryError ? 'No reviews from the available sources.' : 'No matching reviews.' }}
    </div>
    <Button v-if="shown.length>limit" size="sm" variant="outline" @click="limit+=30">More reviews ({{ limit }}/{{ shown.length }})</Button>
    <AlertDialog :open="!!selected" @update:open="visible => {if (!visible && !working) selected=undefined}">
      <AlertDialogContent class="max-h-[90dvh] grid-cols-1 overflow-y-auto">
        <AlertDialogTitle>Approve this download?</AlertDialogTitle>
        <AlertDialogDescription class="wrap-anywhere">{{ selected?.title }}<br />{{ selected?.detail }}</AlertDialogDescription>
        <p v-if="selected?.kind==='ambiguous'" class="text-sm text-amber-800 dark:text-amber-300">Check the episode number and pack contents. This release needs manual linking.</p>
        <p class="text-sm">The RSS rule will check for duplicates before submitting the torrent to qBittorrent. The rule’s existing linking settings apply.</p>
        <AlertDialogFooter>
          <AlertDialogCancel :disabled="working">Cancel</AlertDialogCancel>
          <Button :disabled="busy" @click="approve"><Loader2 v-if="working" class="animate-spin" /> Confirm approval</Button>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  </section>
</template>
