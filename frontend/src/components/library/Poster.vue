<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { Film, Tv } from 'lucide-vue-next'

const props = defineProps<{ src?: string | null; title: string; movie?: boolean; eager?: boolean }>()
const failed = ref(false)
watch(() => props.src, () => { failed.value = false })
const hue = computed(() => [207, 226, 184, 255, 340, 158][Array.from(props.title).reduce((n, c) => n + c.charCodeAt(0), 0) % 6])
</script>

<template>
  <div class="cover relative isolate aspect-[2/3] overflow-hidden rounded-lg" :style="{ '--hue': hue }">
    <img v-if="src && !failed" :src="src" alt="" class="absolute inset-0 size-full object-cover" :loading="eager ? 'eager' : 'lazy'" @error="failed = true" />
    <div v-else class="fallback absolute inset-0 flex flex-col items-center justify-center gap-2 p-2 text-center text-white">
      <component :is="movie ? Film : Tv" class="size-[20%] opacity-70" />
      <span class="line-clamp-3 max-w-full wrap-anywhere font-display leading-none">{{ title }}</span>
    </div>
    <slot />
  </div>
</template>

<style scoped>
.cover {
  container-type: inline-size;
  background: hsl(var(--hue) 33% 24%);
}
.fallback {
  font-size: 15cqw;
  background: repeating-linear-gradient(-40deg, transparent 0 12cqw, #fff1 12cqw 12.5cqw),
    linear-gradient(155deg, hsl(var(--hue) 40% 42%), hsl(var(--hue) 46% 15%));
}
</style>
