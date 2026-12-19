<script setup lang="ts">
import { useLibraryStore } from '@/stores/library'
import { computed, onMounted, ref } from 'vue'
import { Loader2, ShieldCheck, Undo2 } from 'lucide-vue-next'
import { toast } from 'vue-sonner'
import { useApi } from '@/composables/useApi'
import { fileLabels } from '@/lib/history'
import type { HistoryFile } from '@/lib/types'
import { Button } from '@/components/ui/button'
import { AlertDialog, AlertDialogContent, AlertDialogDescription, AlertDialogFooter, AlertDialogHeader, AlertDialogTitle } from '@/components/ui/alert-dialog'

const props = defineProps<{ batchId: string; selectedIds?: number[] }>()
const emit = defineEmits<{ close: []; complete: [paths: string[]] }>()
const api = useApi()
const library = useLibraryStore()
const files = ref<HistoryFile[]>([])
const selected = ref(new Set<number>())
const loading = ref(true)
const busy = ref(false)
const error = ref('')
const eligible = computed(() => files.value.filter(f => f.status === 'linked'))
const all = computed(() => selected.value.size === eligible.value.length)

async function preview() {
  error.value = ''
  loading.value = true
  try {
    const scope = props.selectedIds && new Set(props.selectedIds)
    files.value = (await api.batchFiles(props.batchId)).filter(f => f.status !== 'undone' && (!scope || scope.has(f.id)))
    selected.value = new Set(eligible.value.map(f => f.id))
  } catch {
    error.value = 'Couldn’t verify these files. Try again.'
  } finally {
    loading.value = false
  }
}
onMounted(preview)

async function undo() {
  if (busy.value || !selected.value.size) return
  busy.value = true
  try {
    const result = await api.undoBatch(props.batchId, [...selected.value])
    library.expire()
    if (result.skipped || result.failed) {
      toast.warning(`Removed ${result.linked} · Skipped ${result.skipped} · Failed ${result.failed}`, {
        description: 'Some files changed or could not be removed. Review them in History.',
      })
    } else {
      toast.success(`Removed ${result.linked} library link${result.linked === 1 ? '' : 's'}`)
    }
    emit('complete', result.files)
    emit('close')
  } catch (e) {
    toast.error(e instanceof Error ? e.message : 'Undo failed')
    await preview()
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <AlertDialog open @update:open="value => { if (!value && !busy) emit('close') }">
    <AlertDialogContent class="max-h-[90dvh] overflow-y-auto sm:max-w-2xl">
      <AlertDialogHeader>
        <AlertDialogTitle>{{ selectedIds ? 'Undo selected links?' : 'Undo this batch?' }}</AlertDialogTitle>
        <AlertDialogDescription>Only the checked library links will be removed. Your downloads stay in place.</AlertDialogDescription>
      </AlertDialogHeader>
      <p v-if="loading" role="status" class="text-sm">Verifying the source of each file…</p>
      <p v-else-if="error" role="alert" class="text-sm text-destructive">{{ error }} <button class="underline" @click="preview">Retry</button></p>
      <template v-else>
        <div class="flex items-center gap-2 text-sm text-muted-foreground">
          <ShieldCheck class="size-5 shrink-0 text-emerald-700 dark:text-emerald-400" />
          <span v-if="!eligible.length">No verified links to remove.</span>
          <span v-else>{{ selected.size }} of {{ eligible.length }} verified links selected</span>
        </div>
        <div v-if="files.length" class="divide-y rounded-lg border bg-card text-sm">
          <label v-if="eligible.length > 1" class="flex items-center gap-2 p-3 font-medium">
            <input type="checkbox" class="size-4 accent-primary" :checked="all" :indeterminate="!all && selected.size > 0" :disabled="busy"
              @change="selected = all ? new Set() : new Set(eligible.map(f => f.id))" /> Select all verified links
          </label>
          <div class="max-h-[40dvh] divide-y overflow-auto">
            <label v-for="file in files" :key="file.id" class="flex items-start gap-3 p-3">
              <input v-model="selected" type="checkbox" :value="file.id" :disabled="busy || file.status !== 'linked'" class="mt-0.5 size-4 shrink-0 accent-primary" />
              <span class="min-w-0 wrap-anywhere">
                <span class="block font-mono text-xs">{{ file.filePath }}</span>
                <span v-if="file.status !== 'linked'" class="text-xs text-amber-700 dark:text-amber-400">{{ fileLabels[file.status] }} · Will be kept</span>
              </span>
            </label>
          </div>
        </div>
      </template>
      <AlertDialogFooter class="gap-2">
        <Button variant="outline" :disabled="busy" @click="emit('close')">Cancel</Button>
        <Button variant="destructive" :disabled="loading || !!error || busy || !selected.size" @click="undo">
          <Loader2 v-if="busy" class="animate-spin" /><Undo2 v-else /> Remove {{ selected.size }} link{{ selected.size === 1 ? '' : 's' }}
        </Button>
      </AlertDialogFooter>
    </AlertDialogContent>
  </AlertDialog>
</template>
