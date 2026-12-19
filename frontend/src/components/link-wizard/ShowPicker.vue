<script setup lang="ts">
import { ref, computed, watch } from 'vue'
import type { Show } from '@/lib/types'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Badge } from '@/components/ui/badge'
import { Search, X, Tv, Film, Check, ChevronDown } from 'lucide-vue-next'

const props = defineProps<{
  modelValue: string
  mediaType: 'series' | 'movie'
  shows: Show[]
  existingMovies: string[]
  folderMap: Record<string, { shokoId: number; name: string; posterUrl?: string }>
  placeholder?: string
}>()

const emit = defineEmits<{
  'update:modelValue': [value: string]
}>()

const open = ref(false)
const search = ref('')
const draft = ref(props.modelValue)

// Keep the free-text draft in sync with the bound value while closed.
watch(() => props.modelValue, (value) => {
  if (!open.value) draft.value = value
})

// Reset the draft and filter each time the picker opens.
watch(open, (isOpen) => {
  if (isOpen) {
    draft.value = props.modelValue
    search.value = ''
  }
})

const filteredShows = computed(() => {
  if (!search.value) return props.shows
  const q = search.value.toLowerCase()
  return props.shows.filter(s => s.name.toLowerCase().includes(q))
})

const filteredMovies = computed(() => {
  if (!search.value) return props.existingMovies
  const q = search.value.toLowerCase()
  return props.existingMovies.filter(name => name.toLowerCase().includes(q))
})

function posterFor(name: string): string | null {
  return props.folderMap[name]?.posterUrl ?? null
}

function applyDraft() {
  const value = draft.value.trim()
  if (!value) return
  emit('update:modelValue', value)
  open.value = false
}

function chooseShow(show: Show) {
  emit('update:modelValue', show.name)
  open.value = false
}

function chooseMovie(name: string) {
  emit('update:modelValue', name)
  open.value = false
}

const noun = computed(() => (props.mediaType === 'series' ? 'series' : 'movie'))
</script>

<template>
  <Dialog v-model:open="open">
    <DialogTrigger as-child>
      <button
        :aria-label="'Choose ' + noun + ' folder, ' + (modelValue || placeholder || 'new folder')"
        type="button"
        class="flex w-full min-w-0 items-center justify-between gap-2 rounded-md border border-input bg-transparent px-3 py-1.5 text-left text-sm transition-colors hover:bg-accent/50"
      >
        <span class="truncate" :title="modelValue" :class="modelValue ? '' : 'text-muted-foreground'">
          {{ modelValue || placeholder || `Choose ${noun}` }}
        </span>
        <ChevronDown class="h-4 w-4 shrink-0 text-muted-foreground" />
      </button>
    </DialogTrigger>

    <DialogContent class="max-h-[90dvh] overflow-y-auto sm:max-w-lg">
      <DialogHeader>
        <DialogTitle class="capitalize">Choose {{ noun }}</DialogTitle>
        <DialogDescription>
          Pick an existing title, or type a new name.
        </DialogDescription>
      </DialogHeader>

      <div class="space-y-3">
        <!-- Free-text name -->
        <div class="flex gap-2">
          <Input
            v-model="draft"
            :placeholder="mediaType === 'series' ? 'New series name' : 'New movie name'"
            @keydown.enter="applyDraft"
          />
          <Button type="button" class="shrink-0" :disabled="!draft.trim()" @click="applyDraft">
            Use name
          </Button>
        </div>

        <!-- Filter -->
        <div class="relative">
          <Search class="absolute left-2.5 top-2.5 h-4 w-4 text-muted-foreground" />
          <Input
            v-model="search"
            :placeholder="mediaType === 'series' ? 'Filter series...' : 'Filter movies...'"
            class="h-9 pl-9"
          />
          <button
            v-if="search"
            type="button"
            aria-label="Clear filter"
            class="absolute right-2.5 top-2.5 text-muted-foreground hover:text-foreground"
            @click="search = ''"
          >
            <X class="h-4 w-4" />
          </button>
        </div>

        <!-- Existing series -->
        <div v-if="mediaType === 'series'" class="max-h-72 overflow-y-auto rounded-md border">
          <button
            v-for="show in filteredShows"
            :key="show.name"
            type="button"
            class="flex w-full items-center gap-3 border-b p-2 text-left transition-colors last:border-b-0 hover:bg-accent"
            :class="{ 'bg-accent': modelValue === show.name }"
            @click="chooseShow(show)"
          >
            <div class="h-12 w-8 shrink-0 overflow-hidden rounded bg-muted">
              <img
                v-if="posterFor(show.name)"
                :src="posterFor(show.name)!"
                :alt="show.name"
                class="h-full w-full object-cover"
                loading="lazy"
              />
              <div v-else class="flex h-full w-full items-center justify-center">
                <Tv class="h-3 w-3 text-muted-foreground/40" />
              </div>
            </div>
            <div class="min-w-0 flex-1">
              <span class="block truncate text-sm font-medium">{{ show.name }}</span>
              <div v-if="show.seasons.length" class="mt-1 flex flex-wrap gap-1">
                <Badge
                  v-for="season in show.seasons"
                  :key="season.path"
                  variant="outline"
                  class="px-1.5 py-0 text-[10px]"
                >
                  S{{ season.number }} &middot; {{ season.episodes }}ep
                </Badge>
              </div>
            </div>
            <Check v-if="modelValue === show.name" class="ml-auto h-4 w-4 shrink-0 text-primary" />
          </button>
          <div v-if="!filteredShows.length" class="p-3 text-center text-sm text-muted-foreground">
            No matches
          </div>
        </div>

        <!-- Existing movies -->
        <div v-else class="max-h-72 overflow-y-auto rounded-md border">
          <button
            v-for="name in filteredMovies"
            :key="name"
            type="button"
            class="flex w-full items-center gap-3 border-b p-2 text-left transition-colors last:border-b-0 hover:bg-accent"
            :class="{ 'bg-accent': modelValue === name }"
            @click="chooseMovie(name)"
          >
            <div class="h-12 w-8 shrink-0 overflow-hidden rounded bg-muted">
              <img
                v-if="posterFor(name)"
                :src="posterFor(name)!"
                :alt="name"
                class="h-full w-full object-cover"
                loading="lazy"
              />
              <div v-else class="flex h-full w-full items-center justify-center">
                <Film class="h-3 w-3 text-muted-foreground/40" />
              </div>
            </div>
            <span class="truncate text-sm font-medium">{{ name }}</span>
            <Check v-if="modelValue === name" class="ml-auto h-4 w-4 shrink-0 text-primary" />
          </button>
          <div v-if="!filteredMovies.length" class="p-3 text-center text-sm text-muted-foreground">
            No matches
          </div>
        </div>
      </div>
    </DialogContent>
  </Dialog>
</template>