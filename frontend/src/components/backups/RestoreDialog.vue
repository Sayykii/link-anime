<script setup lang="ts">
import { computed, ref } from 'vue'
import { useNow } from '@vueuse/core'
import { ArrowDown, CheckCircle, Loader2, RotateCcw } from 'lucide-vue-next'
import { backupDate, previewRows, type PortableSettings, type RecoveryEvent, type RestorePreview } from '@/lib/backups'
import { useApi } from '@/composables/useApi'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'

const props = defineProps<{ preview: RestorePreview; zone: string; version: string }>()
const emit = defineEmits<{ close: []; restored: [event: RecoveryEvent] }>()
const api = useApi()
const now = useNow({ interval: 1000 })
const expired = computed(() => now.value.getTime() >= Date.parse(props.preview.expires))
const config = computed(() => props.preview.kind === 'configuration')
const rollback = computed(() => props.preview.source.kind === 'rollback')
const action = computed(() => config.value ? 'Import settings' : rollback.value ? 'Roll back' : 'Restore backup')
const rows = computed(() => previewRows(props.preview))
const names: Record<keyof PortableSettings, string> = {
  downloadDir: 'Downloads', mediaDir: 'Shows', moviesDir: 'Movies', qbitCategory: 'Torrent category', shokoWebUrl: 'Shoko web address',
}
const changed = computed(() => (Object.keys(names) as (keyof PortableSettings)[])
  .filter(key => props.preview.active[key] !== props.preview.settings[key]))
const agreed = ref(false)
const busy = ref(false)
const error = ref('')
function close() {
  if (busy.value) return
  api.cancelRestore(props.preview.token).catch(() => {})
  emit('close')
}
async function restore() {
  if (busy.value || !agreed.value || error.value || expired.value) return
  busy.value = true
  try {
    emit('restored', await api.restore(props.preview.token))
  } catch (e) {
    error.value = e instanceof Error ? e.message : 'Check recovery history before retrying.'
  } finally { busy.value = false }
}
</script>

<template>
  <Dialog open @update:open="visible => { if (!visible) close() }">
    <DialogContent :show-close-button="!busy" class="max-h-[94dvh] grid-cols-1 grid-rows-[auto_minmax(0,1fr)_auto] gap-0 overflow-hidden p-0 sm:max-w-xl">
      <DialogHeader class="min-w-0 border-b p-4 pr-9 text-left sm:px-6 sm:pr-10">
        <DialogTitle>{{ config ? 'Review configuration' : rollback ? 'Review rollback' : 'Review restore' }}</DialogTitle>
        <DialogDescription class="wrap-anywhere">{{ backupDate(preview.source.created, zone) }} · {{ preview.source.version }}</DialogDescription>
      </DialogHeader>
      <div class="min-w-0 space-y-4 overflow-y-auto p-4 text-sm wrap-anywhere sm:px-6">
        <p class="flex items-start gap-2 text-teal-700 dark:text-teal-300">
          <CheckCircle class="mt-0.5 size-4 shrink-0" />
          <span v-if="config">Configuration format and settings checked.</span>
          <span v-else>Integrity and schema checks passed for image {{ version }}.</span>
        </p>
        <p v-if="config">Import the settings below and merge matching rules, mappings and preferences. Existing history and RSS matches stay in place.</p>
        <p v-else>Replace the current application data with this snapshot. The app will check library links and Shoko matches after recovery.</p>
        <p class="rounded-lg border border-amber-500/40 bg-amber-500/10 p-3 text-xs leading-relaxed">
          The app will save a rollback copy first. RSS automation will pause until you resume it.
          Media files and active torrents stay untouched.
        </p>
        <div class="overflow-hidden rounded-lg border">
          <table class="w-full table-fixed text-left text-xs sm:text-sm">
            <thead class="bg-[#12263c] text-white">
              <tr><th class="w-[48%] p-2.5 font-medium">Records</th>
                <th class="px-2 text-right font-medium">Now</th>
                <th class="px-2 text-right font-medium">{{ config ? 'In file' : 'After' }}</th>
              </tr>
            </thead>
            <tbody class="divide-y">
              <tr v-for="row in rows" :key="row.label" class="even:bg-muted/40">
                <th scope="row" class="p-2.5 font-normal">{{ row.label }}</th>
                <td class="px-2 text-right tabular-nums">{{ row.current.toLocaleString() }}</td>
                <td class="px-2 text-right tabular-nums" :class="!config && row.incoming < row.current && 'font-semibold text-amber-800 dark:text-amber-300'">
                  {{ row.incoming.toLocaleString() }}
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <div v-if="changed.length" class="space-y-2">
          <p class="font-semibold">Changed settings</p>
          <div v-for="key in changed" :key="key" class="space-y-1 rounded-md bg-muted p-3 text-xs wrap-anywhere">
            <p class="font-medium">{{ names[key] }}</p>
            <p class="text-muted-foreground">{{ preview.active[key] || 'Unset' }}</p>
            <ArrowDown class="size-3" aria-label="changes to" />
            <p>{{ preview.settings[key] || 'Unset' }}</p>
          </div>
        </div>
        <p class="text-xs leading-relaxed text-muted-foreground">
          Your login, app API key and backup schedule stay in place.
          {{ preview.kind === 'local' ? 'Saved service connections return to their backed-up values.' : 'Current service connections and notification credentials stay in place.' }}
        </p>
      </div>
      <div class="space-y-3 border-t p-4 sm:px-6">
        <p v-if="error || (expired && !busy)" role="alert" class="text-sm wrap-anywhere text-destructive">{{ error || 'This preview expired. Open it again.' }}</p>
        <label v-else class="flex cursor-pointer items-start gap-2 text-sm font-medium">
          <input v-model="agreed" :disabled="busy" type="checkbox" class="mt-0.5 size-5 shrink-0 accent-primary" />
          {{ config ? 'I trust this file and want to merge its settings.' : 'I trust this backup and want to replace the current app data.' }}
        </label>
        <div class="flex flex-wrap justify-end gap-2">
          <Button variant="outline" :disabled="busy" @click="close">{{ error || expired ? 'Close' : 'Cancel' }}</Button>
          <Button :variant="config ? 'default' : 'destructive'" :disabled="busy || expired || !agreed || !!error" @click="restore">
            <Loader2 v-if="busy" class="animate-spin" /><RotateCcw v-else /> {{ busy ? 'Applying…' : action }}
          </Button>
        </div>
      </div>
    </DialogContent>
  </Dialog>
</template>
