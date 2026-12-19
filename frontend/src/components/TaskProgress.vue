<script setup lang="ts">
import { computed } from 'vue'
import { useNow } from '@vueuse/core'
import { Clock3, Loader2 } from 'lucide-vue-next'
import { elapsed, percent, taskNames, type Task } from '@/lib/system'

const props = defineProps<{ task: Task }>()
const now = useNow({ interval: 1000 })
const queued = computed(() => props.task.status === 'queued')
const progress = computed(() => percent(props.task.done, props.task.total))
const name = computed(() => taskNames[props.task.kind])
</script>

<template>
  <div class="min-w-0 space-y-3">
    <div class="flex flex-wrap items-center gap-x-3 gap-y-2">
      <div class="flex min-w-0 flex-1 basis-32 items-center gap-2">
        <Clock3 v-if="queued" class="size-4 shrink-0 text-muted-foreground" />
        <Loader2 v-else class="size-4 shrink-0 text-primary motion-safe:animate-spin" />
        <span class="text-sm font-semibold">{{ name }}</span>
      </div>
      <slot />
    </div>
    <div v-if="!queued && task.total > 0" role="progressbar" :aria-label="name"
      aria-valuemin="0" :aria-valuemax="task.total" :aria-valuenow="task.done"
      class="h-1.5 overflow-hidden rounded-full bg-primary/15">
      <div class="h-full rounded-full bg-primary motion-safe:transition-[width]" :style="{ width: progress + '%' }" />
    </div>
    <div class="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs tabular-nums text-muted-foreground">
      <span class="mr-auto">{{ queued ? 'Queued' : task.stage }}</span>
      <span v-if="!queued && task.total > 0" class="text-foreground">
        {{ task.done.toLocaleString() }} of {{ task.total.toLocaleString() }} <span class="ml-1 font-semibold">{{ progress }}%</span>
      </span>
      <span>{{ elapsed(task, now.getTime()) }} {{ queued ? 'waiting' : 'elapsed' }}</span>
    </div>
  </div>
</template>
