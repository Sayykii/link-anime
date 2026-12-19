<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { toast } from 'vue-sonner'
import { Loader2 } from 'lucide-vue-next'
import type { SeriesSummary, ShokoEpisode, ShokoReview } from '@/lib/types'
import { useApi } from '@/composables/useApi'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'

const props = defineProps<{ file: ShokoReview }>()
const emit = defineEmits<{ close: []; saved: [] }>()
const api = useApi()
const catalog = ref<SeriesSummary[]>([])
const currentLabels = ref(new Map<number, string>())
const query = ref('')
const series = ref(0)
const episodes = ref<ShokoEpisode[]>([])
const episode = ref(0)
const loading = ref(false)
const busy = ref(false)
const error = ref('')
const confirm = ref<'assign' | 'rescan'>()
const options = computed(() => {
  const q = query.value.toLowerCase().trim()
  return catalog.value.filter(s => !q || [s.title, s.name].some(v => v?.toLowerCase().includes(q)))
})
const title = computed(() => catalog.value.find(s => s.id === series.value)?.name)
const chosen = computed(() => episodes.value.find(e => e.IDs.ID === episode.value))
function label(ep: ShokoEpisode) {
  return 'E' + (ep.AniDB?.EpisodeNumber ?? '?') + ' · ' + (ep.Name || ep.AniDB?.Title || 'Untitled') + ' (#' + ep.IDs.ID + ')'
}

watch(query, () => { series.value = 0 })
watch(series, async id => {
  episode.value = 0
  episodes.value = []
  error.value = ''
  if (!id) { loading.value = false; return }
  loading.value = true
  try {
    const data = await api.shokoSeriesEpisodes(id)
    for (const ep of data) currentLabels.value.set(ep.IDs.ID, label(ep))
    if (series.value === id) episodes.value = data
  } catch {
    if (series.value === id) error.value = 'Could not load episodes for this series.'
  } finally { if (series.value === id) loading.value = false }
})
onMounted(async () => {
  try {
    catalog.value = await api.catalog()
    series.value = props.file.matches[0]?.series ?? catalog.value.find(s => s.name === props.file.expected)?.id ?? 0
  } catch { error.value = 'Could not load the Shoko catalog.' }
})
async function submit() {
  if (!confirm.value || busy.value) return
  busy.value = true
  try {
    await api.correct(props.file, confirm.value, series.value, episode.value)
    toast.success(confirm.value === 'rescan' ? 'Rescan requested. Refresh to see the result.' : 'Episode submitted to Shoko')
    emit('saved')
  } catch (e) {
    error.value = e instanceof Error ? e.message : 'Shoko could not update this file.'
    confirm.value = undefined
  } finally { busy.value = false }
}
</script>

<template>
  <Dialog open @update:open="open => { if (!open && !busy) emit('close') }">
    <DialogContent class="max-h-[90dvh] grid-cols-1 overflow-y-auto sm:max-w-lg">
      <DialogHeader>
        <DialogTitle>Review Shoko match</DialogTitle>
        <DialogDescription>Changes apply to Shoko file #{{ file.id }} in {{ file.locations }} location{{ file.locations === 1 ? '' : 's' }}. Library paths stay in place.</DialogDescription>
      </DialogHeader>
      <code class="min-w-0 wrap-anywhere rounded-md bg-muted p-3 text-xs">{{ file.path }}</code>
      <div class="space-y-1 text-sm">
        <p v-if="!file.matches.length">No current episode match.</p>
        <p v-for="match in file.matches" :key="match.episode" class="wrap-anywhere">Current match · {{ match.name || 'Series #' + match.series }} · {{ currentLabels.get(match.episode) || 'Shoko episode ID ' + match.episode }}</p>
      </div>
      <p v-if="file.duplicates?.length" class="text-sm text-amber-700 dark:text-amber-400">Other files match this episode. Compare the releases before changing this assignment.</p>
      <template v-if="confirm">
        <p class="text-sm text-muted-foreground">This sends a request to Shoko. Local repair undo cannot reverse it.</p>
        <p v-if="confirm === 'rescan'" class="text-sm">Ask Shoko to identify this file again? Automatic matching may change the current assignment.</p>
        <div v-else class="space-y-2 text-sm">
          <p>{{ file.matches.length ? 'Replace the current assignment in Shoko with this episode?' : 'Assign this file to the selected episode in Shoko?' }}</p>
          <strong class="block wrap-anywhere">{{ title }} · {{ chosen && label(chosen) }}</strong>
        </div>
        <div class="flex flex-wrap justify-end gap-2">
          <Button variant="outline" :disabled="busy" @click="confirm = undefined">Back</Button>
          <Button :disabled="busy" @click="submit"><Loader2 v-if="busy" class="animate-spin" /> {{ confirm === 'assign' ? 'Confirm assignment' : 'Confirm rescan' }}</Button>
        </div>
      </template>
      <template v-else>
        <p v-if="file.matches.length > 1" class="text-sm">Use Shoko’s editor for multi-episode assignments.</p>
        <div v-else class="grid min-w-0 gap-3">
          <Input v-model="query" placeholder="Find a series…" aria-label="Filter series" />
          <select v-model="series" class="filter-select min-w-0 max-w-full" aria-label="Shoko series">
            <option :value="0">Choose a series</option>
            <option v-for="s in options" :key="s.id" :value="s.id">{{ s.name }} (#{{ s.id }})</option>
          </select>
          <select v-model="episode" :disabled="loading || !series" class="filter-select min-w-0 max-w-full" aria-label="Shoko episode">
            <option :value="0">{{ loading ? 'Reading episodes…' : 'Choose a regular episode' }}</option>
            <option v-for="ep in episodes" :key="ep.IDs.ID" :value="ep.IDs.ID">{{ label(ep) }}</option>
          </select>
        </div>
        <p v-if="error" role="alert" class="wrap-anywhere text-sm text-destructive">{{ error }}</p>
        <div class="flex flex-wrap justify-end gap-2">
          <Button variant="ghost" @click="emit('close')">Cancel</Button>
          <Button variant="outline" @click="confirm = 'rescan'">Rescan file</Button>
          <Button v-if="file.matches.length <= 1" :disabled="!chosen" @click="confirm = 'assign'">Assign episode</Button>
        </div>
      </template>
    </DialogContent>
  </Dialog>
</template>
