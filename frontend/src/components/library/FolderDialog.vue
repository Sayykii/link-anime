<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import type { LibraryFolder, ShokoReview } from '@/lib/types'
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
watch(inspecting, active => {
  if (active && !library.inspected && !library.inspecting) library.inspect()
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
      <div v-if="library.shoko === 'ready'" class="flex flex-wrap gap-2">
        <Button size="sm" :variant="inspecting ? 'ghost' : 'secondary'" :aria-pressed="!inspecting" @click="inspecting = false">Manage folder</Button>
        <Button size="sm" :variant="inspecting ? 'secondary' : 'ghost'" :aria-pressed="inspecting" @click="inspecting = true">Inspect files</Button>
      </div>
      <FolderPanel v-if="!inspecting || library.shoko !== 'ready'" :folder="folder" @removed="$emit('close')" />
      <p v-else-if="library.inspectionError" role="alert" class="text-sm">{{ library.inspectionError }} <button class="underline" @click="library.inspect(true)">Retry</button></p>
      <FileBrowser v-else :files="files" :initial-filter="review" @review="chosen = $event" />
      <ShokoCorrection v-if="chosen" :file="chosen" @close="chosen = undefined" @saved="saved" />
    </DialogContent>
  </Dialog>
</template>
