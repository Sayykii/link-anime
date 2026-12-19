<script setup lang="ts">
import { computed } from 'vue'
import type { Release, Property } from '@/lib/release'

const props = defineProps<{ release: Release }>()
const values = computed(() => {
  const r = props.release
  const pairs: [Property, string | undefined][] = [
    ['resolution', r.lines ? r.lines + 'p' : undefined], ['codec', r.codec],
    ['depth', r.depth ? r.depth + '-bit' : undefined], ['source', r.source], ['group', r.group],
    ['audio', r.dual ? (r.audio.length > 2 ? 'Multi audio' : 'Dual audio') : undefined],
  ]
  return pairs.filter(([,v]) => v)
})
</script>

<template>
  <span v-if="values.length" class="flex flex-wrap items-baseline gap-x-2 gap-y-1 text-xs text-muted-foreground">
    <span v-for="[key, value] in values" :key="key" class="min-w-0 wrap-anywhere" :class="key === 'resolution' && 'font-semibold text-foreground'">
      {{ value }}<sup v-if="release.inferred.has(key)" aria-label="from filename" title="From filename">*</sup>
    </span>
  </span>
  <span v-else class="text-xs text-muted-foreground">Quality unknown</span>
</template>
