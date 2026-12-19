<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { Loader2, Search } from 'lucide-vue-next'
import { useLibraryStore } from '@/stores/library'
import { problem, unidentified } from '@/lib/collection'
import type { ShokoReview } from '@/lib/types'
import { Input } from '@/components/ui/input'
import { Button } from '@/components/ui/button'
import LibraryFile from './LibraryFile.vue'

const props = defineProps<{ files: ShokoReview[]; initialFilter?: string }>()
defineEmits<{ review: [file: ShokoReview] }>()
const library = useLibraryStore()
const term = ref('')
const limit = ref(30)
const filters = [
  { id: 'all', label: 'All files', match: () => true },
  { id: 'issues', label: 'Needs review', match: problem },
  { id: 'unidentified', label: 'Unidentified', match: unidentified },
]
const filter = ref(filters.find(f => f.id === props.initialFilter) ?? filters[0]!)
const list = computed(() => {
  const q = term.value.toLowerCase().trim()
  return props.files.filter(f => filter.value.match(f) && (!q || [f.path, f.source].some(path => path?.toLowerCase().includes(q))))
})
watch([term, filter], () => { limit.value = 30 })
</script>

<template>
  <div v-if="library.inspecting && !library.inspected" role="status" class="flex items-center gap-2 py-4 text-sm">
    <Loader2 class="size-4 animate-spin" /> Checking local files…
  </div>
  <section v-else class="min-w-0 rounded-xl border bg-card px-4 sm:px-5">
    <div class="flex flex-wrap items-center justify-between gap-2 border-b py-3">
      <div class="flex flex-wrap gap-1">
        <Button v-for="item in filters" :key="item.id" :variant="filter.id === item.id ? 'secondary' : 'ghost'" size="sm"
          :aria-pressed="filter.id === item.id" @click="filter = item">{{ item.label }} {{ files.filter(item.match).length }}</Button>
      </div>
      <div class="relative w-full sm:max-w-xs">
        <Search class="absolute top-2.5 left-3 size-4 text-muted-foreground" />
        <Input v-model="term" aria-label="Search files" placeholder="Search paths…" class="pl-9" />
      </div>
    </div>
    <div class="divide-y">
      <LibraryFile v-for="file in list.slice(0, limit)" :key="file.path" :file="file" show-matches @review="$emit('review', $event)" />
    </div>
    <p v-if="!list.length" class="py-8 text-center text-sm text-muted-foreground">{{ files.length ? 'No matching files.' : 'No library files could be linked to this title.' }}</p>
    <Button v-if="list.length > limit" size="sm" class="mb-4" variant="outline" @click="limit += 30">Show more files</Button>
  </section>
</template>
