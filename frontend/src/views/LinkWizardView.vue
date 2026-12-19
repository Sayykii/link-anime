<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Bookmark, Loader2, RotateCw, Trash2 } from 'lucide-vue-next'
import { toast } from 'vue-sonner'
import { useApi } from '@/composables/useApi'
import { useWebSocket } from '@/composables/useWebSocket'
import { useLibraryStore } from '@/stores/library'
import { needsLink } from '@/lib/downloads'
import { mappingFor, requestFor, suggestDestination, type BatchRow } from '@/lib/batch'
import type { DownloadItem, LinkBatch, LinkProgress, ReleaseMapping } from '@/lib/types'
import { Button } from '@/components/ui/button'
import { Progress } from '@/components/ui/progress'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle, DialogTrigger } from '@/components/ui/dialog'
import SourceStep from '@/components/link-wizard/SourceStep.vue'
import ReviewStep from '@/components/link-wizard/ReviewStep.vue'
import DoneStep from '@/components/link-wizard/DoneStep.vue'

const api = useApi()
const library = useLibraryStore()
const route = useRoute()
const router = useRouter()
const step = ref<'source' | 'review' | 'linking' | 'done'>('source')
const loading = ref(true)
const loadError = ref('')
const downloads = ref<DownloadItem[]>([])
const filter = ref('')
const showLinked = ref(false)
const selected = ref(new Set<string>())
const rows = ref<BatchRow[]>([])
const saved = ref<ReleaseMapping[]>([])
const folderMap = ref<Awaited<ReturnType<typeof api.shokoFolderMap>>>({})
const movies = computed(() => library.movies.map(m => m.name))
const progress = ref<LinkProgress>()
const revision = ref('')
const completed = ref<LinkBatch>()
const failure = ref('')
const forgetting = ref(false)

watch(step, () => document.querySelector('main')?.scrollTo({ top: 0 }), { flush: 'post' })
const { on } = useWebSocket()
on('link:progress', data => {
  const update = data as LinkProgress
  if (step.value === 'linking' && update.revision === revision.value) progress.value = update
})

const visible = computed(() => {
  const tokens = filter.value.toLowerCase().split(/[.\s_-]+/).filter(Boolean)
  return downloads.value.filter(d => d.videoCount && (showLinked.value || needsLink(d))
    && tokens.every(t => d.name.toLowerCase().includes(t)))
})

async function load() {
  loading.value = true
  loadError.value = ''
  try {
    const [items, mappings] = await Promise.all([
      api.getDownloads(),
      api.mappings().catch(() => {
        toast.warning('Saved destinations unavailable. Check your choices before linking.')
        return []
      }),
      library.fetchLocal(),
    ])
    downloads.value = items
    saved.value = mappings
    if (library.localError) toast.warning('Some folders could not be loaded. Check each destination.')
    const requested = route.query.source ? [String(route.query.source)] : library.pendingSources
    library.pendingSources = []
    if (requested.length) {
      const names = new Set(requested)
      const matches = items.filter(d => d.videoCount && names.has(d.name))
      selected.value = new Set(matches.map(item => item.path))
      showLinked.value = matches.some(item => !needsLink(item))
      if (matches.length === names.size) review(matches)
      else toast.warning('Some downloads are no longer available. Review your selection.')
      if (route.query.source) router.replace('/link')
    }
  } catch (e) {
    loadError.value = e instanceof Error ? e.message : 'Couldn’t load the download directory.'
  } finally {
    loading.value = false
  }
}

onMounted(() => {
  load()
  // Poster metadata can arrive later. It must never replace a manual edit.
  api.shokoFolderMap().then(map => { folderMap.value = map }).catch(() => {})
})

function toggle(item: DownloadItem) {
  if (selected.value.has(item.path)) selected.value.delete(item.path)
  else selected.value.add(item.path)
}

function suggest(source: DownloadItem) {
  return suggestDestination(source, library.shows, movies.value, saved.value)
}

function review(items = downloads.value.filter(d => selected.value.has(d.path))) {
  if (!items.length) return
  const existing = new Map(rows.value.map(row => [row.source.path, row]))
  rows.value = items.map(item => existing.get(item.path) ?? suggest(item))
  selected.value = new Set(items.map(item => item.path))
  failure.value = ''
  step.value = 'review'
}

function returnToSources() {
  selected.value = new Set(rows.value.map(row => row.source.path))
  step.value = 'source'
}

async function forget(mapping: ReleaseMapping) {
  forgetting.value = true
  try {
    await api.forgetMapping(mapping)
    saved.value = saved.value.filter(m => m !== mapping)
    rows.value = rows.value.map(row => row.match === 'Saved' && mappingFor(row.source, [mapping]) ? suggest(row.source) : row)
    toast.success('Saved destination removed')
  } catch (e) {
    toast.error(e instanceof Error ? e.message : 'Couldn’t remove the saved destination')
  } finally {
    forgetting.value = false
  }
}

async function link(reviewed: LinkBatch) {
  if (step.value !== 'review') return
  revision.value = reviewed.revision
  progress.value = undefined
  step.value = 'linking'
  try {
    completed.value = await api.executeBatch(rows.value.map(requestFor), reviewed.revision)
    step.value = 'done'
    if (rows.value.some(row => row.remember)) saved.value = await api.mappings().catch(() => saved.value)
  } catch (e) {
    failure.value = e instanceof Error ? e.message.charAt(0).toUpperCase() + e.message.slice(1) : 'Linking was interrupted. Check History and review the files again.'
    step.value = 'review'
  } finally {
    library.expire()
  }
}

function retry(indices: number[]) {
  rows.value = rows.value.filter((_, i) => indices.includes(i))
  failure.value = ''
  step.value = 'review'
}

function reset() {
  rows.value = []
  completed.value = undefined
  selected.value.clear()
  filter.value = ''
  showLinked.value = false
  step.value = 'source'
  load()
}
</script>

<template>
  <div class="mx-auto max-w-6xl space-y-5">
    <header class="flex flex-wrap items-center justify-between gap-3">
      <h1 class="text-3xl">Link Wizard</h1>
      <Dialog v-if="saved.length && step !== 'linking'">
        <DialogTrigger as-child>
          <Button size="sm" variant="outline"><Bookmark /> Saved destinations ({{ saved.length }})</Button>
        </DialogTrigger>
        <DialogContent class="max-h-[90dvh] overflow-y-auto sm:max-w-xl">
          <DialogHeader>
            <DialogTitle>Saved destinations</DialogTitle>
            <DialogDescription>To update a choice, change the destination during review and check Remember. Forgetting it keeps existing files in place.</DialogDescription>
          </DialogHeader>
          <div class="divide-y">
            <div v-for="m in saved" :key="m.title + '/' + m.sourceKind + '/' + m.sourceSeason" class="flex items-center gap-2 py-3 text-sm">
              <div class="min-w-0 flex-1 wrap-anywhere">
                <p>{{ m.title }} · {{ m.sourceKind }}{{ m.sourceSeason >= 0 ? ' · S' + m.sourceSeason : '' }}</p>
                <p class="text-muted-foreground">{{ m.type === 'movie' ? 'Movies' : 'Shows' }} / {{ m.name }}<span v-if="m.type === 'series'"> / {{ m.sourceKind === 'pack' ? 'Season pack' : 'Season ' + m.season }}</span></p>
              </div>
              <Button variant="ghost" size="sm" :disabled="forgetting" @click="forget(m)"><Trash2 /> Forget</Button>
            </div>
          </div>
        </DialogContent>
      </Dialog>
    </header>

    <div v-if="loadError" role="alert" class="space-y-3">
      <p>{{ loadError }}</p><Button variant="outline" @click="load"><RotateCw /> Retry</Button>
    </div>
    <SourceStep v-else-if="step === 'source'" :downloads="downloads" :loading="loading"
      v-model:source-filter="filter" v-model:show-linked="showLinked"
      :filtered-sources="visible" :selected-sources="selected"
      @toggle-source="toggle" @select-source="review([$event])" @start-linking="review()" />

    <template v-else-if="step === 'review'">
      <p v-if="failure" role="alert" class="rounded-md border border-destructive/50 p-3 text-sm text-destructive">{{ failure }}</p>
      <ReviewStep v-model="rows" :shows="library.shows" :movies="movies" :folder-map="folderMap"
        @back="returnToSources" @confirm="link" @edited="failure = ''" />
    </template>

    <section v-else-if="step === 'linking'" class="space-y-4 rounded-xl border bg-card p-6" role="status">
      <h2 class="flex items-center gap-2 text-lg font-semibold"><Loader2 class="size-5 animate-spin text-primary" /> Linking files…</h2>
      <Progress :model-value="progress ? 100 * progress.current / progress.total : 0" />
      <p v-if="progress" class="wrap-anywhere text-sm">{{ progress.current }} of {{ progress.total }} · {{ progress.file }}</p>
    </section>
    <DoneStep v-else-if="completed" :rows="rows" :batch="completed" @retry="retry" @reset="reset" />
  </div>
</template>
