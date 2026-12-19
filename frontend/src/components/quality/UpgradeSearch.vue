<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { ArrowLeft, CheckCircle, Download, Loader2, Search } from 'lucide-vue-next'
import { useTransfers } from '@/stores/transfers'
import { useApi } from '@/composables/useApi'
import { basename, detectTitle } from '@/lib/release'
import type { QualityEpisode } from '@/lib/quality'
import type { NyaaResult } from '@/lib/types'
import { formatSize } from '@/lib/utils'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import ReleaseLine from './ReleaseLine.vue'
import ReleaseTable from './ReleaseTable.vue'

const props = defineProps<{ entry: QualityEpisode }>()
const emit = defineEmits<{ step: []; back: [] }>()
const busy = defineModel<boolean>('busy', { required: true })
const api = useApi()
const transfers = useTransfers()
const query = ref(props.entry.query)
const results = ref<NyaaResult[]>([])
const loading = ref(false)
const error = ref('')
const searched = ref('')
const candidate = ref<NyaaResult>()
const sent = ref('')
const limit = ref(15)
watch([candidate, sent], () => emit('step'))
const current = computed(() => props.entry.best)
const columns = computed(() => !candidate.value ? [] : [
  { name: 'Current', release: current.value.release, size: current.value.file.size ? formatSize(current.value.file.size) : '' },
  { name: 'Nyaa result', release: detectTitle(candidate.value.title), size: candidate.value.size },
])
function queued(result: NyaaResult) {
  return transfers.status === 'ready' && transfers.torrents.some(t => result.infoHash ? t.hash.toLowerCase() === result.infoHash.toLowerCase() : t.name === result.title)
}
async function search() {
  if (!query.value.trim() || loading.value) return
  const term = query.value.trim()
  loading.value = true
  results.value = []
  error.value = searched.value = ''
  limit.value = 15
  try {
    results.value = await api.searchNyaa(term)
    searched.value = term
  } catch (e) {
    error.value = e instanceof Error ? e.message : 'Nyaa search failed.'
  } finally { loading.value = false }
}
async function download() {
  const result = candidate.value
  if (!result || busy.value || sent.value || queued(result) || transfers.status !== 'ready') return
  error.value = ''
  busy.value = true
  try {
    await api.addQbitTorrent(result.magnet, undefined, result.infoHash, result.title)
    sent.value = result.title
    await transfers.refresh()
  } catch (e) {
    error.value = e instanceof Error ? e.message : 'Could not add this download.'
  } finally { busy.value = false }
}
onMounted(search)
</script>

<template>
  <div class="min-w-0 space-y-4 text-sm">
    <button v-if="!candidate || sent" :disabled="busy" class="inline-flex items-center gap-1 text-primary hover:underline" @click="emit('back')">
      <ArrowLeft class="size-4" /> Back to releases
    </button>
    <div v-if="sent" role="status" class="space-y-3 rounded-xl border p-4">
      <p class="flex items-center gap-2 font-semibold text-teal-700 dark:text-teal-300"><CheckCircle class="size-5" /> Submitted to qBittorrent</p>
      <p class="wrap-anywhere">{{ sent }}</p>
      <p class="text-muted-foreground">Your current release is untouched. Once the transfer finishes, review the new file in Link.</p>
      <Button variant="outline" as-child><RouterLink to="/downloads?tab=torrents">View downloads</RouterLink></Button>
    </div>
    <template v-else-if="candidate">
      <button class="inline-flex items-center gap-1 font-medium text-primary hover:underline" :disabled="busy" @click="candidate = undefined; error = ''"><ArrowLeft class="size-4" /> Back to search results</button>
      <div class="space-y-2 wrap-anywhere">
        <p class="text-xs text-muted-foreground">Current · {{ basename(current.file.path) }}</p>
        <p class="font-medium">{{ candidate.title }}</p>
        <p class="text-xs text-muted-foreground">{{ candidate.seeders }} seeders · {{ candidate.leechers }} leechers</p>
      </div>
      <ReleaseTable :columns="columns" :profile="entry.profile" />
      <p class="text-sm">Verify the episode and check for batch releases. Confirming adds the entire torrent to qBittorrent. Your existing files and links stay in place.</p>
      <p v-if="transfers.status !== 'ready'" class="text-amber-800 dark:text-amber-300">qBittorrent is unavailable. <button class="underline" @click="transfers.refresh()">Retry</button></p>
      <Button class="w-full" :disabled="busy || queued(candidate) || !candidate.magnet || transfers.status !== 'ready'" @click="download">
        <Loader2 v-if="busy" class="animate-spin" /><Download v-else />{{ queued(candidate) ? 'Already in qBittorrent' : 'Confirm download' }}
      </Button>
    </template>
    <template v-else>
      <form class="flex gap-2" @submit.prevent="search">
        <Input v-model="query" aria-label="Nyaa search query" class="min-w-0 flex-1" :disabled="loading" />
        <Button type="submit" :disabled="loading || !query.trim()" aria-label="Search Nyaa"><Search /><span class="hidden sm:inline">Search</span></Button>
      </form>
      <p v-if="loading" role="status" class="flex gap-2 py-4"><Loader2 class="size-4 animate-spin" /> Searching Nyaa…</p>
      <p v-else-if="searched && !results.length" class="py-2 text-muted-foreground">No results. Try editing the title or episode number.</p>
      <template v-else-if="results.length">
        <p class="wrap-anywhere text-xs text-muted-foreground">{{ results.length }} results for “{{ searched }}” · * Inferred from the release title</p>
        <div class="divide-y border-y">
          <div v-for="(result, i) of results.slice(0, limit)" :key="i" class="flex flex-wrap items-center gap-2 py-3">
            <div class="min-w-0 flex-1 basis-60 space-y-1.5">
              <p class="wrap-anywhere font-medium">{{ result.title }}</p>
              <ReleaseLine :release="detectTitle(result.title)" />
              <p class="text-xs text-muted-foreground">{{ result.size }} · {{ result.seeders }} seeders</p>
            </div>
            <Button size="sm" variant="outline" :disabled="queued(result) || !result.magnet" @click="candidate = result">{{ queued(result) ? 'In qBittorrent' : 'Compare' }}</Button>
          </div>
        </div>
        <Button v-if="results.length > limit" size="sm" variant="outline" @click="limit += 15">More results</Button>
      </template>
    </template>
    <p v-if="error" role="alert" class="wrap-anywhere text-destructive">{{ error }}</p>
  </div>
</template>
