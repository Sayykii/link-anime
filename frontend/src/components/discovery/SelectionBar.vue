<script setup lang="ts">
import { computed, ref } from 'vue'
import { Download, Loader2, X } from 'lucide-vue-next'
import { code, sizeTotal, type Choice } from '@/lib/season'
import { useDownloadQueue } from '@/stores/downloadQueue'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'

const props = defineProps<{ choices: Choice[]; missing: number }>()
const emit = defineEmits<{ remove: [hash: string]; clear: []; sent: [] }>()
const queue = useDownloadQueue()
const open = ref(false)
const sending = ref(false)
const size = computed(() => sizeTotal(props.choices.map((c) => c.row.result.size)))
async function submit() {
  if (sending.value || !props.choices.length) return
  sending.value = true
  const ok = await queue.add(props.choices)
  sending.value = false
  if (ok) {
    open.value = false
    emit('sent')
  }
}
</script>

<template>
  <div class="sticky bottom-2 z-10 flex min-w-0 flex-wrap items-center justify-between gap-2 rounded-xl border border-primary/30 bg-card p-2.5 shadow-lg">
    <div role="status" class="min-w-0 flex-1 basis-28 text-xs">
      <strong class="block text-sm tabular-nums">{{ choices.length }} selected</strong>
      <span class="text-muted-foreground">{{ choices.length ? size : 'Choose episodes' }}</span>
    </div>
    <Button variant="ghost" size="sm" :disabled="sending || !(choices.length + missing)" @click="emit('clear')">Clear</Button>
    <Dialog v-model:open="open">
      <DialogTrigger as-child>
        <Button :disabled="!choices.length || sending" class="grow sm:grow-0"><Download /> Download</Button>
      </DialogTrigger>
      <DialogContent class="max-h-[90dvh] grid-cols-1 grid-rows-[auto_minmax(0,1fr)_auto] p-4 sm:max-w-xl">
        <DialogHeader class="space-y-1 pr-5 text-left">
          <DialogTitle>Confirm selection</DialogTitle>
          <DialogDescription>Only the releases listed here will be sent to qBittorrent. Selected releases hidden by filters are included.</DialogDescription>
          <p v-if="missing && !sending" role="status" class="text-xs text-amber-800 dark:text-amber-300">{{ missing }} no longer eligible. Left out of this submission.</p>
        </DialogHeader>
        <ol class="min-w-0 divide-y overflow-y-auto overscroll-contain text-sm">
          <li v-for="{ row, slot } in choices" :key="row.hash" class="flex items-center gap-2 py-2">
            <div class="min-w-0 flex-1 space-y-0.5">
              <p class="text-xs text-muted-foreground"><strong class="font-mono text-primary">{{ code(slot) }}</strong> · {{ row.result.size }}</p>
              <p class="wrap-anywhere">{{ row.result.title }}</p>
            </div>
            <Button size="icon" variant="ghost" :aria-label="'Remove ' + code(slot)" :disabled="sending" @click="emit('remove',row.hash)"><X /></Button>
          </li>
        </ol>
        <Button class="h-auto min-h-11 whitespace-normal" :disabled="sending || !choices.length" @click="submit">
          <Loader2 v-if="sending" class="animate-spin" /><Download v-else />
          {{ sending ? 'Submitting…' : 'Queue ' + choices.length + (choices.length === 1 ? ' episode' : ' episodes') + ' · ' + size }}
        </Button>
      </DialogContent>
    </Dialog>
    <p v-if="missing && !sending" class="basis-full text-xs text-amber-800 dark:text-amber-300">{{ missing }} selected releases no longer eligible.</p>
  </div>
</template>
