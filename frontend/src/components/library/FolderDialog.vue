<script setup lang="ts">
import { computed, ref, shallowRef, watch } from 'vue'
import type { LibraryFolder, ShokoReview } from '@/lib/types'
import { useApi } from '@/composables/useApi'
import { useLibraryStore } from '@/stores/library'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Button } from '@/components/ui/button'
import ShokoCorrection from '@/components/ShokoCorrection.vue'
import FileBrowser from './FileBrowser.vue'
import FolderPanel from './FolderPanel.vue'

const props = defineProps<{ folder: LibraryFolder; review?: string }>()
defineEmits<{ close: [] }>()
const library = useLibraryStore()
const files = computed(() => library.index.filesByFolder.get(props.folder.path) ?? [])
const inspecting = ref(!!props.review)
const chosen = ref<ShokoReview>()
const detail = shallowRef<LibraryFolder>()
const stale = ref(false)
const failed = ref(false)
const unavailable = computed(() => stale.value || library.unavailable.includes('seasons' in props.folder ? 'shows' : 'movies'))
const api = useApi()
let revision = 0

async function loadFolder() {
  const request = ++revision
  failed.value = false
  try {
    const result = await api.folder(props.folder)
    if (request !== revision) return
    detail.value = result.data
    stale.value = !!result.stale.length
  } catch {
    if (request === revision) failed.value = true
  }
}
watch(() => props.folder, () => {
  detail.value = undefined
  loadFolder()
}, { immediate: true })
watch([inspecting, () => library.inspected, () => library.shoko, () => library.loading, () => library.readingCatalog, unavailable], ([active, inspected, service, loading, reading, offline]) => {
  if (offline || service !== 'ready') chosen.value = undefined
  if (active && !offline && service === 'ready' && !loading && !reading && !inspected && !library.inspecting) library.inspect()
}, { immediate: true })
async function saved() {
  chosen.value = undefined
  await library.updateFiles(true)
}
</script>

<template>
  <Dialog open @update:open="value => { if (!value) $emit('close') }">
    <DialogContent class="max-h-[90dvh] grid-cols-1 overflow-y-auto p-4 sm:max-w-xl sm:p-6">
      <DialogHeader class="text-left">
        <DialogTitle class="wrap-anywhere pr-6">{{ folder.name }}</DialogTitle>
        <DialogDescription>Local files and Shoko matches</DialogDescription>
      </DialogHeader>
      <div v-if="library.shoko === 'ready' && !unavailable" class="flex flex-wrap gap-2">
        <Button size="sm" :variant="inspecting ? 'ghost' : 'secondary'" :aria-pressed="!inspecting" @click="inspecting = false">Manage folder</Button>
        <Button size="sm" :variant="inspecting ? 'secondary' : 'ghost'" :aria-pressed="inspecting" @click="inspecting = true">Inspect files</Button>
      </div>
      <template v-if="!inspecting || library.shoko !== 'ready' || unavailable">
        <p v-if="failed" role="alert" class="text-sm">Couldn’t read the folder. <button class="underline" @click="loadFolder">Retry</button></p>
        <p v-else-if="!detail" role="status" class="text-sm text-muted-foreground">Reading folder…</p>
        <template v-else>
          <p v-if="unavailable" role="alert" class="text-sm text-amber-700 dark:text-amber-400">Storage unavailable. Saved filenames are read-only.</p>
          <FolderPanel :folder="detail" :readonly="unavailable" @removed="$emit('close')" />
        </template>
      </template>
      <p v-else-if="library.inspectionError" role="alert" class="text-sm">{{ library.inspectionError }} <button class="underline" @click="library.inspect(true)">Retry</button></p>
      <FileBrowser v-else :files="files" :initial-filter="review" @review="chosen = $event" />
      <ShokoCorrection v-if="chosen && !library.inspectionError && !unavailable" :file="chosen" @close="chosen = undefined" @saved="saved" />
    </DialogContent>
  </Dialog>
</template>
