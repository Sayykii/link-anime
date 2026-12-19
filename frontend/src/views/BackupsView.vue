<script setup lang="ts">
import { computed, onMounted, ref, shallowRef, watch } from 'vue'
import { useIntervalFn } from '@vueuse/core'
import { Archive, CalendarClock, CheckCircle, ChevronRight, CircleAlert, DatabaseBackup, Download, FileCheck2, FileJson, History, Loader2, Pencil, RefreshCw, RotateCcw, Rss, Upload, X } from 'lucide-vue-next'
import { useApi } from '@/composables/useApi'
import { useLibraryStore } from '@/stores/library'
import { useTasks } from '@/stores/tasks'
import { useWebSocket } from '@/composables/useWebSocket'
import TaskProgress from '@/components/TaskProgress.vue'
import { useTransfers } from '@/stores/transfers'
import { backupDate, policyDays, week, type Backup, type BackupOverview, type RecoveryEvent, type RestorePreview } from '@/lib/backups'
import { formatSize } from '@/lib/utils'
import BackupList from '@/components/backups/BackupList.vue'
import BackupSchedule from '@/components/backups/BackupSchedule.vue'
import RestoreDialog from '@/components/backups/RestoreDialog.vue'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'

const api = useApi()
const library = useLibraryStore()
const transfers = useTransfers()
const state = shallowRef<BackupOverview>()
const policy = computed(() => state.value?.policy)
const latest = computed(() => state.value?.events[0])
const checking = computed(() => latest.value?.status === 'checking')
const days = computed(() => policy.value ? policyDays(policy.value) : [])
const size = computed(() => formatSize(state.value?.backups.reduce((sum, b) => sum + b.bytes, 0) ?? 0))
const snapshots = computed(() => new Map(state.value?.backups.map(b => [b.id, b])))
const panel = ref<'files' | 'log'>('files')
const tasks = useTasks()
const operation = ref('')
const taskID = ref('')
const active = computed(() => tasks.active.find(t => ['backup', 'scheduled', 'verify', 'integrity'].includes(t.kind)))
const busy = computed(() => operation.value || (active.value
  ? active.value.kind === 'backup' ? 'create' : active.value.target || 'verify'
  : ''))
const error = ref('')
const loadError = ref('')
const verified = ref('')
const dbChecked = ref('')
const filePicker = ref<HTMLInputElement>()
const schedule = ref(false)
const review = shallowRef<RestorePreview>()
const prompt = shallowRef<{ type: 'download' | 'delete'; backup: Backup } | { type: 'resume' }>()
const notice = ref('')
const errorPanel = ref<HTMLElement>()
let rev = 0

watch([review, schedule, prompt], ([preview, edit, confirm]) => {
  if (preview || edit || confirm) {
    notice.value = ''
    error.value = ''
  }
})
watch(error, message => {
  if (message && !prompt.value) errorPanel.value?.scrollIntoView({ block: 'nearest' })
}, { flush: 'post' })

async function load() {
  const request = ++rev
  try {
    const data = await api.backups()
    if (request === rev) {
      state.value = data
      loadError.value = ''
    }
  } catch (e) {
    if (request === rev) loadError.value = e instanceof Error ? e.message : 'Could not load backups.'
  }
}

async function action(key: string, run: () => Promise<void>) {
  if (busy.value) return
  operation.value = key
  error.value = ''
  notice.value = ''
  try { await run() }
  catch (e) {
    error.value = e instanceof Error ? e.message : 'Could not complete the request.'
  } finally { operation.value = '' }
}

function create() {
  action('create', async () => {
    taskID.value = (await tasks.start('backup')).id
    panel.value = 'files'
  })
}

function verify(b?: Backup) {
  action(b?.id ?? 'verify', async () => {
    verified.value = ''
    if (!b) dbChecked.value = ''
    taskID.value = (await tasks.start(b ? 'verify' : 'integrity', b?.id)).id
  })
}

watch(() => tasks.items.find(task => task.id === taskID.value), task => {
  if (!task?.finished) return
  taskID.value = ''
  if (task.status === 'completed') {
    if (task.backupId) verified.value = task.backupId
    if (task.kind === 'integrity') dbChecked.value = task.finished
    notice.value = task.message ?? 'Check completed.'
  } else error.value = task.message ?? 'The task stopped.'
})
watch(active, (current, previous) => {
  if (previous && !current) load()
})
useWebSocket().on('resync', () => { if (!review.value) load() })

function preview(b: Backup) {
  action(b.id, async () => { review.value = await api.previewBackup(b.id) })
}

function upload() {
  const file = filePicker.value?.files?.[0]
  if (!file || !filePicker.value) return
  filePicker.value.value = ''
  action('upload', async () => { review.value = await api.previewUpload(file) })
}

function restored(event: RecoveryEvent) {
  review.value = undefined
  dbChecked.value = ''
  panel.value = 'log'
  notice.value = event.kind === 'configuration' ? 'Settings imported' : 'Backup restored'
  // Drop cached paths and assignments before the next Library visit.
  library.reset()
  library.fetchLocal()
  transfers.refresh()
  load()
}

async function confirm() {
  const selected = prompt.value
  if (!selected || selected.type === 'download') return
  await action('confirm', async () => {
    if (selected.type === 'delete') {
      await api.deleteBackup(selected.backup.id)
      notice.value = 'Backup deleted'
    } else {
      await api.resumeRSS()
      notice.value = 'RSS automation resumed'
    }
    prompt.value = undefined
    await load()
  })
}

function recheck() {
  action('check', async () => { await api.checkRecovery(); await load() })
}
function saved() {
  schedule.value = false
  notice.value = 'Backup schedule saved'
  load()
}

onMounted(load)
useIntervalFn(() => { if (checking.value && !busy.value) load() }, 3000)
useIntervalFn(() => { if (!document.hidden && !busy.value && !review.value && !prompt.value && !schedule.value) load() }, 60000)
</script>

<template>
  <div class="mx-auto max-w-6xl space-y-4 sm:space-y-5">
    <header class="flex flex-wrap items-center justify-between gap-2">
      <h1 class="text-xl min-[380px]:text-2xl sm:text-4xl">Backups</h1>
      <div class="flex items-center gap-1">
        <Button size="icon" variant="ghost" class="hidden min-[380px]:inline-flex" aria-label="Refresh backups" :disabled="!!busy" @click="action('refresh', load)">
          <RefreshCw :class="{ 'animate-spin': busy === 'refresh' }" />
        </Button>
        <Button v-if="state" class="h-10" :disabled="!!busy" @click="create">
          <Loader2 v-if="busy === 'create'" class="animate-spin" /><DatabaseBackup v-else /> Back up now
        </Button>
      </div>
    </header>
    <TaskProgress v-if="active" :task="active" class="rounded-xl border bg-card p-4">
      <RouterLink class="text-sm font-medium text-primary underline" to="/tasks">View tasks</RouterLink>
    </TaskProgress>
    <p v-if="active && tasks.error" role="status" class="text-sm text-amber-700 dark:text-amber-400">Waiting to reconnect for the latest progress.</p>
    <div v-if="loadError || error || state?.problem" ref="errorPanel" role="alert" class="flex flex-wrap items-center gap-3 rounded-lg border border-destructive/50 bg-destructive/5 p-4 text-sm">
      <CircleAlert class="size-5 shrink-0 text-destructive" />
      <p class="min-w-0 flex-1 basis-52 wrap-anywhere">{{ loadError || error || state?.problem }}</p>
      <Button variant="outline" size="sm" :disabled="!!busy" @click="action('refresh', load)">Refresh</Button>
    </div>
    <div v-else-if="notice" role="status" class="flex items-center gap-2 rounded-lg border border-teal-500/30 bg-teal-500/5 py-1 pr-1 pl-3 text-sm text-teal-800 dark:text-teal-300">
      <CheckCircle class="size-4 shrink-0" />{{ notice }}
      <Button size="icon" variant="ghost" class="ml-auto" aria-label="Dismiss message" @click="notice = ''"><X /></Button>
    </div>
    <div v-if="!state && !loadError" role="status" class="flex items-center gap-2 py-8 text-sm"><Loader2 class="size-4 animate-spin" /> Reading backup history…</div>
    <template v-if="state && policy">
      <div v-if="state.paused" role="status" class="flex flex-wrap items-center gap-3 rounded-xl border border-amber-500/40 bg-amber-500/10 p-4">
        <Rss class="size-5 text-amber-700 dark:text-amber-300" />
        <div class="min-w-0 flex-1 basis-52 text-sm">
          <p class="font-semibold">RSS paused after recovery</p>
          <p class="mt-1 text-xs leading-5">Check your <RouterLink class="underline" to="/rss">rules and matches</RouterLink> before resuming automatic downloads and linking.</p>
        </div>
        <Button variant="outline" :disabled="!!busy" @click="prompt = { type: 'resume' }">Resume RSS</Button>
      </div>
      <section class="grid min-w-0 grid-cols-[minmax(0,1fr)_auto] items-center gap-3 rounded-xl bg-[#11273c] p-4 text-white sm:p-5 lg:grid-cols-[minmax(0,1fr)_auto_auto] lg:gap-8" aria-label="Backup schedule">
        <div class="min-w-0 space-y-1">
          <p class="flex items-center gap-2 text-sm text-teal-200"><CalendarClock class="size-4" /> {{ policy.next ? 'Next backup' : 'Schedule' }}</p>
          <p class="text-base font-semibold tabular-nums sm:text-xl">{{ policy.next ? backupDate(policy.next, state.zone, true) : 'Automatic backups off' }}</p>
          <p class="text-xs wrap-anywhere text-slate-300">{{ policy.next ? state.zone + ' · Server time' : 'Safety backups are still on.' }}</p>
        </div>
        <div class="col-span-2 grid grid-cols-7 gap-1.5 lg:col-span-1 lg:col-start-2 lg:row-start-1 lg:min-w-64" aria-label="Scheduled weekdays">
          <div v-for="day in week" :key="day.id" :aria-label="day.label + (days.includes(day.id) ? ' scheduled' : ' off')" role="img"
            class="flex flex-col items-center gap-2 text-xs" :class="days.includes(day.id) ? 'text-white' : 'text-slate-400'">
            <span>{{ day.label.slice(0,3) }}</span>
            <span class="h-1 w-full rounded-sm" :class="days.includes(day.id) ? 'bg-teal-300' : 'bg-slate-600'" />
          </div>
        </div>
        <Button variant="ghost" aria-label="Edit schedule" class="col-start-2 row-start-1 h-10 border border-slate-500 text-white hover:bg-white/10 hover:text-white lg:col-start-3"
          :disabled="!!busy" @click="schedule = true"><Pencil /><span>Edit<span class="hidden sm:inline"> schedule</span></span></Button>
      </section>
      <div class="grid min-w-0 gap-4 xl:grid-cols-[minmax(0,1fr)_18rem] xl:gap-7">
        <aside class="min-w-0 space-y-2 xl:col-start-2 xl:row-start-1 xl:space-y-4" aria-label="Backup tools">
          <div class="grid min-w-0 grid-cols-2 gap-2 sm:grid-cols-3 xl:grid-cols-1">
            <input ref="filePicker" type="file" class="hidden" aria-label="Select backup or configuration" accept=".zip,.json,application/zip,application/json" @change="upload" />
            <Button class="h-10 w-full px-1 text-xs min-[380px]:text-sm xl:justify-start xl:px-3" aria-label="Restore from file" variant="outline" :disabled="!!busy" @click="filePicker?.click()">
              <Loader2 v-if="busy === 'upload'" class="animate-spin" /><Upload v-else /><span>Restore <span class="hidden sm:inline">from </span>file</span>
            </Button>
            <Button class="h-10 w-full px-1 text-xs min-[380px]:text-sm xl:justify-start xl:px-3" variant="outline" as-child>
              <a href="/api/recovery/export"><FileJson /> Export settings</a>
            </Button>
            <Button class="col-span-2 h-10 w-full text-xs min-[380px]:text-sm sm:col-span-1 xl:justify-start" variant="outline" :disabled="!!busy" @click="verify()">
              <Loader2 v-if="busy === 'verify'" class="animate-spin" /><FileCheck2 v-else /> Check database
            </Button>
          </div>
          <p v-if="dbChecked" role="status" class="flex items-start gap-2 text-sm text-teal-700 dark:text-teal-300"><CheckCircle class="size-4 shrink-0" /> Integrity check passed {{ backupDate(dbChecked, state.zone, true) }}</p>
          <details class="group rounded-lg border bg-card p-3 text-xs leading-relaxed open:space-y-3 xl:p-4">
            <summary class="flex cursor-pointer items-center justify-between gap-2 font-medium">
              <span class="flex items-center gap-2"><Archive class="size-4" /> Storage and retention</span>
              <span class="ml-auto tabular-nums">{{ size }}</span>
              <ChevronRight class="size-4 group-open:rotate-90" />
            </summary>
            <p class="wrap-anywhere">Saved in <code>{{ state.directory }}</code> on this server. Download a copy to keep elsewhere.</p>
            <p>Restore a full backup ZIP or import a settings JSON. Settings exports include rules and preferences and leave out credentials. Backups exclude media files.</p>
            <p>Keep {{ policy.daily }} recent scheduled copies, one per week for {{ policy.weekly }} older weeks and {{ policy.safety }} safety copies.</p>
            <p>Manual, migration and rollback copies stay until you delete them.</p>
            <p class="wrap-anywhere">Running image <code>{{ state.version }}</code> · Schema {{ state.schema }}</p>
          </details>
        </aside>
        <section class="min-w-0 space-y-4 xl:col-start-1 xl:row-start-1">
          <div class="flex flex-wrap gap-5 border-b text-sm" role="group" aria-label="Backup views">
            <button type="button" class="inline-flex items-center gap-1.5 border-b-2 border-transparent pb-2.5 font-medium text-muted-foreground aria-pressed:border-primary aria-pressed:text-primary"
              :aria-pressed="panel === 'files'" @click="panel = 'files'">Backups <span class="tabular-nums">{{ state.backups.length }}</span></button>
            <button type="button" class="inline-flex items-center gap-1.5 border-b-2 border-transparent pb-2.5 font-medium text-muted-foreground aria-pressed:border-primary aria-pressed:text-primary"
              :aria-pressed="panel === 'log'" @click="panel = 'log'">Recovery history <Loader2 v-if="checking" class="size-4 animate-spin" /></button>
          </div>
          <BackupList v-if="panel === 'files'" :backups="state.backups" :zone="state.zone" :busy="busy" :verified="verified"
            @preview="preview" @verify="verify" @delete="b => prompt = { type: 'delete', backup: b }" @download="b => prompt = { type: 'download', backup: b }" />
          <template v-else>
            <div v-if="!latest" class="py-9 text-center text-sm text-muted-foreground">
              <History class="mx-auto mb-2 size-6" /> Restores and configuration imports will appear here.
            </div>
            <div v-else class="divide-y rounded-xl border bg-card">
              <article v-for="ev in state.events" :key="ev.id" class="flex items-start gap-3 p-4 text-sm">
                <Loader2 v-if="ev.status === 'checking'" class="mt-0.5 size-5 shrink-0 animate-spin text-primary" />
                <CircleAlert v-else-if="ev.status === 'warning'" class="mt-0.5 size-5 shrink-0 text-amber-700 dark:text-amber-300" />
                <CheckCircle v-else class="mt-0.5 size-5 shrink-0 text-teal-700 dark:text-teal-300" />
                <div class="min-w-0 flex-1 space-y-2">
                  <div class="flex flex-wrap items-baseline justify-between gap-1">
                    <p class="font-semibold">{{ ev.kind === 'configuration' ? 'Settings imported' : ev.kind === 'upload' ? 'Uploaded backup restored' : 'Backup restored' }}</p>
                    <time :datetime="ev.created" class="text-xs tabular-nums text-muted-foreground">{{ backupDate(ev.created, state.zone) }}</time>
                  </div>
                  <p v-if="snapshots.has(ev.source)" class="text-xs text-muted-foreground">From {{ backupDate(snapshots.get(ev.source)!.created, state.zone) }}</p>
                  <p class="wrap-anywhere" role="status">{{ ev.detail }}</p>
                  <div class="flex flex-wrap gap-2">
                    <Button v-if="ev.id === latest.id" variant="outline" size="sm" :disabled="checking || !!busy" @click="recheck"><RefreshCw /> Check again</Button>
                    <Button v-if="ev.status === 'warning'" variant="outline" size="sm" as-child><RouterLink to="/repairs">Repair center</RouterLink></Button>
                    <Button v-if="snapshots.has(ev.safetyId)" size="sm" variant="ghost" :disabled="!!busy" @click="preview(snapshots.get(ev.safetyId)!)">
                      <RotateCcw /> Review rollback
                    </Button>
                    <span v-else class="text-xs text-muted-foreground">Rollback copy unavailable</span>
                  </div>
                </div>
              </article>
            </div>
          </template>
        </section>
      </div>
      <BackupSchedule v-if="schedule" :policy="policy" :zone="state.zone" @close="schedule = false" @saved="saved" />
      <RestoreDialog v-if="review" :preview="review" :zone="state.zone" :version="state.version" @close="review = undefined; load()" @restored="restored" />
      <Dialog v-if="prompt" open @update:open="visible => { if (!visible && !busy) prompt = undefined }">
        <DialogContent class="max-h-[93dvh] grid-cols-1 overflow-y-auto p-4 sm:p-6" :show-close-button="!busy">
          <DialogHeader class="pr-5 text-left">
            <DialogTitle>{{ prompt.type === 'delete' ? 'Delete this backup?' : prompt.type === 'download' ? 'Download full backup' : 'Resume RSS automation?' }}</DialogTitle>
            <DialogDescription v-if="prompt.type !== 'resume'" class="wrap-anywhere">
              {{ backupDate(prompt.backup.created, state.zone) }} · {{ prompt.backup.reason || 'Backup' }} · {{ formatSize(prompt.backup.bytes) }}
            </DialogDescription>
            <DialogDescription v-else>Enabled rules can start downloading and linking releases again. This includes matches from the restored database.</DialogDescription>
          </DialogHeader>
          <p v-if="prompt.type === 'download'" class="text-sm">
            This ZIP contains the full app database and may include passwords, API keys and private paths. Store it privately. Use Export settings for a copy without credentials.
          </p>
          <p v-else-if="prompt.type === 'delete'" class="text-sm">
            This permanently removes the selected ZIP from the server. You won’t be able to restore from it here.
            {{ prompt.backup.kind === 'rollback' ? 'This also removes its rollback option from recovery history.' : '' }}
          </p>
          <p v-if="error" role="alert" class="text-sm text-destructive wrap-anywhere">{{ error }}</p>
          <div class="flex flex-wrap justify-end gap-2">
            <Button variant="outline" :disabled="!!busy" @click="prompt = undefined">Cancel</Button>
            <Button v-if="prompt.type === 'download'" as-child>
              <a :href="'/api/recovery/' + prompt.backup.id + '/download'" @click="prompt = undefined"><Download /> Download ZIP</a>
            </Button>
            <Button v-else :variant="prompt.type === 'delete' ? 'destructive' : 'default'" :disabled="!!busy" @click="confirm">
              <Loader2 v-if="busy" class="animate-spin" /> {{ prompt.type === 'delete' ? 'Delete backup' : 'Resume RSS' }}
            </Button>
          </div>
        </DialogContent>
      </Dialog>
    </template>
  </div>
</template>
