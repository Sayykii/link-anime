<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import {
  CheckCircle2, CircleAlert, CircleSlash, DatabaseBackup, FileCheck2, FolderSync,
  ListChecks, Play, Plus, RefreshCw, RotateCcw, ScanSearch, Tv,
} from 'lucide-vue-next'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle, DialogTrigger } from '@/components/ui/dialog'
import { Skeleton } from '@/components/ui/skeleton'
import TaskProgress from '@/components/TaskProgress.vue'
import { useTasks } from '@/stores/tasks'
import { duration, shortDate, taskNames, type Task, type TaskKind } from '@/lib/system'

const queue = useTasks()
const choosing = ref(false)
const pending = ref('')
const error = ref('')
const filter = ref('all')
const limit = ref(12)
const history = computed(() => queue.recent.filter(t =>
  filter.value === 'all' || (filter.value === 'manual' ? !t.automatic : t.status === filter.value)))
const options = [
  { kind: 'scan', name: 'Scan for changes', icon: FolderSync, hint: 'Check new and changed folders in your library and downloads.' },
  { kind: 'sync', name: 'Sync Shoko metadata', icon: Tv, hint: 'Read series, releases and episodes without starting an import.' },
  { kind: 'backup', name: 'Back up now', icon: DatabaseBackup, hint: 'Save a verified copy of the app database.' },
  { kind: 'integrity', name: 'Check database', icon: FileCheck2, hint: 'Check SQLite integrity and references.' },
  { kind: 'rescan', name: 'Force full rescan', icon: ScanSearch, hint: 'Read every file again. Check your mounts first. This can take a while.' },
] as const

const result = {
  completed: { icon: CheckCircle2, name: 'Completed', color: 'text-teal-700 dark:text-teal-300' },
  failed: { icon: CircleAlert, name: 'Failed', color: 'text-destructive' },
  cancelled: { icon: CircleSlash, name: 'Cancelled', color: 'text-muted-foreground' },
}
function state(task: Task) {
  return task.status === 'failed' ? result.failed : task.status === 'cancelled' ? result.cancelled : result.completed
}
function destination(task: Task) {
  if (['scan', 'rescan', 'sync'].includes(task.kind)) return task.status === 'failed' ? '/system' : '/library'
  return '/backups'
}
async function run(key: string, action: () => Promise<Task>) {
  if (pending.value) return
  pending.value = key
  error.value = ''
  try {
    await action()
    choosing.value = false
  } catch (e) {
    error.value = e instanceof Error ? e.message : 'Couldn’t update the task.'
    queue.refresh()
  } finally { pending.value = '' }
}
function start(kind: TaskKind) {
  run(kind, () => queue.start(kind))
}
onMounted(() => queue.refresh())
</script>

<template>
  <div class="mx-auto max-w-4xl space-y-6">
    <header class="flex items-center justify-between gap-2">
      <h1 class="text-3xl sm:text-4xl">Tasks</h1>
      <div class="flex items-center gap-1">
        <Button size="icon" variant="ghost" aria-label="Refresh tasks" :disabled="queue.loading" @click="queue.refresh">
          <RefreshCw :class="{ 'motion-safe:animate-spin': queue.loading }" />
        </Button>
        <Dialog v-model:open="choosing">
          <DialogTrigger as-child><Button class="h-10" @click="error = ''"><Plus /> Start task</Button></DialogTrigger>
          <DialogContent class="max-h-[90dvh] grid-cols-1 gap-3 overflow-y-auto p-4 sm:max-w-lg sm:p-6">
            <DialogHeader class="text-left">
              <DialogTitle>Start a task</DialogTitle>
              <DialogDescription>Work continues on the server when you leave this page.</DialogDescription>
            </DialogHeader>
            <p v-if="error" role="alert" class="text-sm text-destructive">{{ error }}</p>
            <div class="divide-y">
              <button v-for="item in options" :key="item.kind" :disabled="!!pending || queue.active.some(t => t.kind === item.kind)"
                class="flex w-full items-center gap-3 rounded-sm px-1 py-3.5 text-left text-sm hover:bg-muted focus-visible:outline-2 focus-visible:outline-ring disabled:opacity-60"
                @click="start(item.kind)">
                <component :is="item.icon" class="size-5 shrink-0 text-primary" />
                <span class="min-w-0 flex-1">
                  <span class="block font-medium">{{ item.name }}</span>
                  <span class="mt-1 block text-xs leading-relaxed text-muted-foreground">{{ item.hint }}</span>
                </span>
                <span v-if="queue.active.some(t => t.kind === item.kind)" class="text-xs">Active</span>
                <Play v-else class="size-4 shrink-0 text-muted-foreground" />
              </button>
            </div>
          </DialogContent>
        </Dialog>
      </div>
    </header>

    <div v-if="queue.error || error && !choosing" role="alert" class="flex flex-wrap items-center gap-3 rounded-lg border border-amber-500/40 p-3 text-sm">
      <span class="min-w-0 flex-1 basis-48">{{ queue.error || error }} {{ queue.error && queue.items.length ? 'Showing previous task status.' : '' }}</span>
      <Button variant="outline" size="sm" @click="error = ''; queue.refresh()">Refresh</Button>
    </div>

    <Skeleton v-if="!queue.items.length && queue.loading" class="h-24" />
    <section v-else-if="queue.active.length" aria-label="Active tasks" class="divide-y overflow-hidden rounded-xl border bg-card">
      <div class="flex items-center justify-between gap-2 bg-primary/5 px-4 py-3 sm:px-5">
        <h2 class="text-sm font-semibold">In progress</h2>
        <span class="text-xs text-muted-foreground" role="status">{{ queue.active.length }} active</span>
      </div>
      <TaskProgress v-for="task in queue.active" :key="task.id" :task="task" class="p-4 sm:px-5">
        <Button v-if="task.cancellable" size="sm" variant="outline" :disabled="!!pending || !!queue.error"
          :aria-label="'Cancel ' + taskNames[task.kind]" @click="run(task.id, () => queue.cancel(task.id))">Cancel</Button>
      </TaskProgress>
    </section>
    <div v-else-if="!queue.error" class="flex items-center gap-3 rounded-xl border bg-card p-4 sm:p-5" role="status">
      <ListChecks class="size-6 shrink-0 text-teal-700 dark:text-teal-300" />
      <div>
        <p class="font-medium">Queue is clear</p>
        <p class="mt-0.5 text-sm text-muted-foreground">The server checks for folder changes every five minutes.</p>
      </div>
    </div>

    <section aria-labelledby="task-history">
      <div class="mb-1 flex items-center justify-between gap-2">
        <h2 id="task-history" class="text-lg font-semibold">Recent tasks</h2>
        <select v-model="filter" class="filter-select min-w-0" aria-label="Filter task history" @change="limit = 12">
          <option value="all">All tasks</option><option value="manual">Manual tasks</option>
          <option value="completed">Completed</option><option value="failed">Failed</option><option value="cancelled">Cancelled</option>
        </select>
      </div>
      <p v-if="!history.length && !queue.loading && !queue.error" class="py-8 text-sm text-muted-foreground">
        {{ filter === 'all' ? 'Finished tasks will appear here.' : 'No tasks match this filter.' }}
      </p>
      <ol class="divide-y">
        <li v-for="task in history.slice(0, limit)" :key="task.id" class="flex items-start gap-3 py-4">
          <component :is="state(task).icon" class="mt-0.5 size-5 shrink-0" :class="state(task).color" />
          <div class="min-w-0 flex-1 space-y-1.5">
            <div class="flex flex-wrap items-center justify-between gap-x-4 gap-y-1">
              <RouterLink class="text-sm font-semibold hover:text-primary hover:underline" :to="destination(task)">{{ taskNames[task.kind] }}</RouterLink>
              <span class="text-xs font-medium" :class="state(task).color">{{ state(task).name }}</span>
            </div>
            <p v-if="task.message" class="wrap-anywhere text-sm text-muted-foreground">{{ task.message }}</p>
            <div class="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs tabular-nums text-muted-foreground">
              <time v-if="task.finished" :datetime="task.finished">{{ shortDate(task.finished) }}</time>
              <span v-if="task.started && task.finished">{{ duration((Date.parse(task.finished) - Date.parse(task.started)) / 1000) }}</span>
              <span v-if="task.automatic && task.kind === 'scan'">Automatic</span>
              <Button v-if="task.retryable" class="ml-auto" size="sm" variant="outline" :disabled="!!pending || !!queue.error"
                :aria-label="'Retry ' + taskNames[task.kind]" @click="run(task.id, () => queue.retry(task.id))"><RotateCcw /> Retry</Button>
            </div>
          </div>
        </li>
      </ol>
      <Button v-if="history.length > limit" size="sm" variant="outline" @click="limit += 12">Show older tasks</Button>
    </section>
  </div>
</template>
