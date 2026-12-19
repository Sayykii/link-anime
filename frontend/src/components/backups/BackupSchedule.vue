<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { Check, Loader2 } from 'lucide-vue-next'
import { week, validatePolicy, type Policy } from '@/lib/backups'
import { useApi } from '@/composables/useApi'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'

const props = defineProps<{ policy: Policy; zone: string }>()
const emit = defineEmits<{ close: []; saved: [] }>()
const api = useApi()
const draft = ref<Policy>({ ...props.policy, days: [...props.policy.days] })
const modes = [
  { id: 'daily', label: 'Daily' }, { id: 'weekly', label: 'Weekly' },
  { id: 'custom', label: 'Custom' }, { id: 'off', label: 'Off' },
] as const
const limits = [
  { id: 'daily', label: 'Recent scheduled copies', min: 1, max: 365 },
  { id: 'weekly', label: 'Additional weeks', min: 0, max: 104 },
  { id: 'safety', label: 'Safety copies', min: 1, max: 100 },
] as const
const error = ref('')
const busy = ref(false)
const warning = computed(() => validatePolicy(draft.value))
watch(() => draft.value.mode, mode => {
  error.value = ''
  if (mode === 'weekly') draft.value.days = [draft.value.days[0] ?? 0]
})
function toggleDay(id: number) {
  const d = draft.value
  if (d.mode === 'weekly') d.days = [id]
  else if (d.days.includes(id)) d.days = d.days.filter(n => n !== id)
  else d.days.push(id)
}
async function save() {
  if (busy.value || warning.value) return
  busy.value = true
  error.value = ''
  try {
    await api.saveBackupPolicy(draft.value)
    emit('saved')
  } catch (e) {
    error.value = e instanceof Error ? e.message : 'Could not save your schedule.'
  } finally { busy.value = false }
}
</script>

<template>
  <Dialog open @update:open="visible => { if (!visible && !busy) emit('close') }">
    <DialogContent :show-close-button="!busy" class="max-h-[93dvh] grid-cols-1 overflow-y-auto p-4 sm:p-6">
      <DialogHeader class="pr-6 text-left">
        <DialogTitle>Backup schedule</DialogTitle>
        <DialogDescription>Times follow the server in {{ zone }}.</DialogDescription>
      </DialogHeader>
      <form class="min-w-0 space-y-4 text-sm" @submit.prevent="save">
        <fieldset class="min-w-0 space-y-4" :disabled="busy">
          <div class="grid grid-cols-4 rounded-lg bg-muted p-1" role="group" aria-label="Frequency">
            <button v-for="mode in modes" :key="mode.id" type="button" class="min-h-10 rounded-md text-xs font-medium text-muted-foreground aria-pressed:bg-background aria-pressed:text-foreground aria-pressed:shadow-sm sm:text-sm"
              :aria-pressed="draft.mode === mode.id" @click="draft.mode = mode.id">{{ mode.label }}</button>
          </div>
          <div v-if="draft.mode === 'custom' || draft.mode === 'weekly'" class="space-y-2" role="group" aria-label="Backup days">
            <p class="font-medium">{{ draft.mode === 'weekly' ? 'Choose a weekday' : 'Choose backup days' }}</p>
            <div class="grid grid-cols-7 gap-1">
              <button v-for="day in week" :key="day.id" type="button" class="min-h-10 rounded-md border text-xs font-medium aria-pressed:border-primary aria-pressed:bg-primary aria-pressed:text-primary-foreground"
                :aria-label="day.label" :aria-pressed="draft.days.includes(day.id)" @click="toggleDay(day.id)">
                {{ day.label.slice(0, 3) }}
              </button>
            </div>
          </div>
          <label v-if="draft.mode !== 'off'" class="flex items-center justify-between gap-2 font-medium">
            Run at
            <input v-model="draft.at" type="time" required class="filter-select min-w-0 max-w-40" />
          </label>
          <p v-else class="text-muted-foreground">Safety backups stay on when scheduled backups are off.</p>
          <div class="space-y-3 border-t pt-4">
            <p class="font-semibold">How many to keep</p>
            <label v-for="f in limits" :key="f.id" class="flex items-center justify-between gap-2">
              {{ f.label }}
              <input v-model.number="draft[f.id]" :min="f.min" :max="f.max" type="number" step="1" required
                class="h-10 w-20 shrink-0 rounded-md border bg-background px-2 tabular-nums" />
            </label>
            <p class="text-xs leading-relaxed text-muted-foreground">
              Keep one copy per older week. Cleanup runs after the next successful backup of that kind.
              Manual, migration and rollback copies stay until you delete them.
            </p>
          </div>
        </fieldset>
        <p v-if="warning || error" role="alert" class="wrap-anywhere text-destructive">{{ warning || error }}</p>
        <div class="flex flex-wrap justify-end gap-2 border-t pt-4">
          <Button type="button" variant="outline" :disabled="busy" @click="emit('close')">Cancel</Button>
          <Button type="submit" :disabled="busy || !!warning"><Loader2 v-if="busy" class="animate-spin" /><Check v-else /> Save schedule</Button>
        </div>
      </form>
    </DialogContent>
  </Dialog>
</template>
