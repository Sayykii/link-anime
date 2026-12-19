<script setup lang="ts">
import { computed, ref } from 'vue'
import { toast } from 'vue-sonner'
import { ChevronRight, Loader2 } from 'lucide-vue-next'
import { useApi } from '@/composables/useApi'
import { useSeriesSearch } from '@/composables/useSeriesSearch'
import { useLibraryStore } from '@/stores/library'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'

const props = defineProps<{ path: string; parent?: string; movie?: boolean }>()
const api = useApi()
const library = useLibraryStore()
const direct = computed(() => library.matches[props.path])
const match = computed(() => direct.value ?? (props.parent ? library.matches[props.parent] : undefined))
const source = computed(() => {
  if (!direct.value && match.value) return 'From show folder'
  if (match.value) return { files: 'From files', title: 'From title', manual: 'Manual' }[match.value.source]
  return ''
})
const editing = ref(false)
const query = ref('')
const saving = ref(false)
const choice = ref<{ id: number | null; label: string }>()
const { results, searching, failed } = useSeriesSearch(computed(() => editing.value ? query.value.trim() : ''))
function close() {
  editing.value = false
  query.value = ''
  choice.value = undefined
}
async function save() {
  if (saving.value || !choice.value) return
  saving.value = true
  try {
    await api.saveFolderMatch(props.path, choice.value.id)
    close()
    toast.success('Match updated in link-anime')
    if (library.inspected) await library.updateFiles()
    else await library.fetchMatches()
  } catch (e) {
    toast.error(e instanceof Error ? e.message : 'Couldn’t save the match')
  } finally { saving.value = false }
}
</script>

<template>
  <div class="space-y-3 rounded-lg bg-muted/50 p-3 text-sm">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <div class="min-w-0 flex-1 basis-36 wrap-anywhere">
        <p v-if="library.matching">Checking Shoko…</p>
        <template v-else>
          <RouterLink v-if="match?.shokoId" :to="'/library/series/' + match.shokoId" class="font-medium text-primary hover:underline">{{ match.name }}</RouterLink>
          <span v-else>Unmatched</span>
          <p v-if="source" class="text-xs text-muted-foreground">{{ source }}</p>
        </template>
      </div>
      <Button size="sm" variant="outline" :disabled="library.matching || saving" @click="editing ? close() : editing = true">
        {{ editing ? 'Cancel' : parent ? 'Match season' : match?.shokoId ? 'Change match' : 'Match in Shoko' }}
      </Button>
    </div>
    <template v-if="editing">
      <p class="text-xs text-muted-foreground">{{ parent ? 'This choice applies to this season only.' : movie ? 'This choice applies to this movie folder.' : 'Seasons with their own saved matches keep them.' }} Files and Shoko assignments stay unchanged.</p>
      <div v-if="choice" class="space-y-3">
        <code class="block wrap-anywhere text-xs">{{ path }}</code>
        <p class="flex flex-wrap items-center gap-1 wrap-anywhere">
          {{ match?.name || 'Unmatched' }} <ChevronRight class="size-4" /> <strong>{{ choice.label }}</strong>
        </p>
        <div class="flex flex-wrap gap-2">
          <Button size="sm" variant="outline" :disabled="saving" @click="choice = undefined">Back</Button>
          <Button size="sm" :disabled="saving" @click="save"><Loader2 v-if="saving" class="animate-spin" /> Confirm match</Button>
        </div>
      </div>
      <template v-else>
        <Input v-model="query" aria-label="Find Shoko series" placeholder="Find Shoko series…" />
        <p v-if="searching" role="status">Searching…</p>
        <p v-else-if="failed" role="alert">Couldn’t search Shoko.</p>
        <p v-else-if="query.trim() && !results.length">No series found.</p>
        <div v-if="results.length" class="max-h-52 divide-y overflow-auto">
          <button v-for="series in results" :key="series.IDs.ID" class="block w-full wrap-anywhere px-2 py-3 text-left hover:bg-muted"
            @click="choice = { id: series.IDs.ID, label: series.Name + ' (#' + series.IDs.ID + ')' }">
            {{ series.Name }} <span class="text-xs text-muted-foreground">Shoko #{{ series.IDs.ID }}</span>
          </button>
        </div>
        <div class="flex flex-wrap gap-2">
          <Button v-if="match?.shokoId" size="sm" variant="outline" @click="choice = { id: 0, label: 'Unmatched' }">Leave unmatched</Button>
          <Button v-if="direct?.source === 'manual'" size="sm" variant="outline" @click="choice = { id: null, label: 'Automatic matching' }">Restore automatic match</Button>
        </div>
      </template>
    </template>
  </div>
</template>
