<script setup lang="ts">
import { useLibraryStore } from '@/stores/library'
import { computed, ref } from 'vue'
import { ArrowDown, Loader2 } from 'lucide-vue-next'
import { useApi } from '@/composables/useApi'
import { actionLabels, type RepairSelection } from '@/lib/repairs'
import type { RepairPlan, RepairRequest } from '@/lib/types'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'

const props = defineProps<{ selection: RepairSelection }>()
const emit = defineEmits<{ close: []; saved: [plan: RepairPlan] }>()
const api = useApi()
const library = useLibraryStore()
const file = 'file' in props.selection ? props.selection.file : undefined
const record = 'record' in props.selection ? props.selection.record : undefined
const action = 'action' in props.selection ? props.selection.action : props.selection.record.action
const name = ref(file?.name ?? '')
const season = ref<number | string>(file && file.season >= 0 ? file.season : '')
const source = ref(file?.candidates?.length === 1 ? file.candidates[0] : '')
const busy = ref(false)
const error = ref('')
const plan = ref<RepairPlan>()
const canPreview = computed(() => {
  if (record) return true
  if (action === 'reconnect') return !!source.value
  return action !== 'move' || !!name.value.trim() && (file?.mediaType === 'movie' ||
    typeof season.value === 'number' && season.value >= 0 && Number.isInteger(season.value))
})
const explanation = record ? {
  restore: 'Remove only the restored library link. The download stays in place.',
  move: 'Move the library link back to its previous folder.',
  reconnect: 'Restore the previous download path in history. This may mark the source missing again.',
  archive: 'Return the record to active history. The missing file will still need review.',
} : {
  restore: 'Create a hardlink at the missing library path. The download stays in place.',
  move: 'Create the new hardlink before removing the old one. This moves just this video and leaves the download and Shoko assignment alone.',
  reconnect: 'Update the download path in history. Both paths must point to the same physical file.',
  archive: 'Hide the missing path from active links. This changes history only and can be undone.',
}

function input(): RepairRequest {
  if (record) return { fileId: record.fileId, action: 'undo', repairId: record.id }
  const req: RepairRequest = { fileId: file!.id, action }
  if (action === 'move') {
    req.name = name.value
    if (file?.mediaType === 'series') req.season = Number(season.value)
  } else if (action === 'reconnect') req.source = source.value
  return req
}

async function submit() {
  if (busy.value || !canPreview.value) return
  busy.value = true
  error.value = ''
  try {
    if (plan.value) {
      const result = await api.applyRepair({ ...input(), revision: plan.value.revision })
      library.expire()
      emit('saved', result)
    } else plan.value = await api.previewRepair(input())
  } catch (e) {
    error.value = e instanceof Error ? e.message : 'Could not verify this repair. Scan again.'
    plan.value = undefined
  } finally { busy.value = false }
}
</script>

<template>
  <Dialog open @update:open="open => { if (!open && !busy) emit('close') }">
    <DialogContent class="max-h-[90dvh] grid-cols-1 overflow-y-auto p-5 sm:max-w-xl sm:p-6" :show-close-button="!busy">
      <DialogHeader class="text-left">
        <DialogTitle class="pr-5">{{ record ? 'Undo repair' : actionLabels[action] }}</DialogTitle>
        <DialogDescription>{{ explanation[action] }}</DialogDescription>
      </DialogHeader>
      <div class="space-y-3 rounded-lg border bg-muted/40 p-3 text-xs">
        <div>
          <p class="mb-1 font-medium text-muted-foreground">{{ action === 'move' ? 'Current link' : 'Library path' }}</p>
          <code class="wrap-anywhere">{{ file?.filePath ?? record?.newPath }}</code>
        </div>
        <div>
          <p class="mb-1 font-medium text-muted-foreground">{{ action === 'reconnect' ? 'Current source' : 'Download' }}</p>
          <code class="wrap-anywhere">{{ file?.sourcePath || record?.newSource || 'No saved download path' }}</code>
        </div>
        <div v-if="plan && (action === 'move' || action === 'reconnect')" class="border-t pt-3">
          <p class="mb-1 flex items-center gap-1 font-semibold text-primary">
            <ArrowDown class="size-3.5" /> {{ action === 'move' ? 'New library path' : 'New download path' }}
          </p>
          <code class="wrap-anywhere">{{ action === 'move' ? plan.newPath : plan.newSource }}</code>
        </div>
      </div>
      <template v-if="plan">
        <p v-if="plan.warning" class="text-sm text-amber-700 dark:text-amber-400">{{ plan.warning }}</p>
        <p class="text-sm font-medium">Preview checked. Confirm to {{ record ? 'undo this repair' : actionLabels[action].toLowerCase() }}.</p>
      </template>
      <template v-else-if="file && action === 'move'">
        <label class="grid gap-1.5 text-sm">Library folder
          <Input v-model="name" :disabled="busy" autocomplete="off" />
        </label>
        <label v-if="file.mediaType === 'series'" class="grid gap-1.5 text-sm">Season
          <Input v-model.number="season" aria-label="Season" type="number" min="0" step="1" :disabled="busy" />
          <span v-if="file.filenameSeason != null" class="text-xs text-muted-foreground">The filename suggests season {{ file.filenameSeason }}. Verify the release numbering before moving.</span>
        </label>
      </template>
      <fieldset v-else-if="file && action === 'reconnect'" class="min-w-0 space-y-2" :disabled="busy">
        <legend class="text-sm font-medium">Matching downloads</legend>
        <label v-for="candidate in file.candidates" :key="candidate" class="flex cursor-pointer items-start gap-2 rounded-md border p-3 has-checked:border-primary">
          <input v-model="source" type="radio" name="source" :value="candidate" class="mt-0.5 shrink-0" />
          <code class="min-w-0 wrap-anywhere text-xs">{{ candidate }}</code>
        </label>
      </fieldset>
      <p v-if="error" role="alert" class="wrap-anywhere text-sm text-destructive">{{ error }}</p>
      <div class="flex flex-wrap justify-end gap-2">
        <Button variant="outline" :disabled="busy" @click="plan ? plan = undefined : emit('close')">{{ plan ? 'Back' : 'Cancel' }}</Button>
        <Button :disabled="busy || !canPreview" @click="submit">
          <Loader2 v-if="busy" class="animate-spin" /> {{ plan ? (record ? 'Confirm undo' : 'Confirm repair') : 'Preview changes' }}
        </Button>
      </div>
    </DialogContent>
  </Dialog>
</template>
