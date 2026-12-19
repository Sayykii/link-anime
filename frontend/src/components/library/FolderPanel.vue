<script setup lang="ts">
import { computed, ref } from 'vue'
import { toast } from 'vue-sonner'
import { ChevronRight, FolderOpen, Trash2 } from 'lucide-vue-next'
import type { LibraryFolder, UnlinkPreview } from '@/lib/types'
import { useLibraryStore } from '@/stores/library'
import { useApi } from '@/composables/useApi'
import { useSeriesSearch } from '@/composables/useSeriesSearch'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import FileSafetyWarning from '@/components/FileSafetyWarning.vue'
import {
  AlertDialog, AlertDialogAction, AlertDialogCancel, AlertDialogContent, AlertDialogDescription,
  AlertDialogFooter, AlertDialogHeader, AlertDialogTitle,
} from '@/components/ui/alert-dialog'

const props = defineProps<{ folder: LibraryFolder }>()
const emit = defineEmits<{ removed: [] }>()
const api = useApi()
const library = useLibraryStore()
const match = computed(() => library.matches[props.folder.path])
const editing = ref(false)
const query = ref('')
const saving = ref(false)
const { results, searching, failed } = useSeriesSearch(computed(() => editing.value ? query.value.trim() : ''))
const loose = computed(() => 'seasons' in props.folder ? props.folder.looseFiles : props.folder.filenames)

async function setMatch(id: number | null) {
  saving.value = true
  try {
    await api.saveFolderMatch(props.folder.path, id)
    editing.value = false
    toast.success(id === null ? 'Automatic matching restored' : 'Folder match saved')
    await library.fetchMatches()
  } catch (e) {
    toast.error(e instanceof Error ? e.message : 'Couldn’t save the match')
  } finally {
    saving.value = false
  }
}

// Only paths supplied by the local library scan are eligible for removal.
const target = ref('')
const preview = ref<UnlinkPreview>()
const removing = ref(false)
const open = ref(false)
async function confirm(path: string) {
  target.value = path
  preview.value = undefined
  open.value = true
  try {
    const current = await api.unlinkPreview(path)
    if (path === target.value) preview.value = current
  } catch {
    open.value = false
    toast.error('Couldn’t check file safety')
  }
}

async function unlink(force: boolean) {
  if (removing.value || !preview.value) return
  removing.value = true
  try {
    const result = await api.unlink(target.value, force)
    const message = `Removed ${result.linked} · Skipped ${result.skipped} · Failed ${result.failed}`
    if (result.failed || result.skipped) toast.warning(message)
    else toast.success(message)
    open.value = false
    await library.fetchLocal()
    emit('removed')
  } catch (e) {
    toast.error(e instanceof Error ? e.message : 'Unlink failed')
  } finally {
    removing.value = false
  }
}
</script>

<template>
  <div class="min-w-0 space-y-4">
    <div class="flex items-start gap-2">
      <FolderOpen class="size-4 shrink-0 text-primary" />
      <code class="break-all text-xs">{{ folder.path }}</code>
    </div>

    <div v-if="library.shoko === 'ready'" class="space-y-3 rounded-lg bg-muted/50 p-3 text-sm">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <span v-if="library.matching">Checking Shoko…</span>
        <span v-else-if="match?.shokoId" class="min-w-0">
          {{ match.name }} · {{ { files: 'File match', title: 'Title match', manual: 'Manual match' }[match.source] }}
        </span>
        <span v-else>Unmatched</span>
        <Button size="sm" variant="outline" :disabled="library.matching || saving" @click="editing = !editing; query = ''">
          {{ editing ? 'Cancel' : match?.shokoId ? 'Change match' : 'Match in Shoko' }}
        </Button>
      </div>
      <template v-if="editing">
        <p class="text-xs text-muted-foreground">Choosing a series updates this folder’s match in link-anime only.</p>
        <Input v-model="query" aria-label="Find Shoko series" placeholder="Find Shoko series…" />
        <p v-if="searching" role="status">Searching…</p>
        <p v-else-if="failed" role="alert">Couldn’t search Shoko.</p>
        <p v-else-if="query.trim() && !results.length">No series found.</p>
        <div v-if="results.length" class="max-h-52 divide-y overflow-auto">
          <button v-for="series in results" :key="series.IDs.ID" class="block w-full px-2 py-3 text-left hover:bg-muted"
            :disabled="saving" @click="setMatch(series.IDs.ID)">
            {{ series.Name }} <span class="text-xs text-muted-foreground">Shoko #{{ series.IDs.ID }}</span>
          </button>
        </div>
        <div class="flex flex-wrap gap-2">
          <Button v-if="match?.shokoId" size="sm" variant="outline" :disabled="saving" @click="setMatch(0)">Leave unmatched</Button>
          <Button v-if="match?.source === 'manual'" size="sm" variant="outline" :disabled="saving" @click="setMatch(null)">Restore automatic match</Button>
        </div>
      </template>
    </div>

    <div v-if="'seasons' in folder" class="divide-y">
      <details v-for="season in folder.seasons" :key="season.path" class="group py-2">
        <summary class="flex cursor-pointer items-center gap-2 py-1 text-sm font-medium">
          <ChevronRight class="size-4 shrink-0 group-open:rotate-90" />
          <span class="flex-1 wrap-anywhere">{{ season.path.split('/').pop() }}</span>
          <span class="text-xs text-muted-foreground">{{ season.episodes }} episode{{ season.episodes === 1 ? '' : 's' }}</span>
        </summary>
        <ul class="max-h-60 space-y-2 overflow-auto p-2 text-xs">
          <li v-for="name in season.files" :key="name" class="wrap-anywhere">{{ name }}</li>
        </ul>
        <Button size="sm" variant="ghost" class="text-destructive" @click="confirm(season.path)">
          <Trash2 /> Unlink season {{ season.number }}
        </Button>
      </details>
    </div>
    <details v-if="loose.length" open>
      <summary class="cursor-pointer text-sm font-medium">Files ({{ loose.length }})</summary>
      <ul class="max-h-60 space-y-2 overflow-auto py-2 text-xs">
        <li v-for="name in loose" :key="name" class="wrap-anywhere">{{ name }}</li>
      </ul>
    </details>
    <Button variant="outline" class="text-destructive" @click="confirm(folder.path)">
      <Trash2 /> {{ 'seasons' in folder ? 'Unlink entire show' : 'Unlink movie' }}
    </Button>

    <AlertDialog v-model:open="open">
      <AlertDialogContent class="max-h-[90dvh] overflow-auto">
        <AlertDialogHeader>
          <AlertDialogTitle>Unlink from your library?</AlertDialogTitle>
          <AlertDialogDescription as="div" class="space-y-4">
            <code class="block break-all text-xs">{{ target }}</code>
            <FileSafetyWarning v-if="preview" :preview="preview" />
            <p v-else>Checking file safety…</p>
          </AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter class="flex-wrap gap-2">
          <AlertDialogCancel :disabled="removing">Cancel</AlertDialogCancel>
          <Button v-if="preview?.safeFiles?.length && preview.unsafeFiles?.length" variant="outline" :disabled="removing" @click="unlink(false)">Remove safe only</Button>
          <AlertDialogAction v-if="preview?.totalFiles" class="bg-destructive text-white" :disabled="removing" @click.prevent="unlink(!!preview.unsafeFiles?.length)">
            {{ preview.unsafeFiles?.length ? 'Delete all, including last copies' : 'Unlink files' }}
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  </div>
</template>
