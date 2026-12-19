<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { Check, ChevronDown, Link2Off, Loader2, Search, Star } from 'lucide-vue-next'
import { toast } from 'vue-sonner'
import { useApi } from '@/composables/useApi'
import { useLibraryStore } from '@/stores/library'
import { canUnlink, type QualityEpisode, type Version } from '@/lib/quality'
import { basename } from '@/lib/release'
import { formatSize } from '@/lib/utils'
import { fileLabels } from '@/lib/history'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import type { Guides, SeriesSummary } from '@/lib/types'
import ReleaseSearch from '@/components/discovery/ReleaseSearch.vue'
import ReleaseTable from './ReleaseTable.vue'

const props = defineProps<{ entry: QualityEpisode; search?: boolean; series?: SeriesSummary; guides?: Guides }>()
const emit = defineEmits<{ close: [] }>()
const api = useApi()
const library = useLibraryStore()
const search = ref(!!props.search)
const busy = ref(false)
const error = ref('')
const active = ref(props.entry.best.file.id)
const alternate = ref<number>()
const remove = ref<Version>()
const versions = computed(() => props.entry.versions)
const first = computed(() => versions.value.find(v => v.file.id === active.value) ?? props.entry.best)
const others = computed(() => versions.value.filter(v => v.file.id !== first.value.file.id))
const second = computed(() => others.value.find(v => v.file.id === alternate.value) ?? others.value[0])
const pair = computed(() => second.value ? [first.value, second.value] : [first.value])
const preferred = computed(() => versions.value.find(v => v.file.id === props.entry.ref.keep))
const columns = computed(() => pair.value.map((v, i) => ({
  name: (pair.value.length === 1 ? 'Current' : i ? 'B' : 'A') + (preferred.value === v ? ' · Preferred' : ' · #' + v.file.id),
  release: v.release,
  size: v.file.size ? formatSize(v.file.size) : '',
})))
const removable = computed(() => {
  const keep = preferred.value
  if (!keep || !pair.value.includes(keep) || !canUnlink(keep)) return
  return pair.value.find(v => v !== keep && canUnlink(v))
})
const holder = ref<HTMLElement>()
function scrollToTop() {
  holder.value?.scrollTo({ top: 0 })
}
watch([search, remove], () => { error.value = ''; scrollToTop() })

async function choose(keep: number | null) {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try {
    await api.chooseRelease({ series: props.entry.series, episode: props.entry.ref.episode, files: versions.value.map(v => v.file.id), keep })
    await library.reinspect()
    toast.success(keep == null ? 'Choice cleared' : keep ? 'Preferred release saved. All files retained.' : 'Keeping all releases')
  } catch (e) {
    error.value = e instanceof Error ? e.message : 'Could not save your choice.'
  } finally { busy.value = false }
}
async function unlink() {
  if (!remove.value || !preferred.value || busy.value) return
  busy.value = true
  error.value = ''
  try {
    await api.unlinkRelease(props.entry.series, props.entry.ref.episode, preferred.value.file, remove.value.file)
    toast.success('Library link removed. The download remains. Shoko may still show the release until its next scan.')
    emit('close')
    await Promise.all([library.fetchLocal(), library.reinspect()])
  } catch (e) {
    error.value = e instanceof Error ? e.message : 'Could not verify both hardlinks.'
  } finally { busy.value = false }
}
</script>

<template>
  <Dialog open @update:open="visible => { if (!visible && !busy) emit('close') }">
    <DialogContent class="max-h-[94dvh] grid-cols-1 grid-rows-[auto_minmax(0,1fr)] gap-0 overflow-hidden p-0 sm:max-w-2xl" :show-close-button="!busy">
      <DialogHeader class="min-w-0 border-b p-4 pr-9 text-left sm:px-6 sm:pr-10">
        <DialogTitle class="line-clamp-2 wrap-anywhere">{{ entry.name }}</DialogTitle>
        <DialogDescription class="line-clamp-2 wrap-anywhere">{{ entry.label }}{{ entry.ref.title ? ' · ' + entry.ref.title : '' }}{{ /^S\d+E/.test(entry.label) ? ' · AniDB ' + entry.ref.number : '' }}</DialogDescription>
      </DialogHeader>
      <div ref="holder" class="min-w-0 space-y-4 overflow-y-auto p-4 text-sm sm:px-6">
        <template v-if="remove && preferred">
          <h3 class="font-semibold">Remove one library link?</h3>
          <div class="space-y-3 rounded-lg border p-3 text-xs">
            <p class="space-y-1"><strong class="block text-teal-700 dark:text-teal-300">Keep in Library</strong><span class="block wrap-anywhere">{{ preferred.file.path }}</span></p>
            <p class="space-y-1"><strong class="block text-destructive">Unlink from Library</strong><span class="block wrap-anywhere">{{ remove.file.path }}</span></p>
            <p class="space-y-1"><strong class="block">Keep original download</strong><span class="block wrap-anywhere">{{ remove.file.source }}</span></p>
          </div>
          <p>Both hardlinks and episode matches will be checked again. You can use Link to add this download back later.</p>
          <div class="flex flex-wrap justify-end gap-2">
            <Button variant="outline" :disabled="busy" @click="remove = undefined">Cancel</Button>
            <Button variant="destructive" :disabled="busy" @click="unlink"><Loader2 v-if="busy" class="animate-spin" />Confirm unlink</Button>
          </div>
        </template>
        <ReleaseSearch v-else-if="search" :series="series" v-model:busy="busy" :entry="entry" @step="scrollToTop" @back="search = false" />
        <template v-else>
          <div class="flex flex-wrap items-center justify-between gap-2">
            <h3 class="font-semibold">{{ versions.length === 1 ? 'Release details' : versions.length + ' releases' }}</h3>
            <Button size="sm" :disabled="busy" @click="search = true"><Search /> Find releases</Button>
          </div>
          <div v-if="versions.length > 2" class="grid min-w-0 gap-2 sm:grid-cols-2">
            <select v-model="active" aria-label="Release A" class="filter-select min-w-0 max-w-full" :disabled="busy">
              <option v-for="v in versions" :key="v.file.id" :value="v.file.id">A · #{{ v.file.id }} {{ basename(v.file.path) }}</option>
            </select>
            <select :value="second?.file.id" aria-label="Release B" class="filter-select min-w-0 max-w-full" :disabled="busy" @change="alternate = Number(($event.target as HTMLSelectElement).value)">
              <option v-for="v in others" :key="v.file.id" :value="v.file.id">B · #{{ v.file.id }} {{ basename(v.file.path) }}</option>
            </select>
          </div>
          <div class="space-y-2 text-xs">
            <details v-for="(v,i) in pair" :key="v.file.id" class="group">
              <summary class="flex cursor-pointer items-start gap-2 font-medium">
                <span class="rounded bg-muted px-1.5 py-0.5">{{ i ? 'B' : 'A' }}</span>
                <span class="min-w-0 flex-1 wrap-anywhere">{{ basename(v.file.path) }}</span>
                <ChevronDown class="size-4 shrink-0 text-muted-foreground group-open:rotate-180" />
              </summary>
              <div class="mt-1.5 space-y-1.5 border-l-2 pl-3 wrap-anywhere text-muted-foreground">
                <p>{{ v.file.linkStatus ? fileLabels[v.file.linkStatus] : 'Shoko only' }} · {{ v.file.path }}</p>
                <p v-if="v.file.source">Download · {{ v.file.source }}</p>
                <p v-if="v.release.media.version">Release version {{ v.release.media.version }}</p>
                <p v-if="v.release.media.originalName">Original name · {{ v.release.media.originalName }}</p>
              </div>
            </details>
          </div>
          <ReleaseTable :columns="columns" :profile="entry.profile" :guides="guides" />
          <div v-if="versions.length > 1" class="space-y-3">
            <p class="text-xs text-muted-foreground">Choose a preferred release or keep all versions. Saving a choice leaves every file in place.</p>
            <div class="flex flex-wrap gap-2">
              <Button v-for="(v,i) in pair" :key="v.file.id" size="sm" :variant="preferred === v ? 'secondary' : 'outline'"
                :aria-pressed="preferred === v" :disabled="busy" @click="choose(v.file.id)">
                <Star :class="preferred === v && 'fill-current'" />Prefer {{ i ? 'B' : 'A' }}
              </Button>
              <Button size="sm" :variant="entry.ref.keep === 0 ? 'secondary' : 'outline'" :aria-pressed="entry.ref.keep === 0" :disabled="busy" @click="choose(0)">
                <Check v-if="entry.ref.keep === 0" />{{ versions.length === 2 ? 'Keep both' : 'Keep all' }}
              </Button>
              <Button v-if="entry.ref.keep != null" variant="ghost" size="sm" :disabled="busy" @click="choose(null)">Clear choice</Button>
              <Loader2 v-if="busy" class="size-4 animate-spin self-center" />
            </div>
            <div v-if="preferred" class="space-y-2 border-t pt-3">
              <p class="wrap-anywhere text-xs">Preferred · {{ basename(preferred.file.path) }}</p>
              <Button v-if="removable" size="sm" class="text-destructive" variant="outline" :disabled="busy" @click="remove = removable">
                <Link2Off /> Review unlink for {{ removable === first ? 'A' : 'B' }}
              </Button>
              <p v-else-if="!pair.includes(preferred)" class="text-xs text-muted-foreground">Select your preferred version in A or B to review unlinking another version.</p>
              <p v-else class="text-xs text-muted-foreground">Removing a link requires two verified hardlinks, each assigned to one episode at a single location.</p>
            </div>
          </div>
        </template>
        <p v-if="error" role="alert" class="wrap-anywhere text-destructive">{{ error }}</p>
      </div>
    </DialogContent>
  </Dialog>
</template>
