<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { validRange, type EpisodeSlot } from '@/lib/season'
import { Button } from '@/components/ui/button'

const props = defineProps<{ slots?: EpisodeSlot[]; initial?: number; label: string; disabled?: boolean }>()
const emit = defineEmits<{ apply: [season: number | undefined, first: number, last: number] }>()
const seasons = computed(() => [...new Set(props.slots?.map((s) => s.season ?? 0))].sort((a, b) => a - b))
const season = ref(props.initial ?? seasons.value[0] ?? 0)
const first = ref(1)
const last = ref(12)
watch(
  season,
  (value) => {
    const values = props.slots?.filter((s) => (s.season ?? 0) === value).map((s) => s.number)
    if (values?.length) {
      first.value = Math.min(...values)
      last.value = Math.min(first.value + 99, Math.max(...values))
    }
  },
  { immediate: true }
)
const valid = computed(
  () => validRange(first.value, last.value) && Number.isInteger(season.value) && season.value >= 0 && season.value <= 99
)
</script>

<template>
  <form class="flex flex-wrap items-end gap-2 text-xs" @submit.prevent="valid && emit('apply', season || undefined, first, last)">
    <label v-if="slots" class="grid min-w-0 grow basis-24 gap-1">
      Numbering
      <select v-model="season" class="filter-select w-full" aria-label="Range season">
        <option v-for="s in seasons" :key="s" :value="s">{{ s ? 'Season ' + s : 'Absolute' }}</option>
      </select>
    </label>
    <label v-else class="grid min-w-0 grow basis-16 gap-1">
      Season
      <input v-model.number="season" type="number" min="0" max="99" inputmode="numeric" aria-label="Range season" required class="filter-select w-full text-base" />
    </label>
    <label class="grid min-w-0 grow basis-14 gap-1">
      From
      <input v-model.number="first" type="number" min="1" max="9999" inputmode="numeric" aria-label="First episode" required class="filter-select w-full text-base" />
    </label>
    <label class="grid min-w-0 grow basis-14 gap-1">
      To
      <input v-model.number="last" type="number" min="1" max="9999" inputmode="numeric" aria-label="Last episode" required class="filter-select w-full text-base" />
    </label>
    <Button type="submit" class="grow" variant="outline" :disabled="disabled || !valid || (slots && !seasons.includes(season))">{{ label }}</Button>
    <p v-if="!valid" class="basis-full text-amber-800 dark:text-amber-300">Choose a range of 1–100 consecutive episodes.</p>
  </form>
</template>
