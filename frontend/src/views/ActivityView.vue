<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { useDebounceFn, useIntervalFn } from '@vueuse/core'
import { ArrowUpRight, Check, CircleAlert, DatabaseBackup, Download, History, Inbox, Link, Loader2, RefreshCw, Rss, Tv } from 'lucide-vue-next'
import { toast } from 'vue-sonner'
import { useApi } from '@/composables/useApi'
import { useWebSocket } from '@/composables/useWebSocket'
import { Button } from '@/components/ui/button'
import type { Activity } from '@/lib/types'
import ReviewInbox from '@/components/discovery/ReviewInbox.vue'
import ShokoReview from '@/components/ShokoReview.vue'

const api = useApi()
const route = useRoute()
const inbox = computed(() => route.query.tab === 'inbox')
const review = computed(() => route.query.tab === 'shoko')
const attention = ref(route.query.attention === 'true')
const kind = ref('')
const events = ref<Activity[]>([])
const loading = ref(false)
const failed = ref(false)
const more = ref(false)
const icons = { downloads: Download, rss: Rss, link: Link, shoko: Tv, recovery: DatabaseBackup }
const labels: Record<string, string> = { downloads: 'Downloads', rss: 'RSS', link: 'Library', shoko: 'Shoko', recovery: 'Backups' }
let request = 0

async function load(append = false) {
  if (review.value || inbox.value) return
  const current = ++request
  loading.value = true
  try {
    const data = await api.activity(attention.value, kind.value, append ? events.value[events.value.length - 1]?.id : 0)
    if (current !== request) return
    failed.value = false
    events.value = append ? [...events.value, ...data] : data
    more.value = data.length === 50
  } catch {
    if (current === request) failed.value = true
  } finally { if (current === request) loading.value = false }
}
const acting = ref(false)
function retryLabel(item: Activity) {
  if (!item.attention) return ''
  if (item.kind === 'shoko' && item.ref === 'queue') return 'Retry import'
  if (item.matchId && item.matchStatus?.endsWith('failed')) {
    return item.matchStatus === 'link_failed' ? 'Retry link' : 'Retry download'
  }
  return ''
}
async function retry(item: Activity) {
  acting.value = true
  try {
    if (item.matchId && item.matchStatus) await api.actOnMatch({ id: item.matchId, status: item.matchStatus }, 'retry')
    else if (item.kind === 'shoko' && item.ref === 'queue') await api.importFiles()
    await load()
  } catch (e) { toast.error(e instanceof Error ? e.message : 'Retry failed') }
  finally { acting.value = false }
}
async function dismiss(id: number) {
  try {
    await api.dismiss(id)
    await load()
  } catch { toast.error('Couldn’t dismiss this alert') }
}
watch([review, inbox, attention, kind], () => { events.value = []; load() }, { immediate: true })
const refresh = useDebounceFn(() => { if (!loading.value && events.value.length <= 50) load() }, 600)
const socket = useWebSocket()
for (const event of ['resync', 'rss_match', 'download_complete', 'link:complete', 'shoko_import', 'shoko_verified']) socket.on(event, refresh)
useIntervalFn(() => { if (!document.hidden && !review.value && !inbox.value) refresh() }, 30000)
</script>

<template>
  <div class="mx-auto max-w-6xl space-y-5">
    <header class="flex flex-wrap items-center justify-between gap-3">
      <h1 class="text-3xl">Activity</h1>
      <div class="flex flex-wrap items-center gap-1 max-[380px]:[&>a]:text-xs max-[380px]:[&_svg]:hidden">
        <Button size="sm" :variant="inbox ? 'secondary' : 'ghost'" as-child><RouterLink to="/activity?tab=inbox"><Inbox /> Inbox</RouterLink></Button>
        <Button size="sm" :variant="review || inbox ? 'ghost' : 'secondary'" as-child><RouterLink to="/activity"><History /> Timeline</RouterLink></Button>
        <Button size="sm" :variant="review ? 'secondary' : 'ghost'" as-child><RouterLink to="/activity?tab=shoko"><Tv /> Shoko review</RouterLink></Button>
      </div>
    </header>
    <ReviewInbox v-if="inbox" />
    <ShokoReview v-else-if="review" />
    <template v-else>
      <div class="flex flex-wrap items-center gap-3 text-sm">
        <select v-model="kind" aria-label="Filter activity" class="filter-select">
          <option value="">All activity</option>
          <option v-for="(label, name) in labels" :key="name" :value="name">{{ label }}</option>
        </select>
        <label class="flex items-center gap-2"><input v-model="attention" type="checkbox" class="size-4 accent-primary" /> Needs attention</label>
        <Button class="ml-auto" size="sm" variant="outline" :disabled="loading" @click="load()"><RefreshCw :class="{ 'animate-spin': loading }" /> Refresh</Button>
      </div>
      <p v-if="failed" role="alert" class="text-sm text-destructive">Couldn’t load activity. Refresh to try again.</p>
      <Loader2 v-if="loading && !events.length" class="mx-auto animate-spin" aria-label="Loading activity" />
      <p v-else-if="!failed && !events.length" class="rounded-xl border bg-card px-4 py-12 text-center text-sm text-muted-foreground">
        {{ attention ? 'Nothing needs your attention.' : 'New download, RSS, linking and Shoko events will appear here.' }}
      </p>
      <div v-else-if="events.length" class="divide-y rounded-xl border bg-card">
        <article v-for="item in events" :key="item.id" class="flex flex-wrap items-center gap-3 p-4">
          <div class="flex min-w-0 flex-1 basis-72 gap-3">
            <CircleAlert v-if="item.attention" class="mt-1 size-5 shrink-0 text-amber-600 dark:text-amber-400" aria-label="Needs attention" />
            <component v-else :is="icons[item.kind as keyof typeof icons] || History" class="mt-1 size-5 shrink-0 text-muted-foreground" />
            <div class="min-w-0 space-y-1">
              <p class="text-xs text-muted-foreground">{{ labels[item.kind] }} · <time>{{ new Date(item.created).toLocaleString() }}</time></p>
              <p class="wrap-anywhere text-sm font-medium">{{ item.title }}</p>
              <p v-if="item.detail" class="wrap-anywhere text-sm text-muted-foreground">{{ item.detail }}</p>
            </div>
          </div>
          <div class="ml-auto flex flex-wrap items-center justify-end gap-2">
            <Button v-if="retryLabel(item)" size="sm" :disabled="acting" @click="retry(item)">{{ retryLabel(item) }}</Button>
            <Button v-if="item.attention" size="sm" variant="ghost" @click="dismiss(item.id)"><Check /> Dismiss alert</Button>
            <Button size="sm" variant="outline" as-child><RouterLink :to="item.target">{{ item.attention ? 'Review' : 'Open' }} <ArrowUpRight /></RouterLink></Button>
          </div>
        </article>
      </div>
      <Button v-if="more" variant="outline" :disabled="loading" @click="load(true)">Load older events</Button>
    </template>
  </div>
</template>
