<script setup lang="ts">
import { computed, onMounted, onUnmounted } from 'vue'
import {
  CheckCircle2,
  ChevronDown,
  CircleAlert,
  CircleDashed,
  CircleHelp,
  ListChecks,
  Loader2,
  MinusCircle,
  RotateCw,
} from 'lucide-vue-next'
import { useDownloadQueue } from '@/stores/downloadQueue'
import { useTransfers } from '@/stores/transfers'
import { batchStats } from '@/lib/downloadQueue'
import { code } from '@/lib/season'
import { Button } from '@/components/ui/button'
import { Progress } from '@/components/ui/progress'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'

const queue = useDownloadQueue()
const transfers = useTransfers()
const receipts = computed(() => queue.batches.map((batch) => ({ batch, stats: batchStats(batch) })))
const running = computed(() => receipts.value.reduce((n, { stats }) => n + stats.total - stats.done, 0))
const attention = computed(() => receipts.value.some(({ stats }) => stats.failed || stats.unknown))
const states = {
  queued: { name: 'Queued', icon: CircleDashed, color: 'text-muted-foreground' },
  sending: { name: 'Submitting', icon: Loader2, color: 'animate-spin text-primary' },
  added: { name: 'Added', icon: CheckCircle2, color: 'text-teal-700 dark:text-teal-300' },
  skipped: { name: 'Skipped', icon: MinusCircle, color: 'text-muted-foreground' },
  failed: { name: 'Failed', icon: CircleAlert, color: 'text-destructive' },
  unknown: { name: 'Check', icon: CircleHelp, color: 'text-amber-700 dark:text-amber-300' },
}
function openQueue(open: boolean) {
  queue.open = open
  if (open) {
    queue.expanded =
      receipts.value.find((r) => r.batch.running || r.stats.failed || r.stats.unknown)?.batch.id ??
      receipts.value[0]?.batch.id ??
      ''
    queue.refresh()
  }
}
onMounted(queue.connect)
onUnmounted(queue.stop)
</script>

<template>
  <Dialog :open="queue.open" @update:open="openQueue">
    <DialogTrigger as-child>
      <Button variant="outline" aria-label="Download queue" class="gap-1.5 px-2.5">
        <Loader2 v-if="running" class="animate-spin" />
        <CircleAlert v-else-if="queue.error || attention" class="text-amber-700 dark:text-amber-300" />
        <ListChecks v-else />
        Queue <span v-if="running" class="font-mono">{{ running }}</span>
      </Button>
    </DialogTrigger>
    <DialogContent class="max-h-[90dvh] grid-cols-1 grid-rows-[auto_minmax(0,1fr)_auto] gap-3 p-4 sm:max-w-xl sm:p-5">
      <DialogHeader class="space-y-1 pr-6 text-left">
        <DialogTitle>Download queue</DialogTitle>
        <DialogDescription>Submissions to qBittorrent continue when you leave this page. Track download progress in Torrents.</DialogDescription>
      </DialogHeader>
      <div class="min-w-0 space-y-3 overflow-y-auto overscroll-contain">
        <div v-if="queue.error" role="alert" class="flex flex-wrap items-center gap-2 text-sm text-destructive">
          {{ queue.error }} <Button size="sm" variant="outline" @click="queue.refresh">Refresh</Button>
        </div>
        <p v-else-if="!receipts.length" class="py-6 text-center text-sm text-muted-foreground">Quick Add and episode selections will appear here.</p>
        <section v-for="{ batch, stats } in receipts" :key="batch.id" class="rounded-xl border bg-card text-sm">
          <button :aria-expanded="queue.expanded === batch.id" class="grid w-full min-w-0 grid-cols-[minmax(0,1fr)_auto] items-center gap-x-3 gap-y-1.5 rounded-xl p-3 text-left hover:bg-muted/40"
            @click="queue.expanded = queue.expanded === batch.id ? '' : batch.id">
            <span class="font-semibold wrap-anywhere">{{ batch.name }} <span v-if="stats.total === 1" class="text-primary">{{ code(batch.items[0]!) }}</span></span>
            <ChevronDown class="size-4 text-muted-foreground" :class="queue.expanded === batch.id && 'rotate-180'" />
            <span class="col-span-2 text-xs text-muted-foreground">
              {{ new Date(batch.created).toLocaleString(undefined, {dateStyle:'short', timeStyle:'short'}) }} · {{ stats.total }} {{ stats.total === 1 ? 'release' : 'releases' }} · <span class="inline-block">{{ stats.size }}</span>
            </span>
            <Progress v-if="batch.running" class="col-span-2 h-1" :model-value="100*stats.done/stats.total" aria-label="Submission progress" />
            <span role="status" class="col-span-2 flex flex-wrap gap-x-3 gap-y-1 text-xs font-medium tabular-nums">
              <span v-if="batch.running">{{ stats.done }} / {{ stats.total }} checked</span>
              <span v-if="stats.added" class="text-teal-700 dark:text-teal-300">{{ stats.added }} added<span v-if="stats.added < stats.total"> · {{ stats.addedSize }}</span></span>
              <span v-if="stats.skipped" class="text-muted-foreground">{{ stats.skipped }} skipped</span>
              <span v-if="stats.failed" class="text-destructive">{{ stats.failed }} failed</span>
              <span v-if="stats.unknown" class="text-amber-800 dark:text-amber-300">{{ stats.unknown }} to check</span>
            </span>
          </button>
          <div v-if="queue.expanded === batch.id" class="space-y-2 border-t px-3 py-2">
            <Button v-if="stats.failed && !batch.running" class="w-full" variant="outline" :disabled="queue.retrying.has(batch.id) || transfers.status !== 'ready'" @click="queue.retry(batch)">
              <RotateCw /> Retry failed ({{ stats.failed }})
            </Button>
            <ol class="divide-y">
              <li v-for="item in batch.items" :key="item.infoHash" class="space-y-1.5 py-2.5 text-xs">
                <div class="flex flex-wrap items-center gap-1.5">
                  <component :is="states[item.status].icon" :class="states[item.status].color" class="size-4" />
                  <strong class="font-mono">{{ code(item) }}</strong>
                  <span class="font-medium">{{ states[item.status].name }}</span>
                  <span class="ml-auto text-muted-foreground">{{ item.size }}</span>
                </div>
                <p class="wrap-anywhere">{{ item.title }}</p>
                <p v-if="item.message && item.status !== 'added'" class="text-muted-foreground">{{ item.message }}</p>
              </li>
            </ol>
          </div>
        </section>
      </div>
      <div class="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
        <span class="min-w-32 flex-1">Recent submissions since the last server restart.</span>
        <Button variant="outline" as-child><RouterLink to="/downloads?tab=torrents" @click="queue.open=false">View torrents</RouterLink></Button>
      </div>
    </DialogContent>
  </Dialog>
</template>
