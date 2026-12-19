<script setup lang="ts">
import { computed, ref } from 'vue'
import { Check, Loader2, RotateCcw } from 'lucide-vue-next'
import { toast } from 'vue-sonner'
import { useApi } from '@/composables/useApi'
import { preferences } from '@/lib/quality'
import { codecs, sources, language } from '@/lib/release'
import type { QualityProfile } from '@/lib/types'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'

const props = defineProps<{ series: number; name: string; profiles: Record<number, QualityProfile> }>()
const emit = defineEmits<{ close: []; saved: [value: QualityProfile | null] }>()
const api = useApi()
const current = preferences(props.profiles, props.series)
const minimum = ref(current.minimum)
const groups = ref(current.groups.join(', '))
const audio = ref(current.audio.join(', '))
const dual = ref(current.dual)
const selected = ref({ codecs: [...current.codecs], sources: [...current.sources] })
const fields = [
  { title: 'Video codecs', key: 'codecs', choices: codecs },
  { title: 'Release sources', key: 'sources', choices: sources },
] as const
const busy = ref(false)
const reset = ref(false)
const error = ref('')
const inherited = computed(() => props.series && !props.profiles[props.series])
const restore = computed(() => props.series ? 'Use global preferences' : 'Restore defaults')

function split(input: string) {
  return input.split(',').map(s => s.trim()).filter(Boolean)
}
async function save() {
  if (busy.value) return
  const draft: QualityProfile = {
    minimum: minimum.value, dual: dual.value, groups: split(groups.value),
    audio: split(audio.value).map(language), ...selected.value,
  }
  busy.value = true
  error.value = ''
  try {
    const saved = await api.saveQualityProfile(props.series, reset.value ? null : draft)
    toast.success('Quality preferences updated')
    emit('saved', saved)
  } catch (e) {
    error.value = e instanceof Error ? e.message : 'Could not save your preferences.'
  } finally { busy.value = false }
}
</script>

<template>
  <Dialog open @update:open="visible => { if (!visible && !busy) emit('close') }">
    <DialogContent class="max-h-[92dvh] grid-cols-1 overflow-y-auto p-4 sm:max-w-xl sm:p-6">
      <DialogHeader class="min-w-0 pr-5 text-left">
        <DialogTitle>{{ series ? 'Series preferences' : 'Global preferences' }}</DialogTitle>
        <DialogDescription class="wrap-anywhere">
          <template v-if="series">{{ name }} · {{ inherited ? 'Currently using global preferences' : 'Custom preferences' }}</template>
          <template v-else>Applies to all titles without a custom profile.</template>
        </DialogDescription>
      </DialogHeader>
      <form class="min-w-0 space-y-4 text-sm" @submit.prevent="save">
        <p v-if="reset" class="rounded-lg border p-4">{{ series ? 'Remove this series override and follow future changes to your global preferences?' : 'Return to a 1080p minimum with no other requirements? Series overrides will stay in place.' }}</p>
        <fieldset v-else class="min-w-0 space-y-4" :disabled="busy">
          <div class="grid gap-3 sm:grid-cols-[9rem_1fr]">
            <label class="flex flex-col gap-1.5 font-medium">Minimum height
              <select v-model.number="minimum" class="filter-select">
                <option :value="0">Any resolution</option>
                <option v-for="n in [480, 576, 720, 1080, 1440, 2160]" :key="n" :value="n">{{ n }}p</option>
              </select>
            </label>
            <div class="space-y-1.5">
              <label for="quality-groups" class="font-medium">Preferred groups</label>
              <Input id="quality-groups" v-model="groups" placeholder="Group A, Group B" maxlength="512" />
              <p class="text-xs text-muted-foreground">Separate with commas, favorite first.</p>
            </div>
          </div>
          <p class="text-xs text-muted-foreground">Choose any acceptable formats. Leave a section empty to accept all.</p>
          <fieldset v-for="field in fields" :key="field.key" class="min-w-0">
            <legend class="mb-1.5 font-medium">{{ field.title }}</legend>
            <div class="flex flex-wrap gap-1.5">
              <label v-for="choice in field.choices" :key="choice"
                class="flex min-h-9 cursor-pointer items-center gap-1 rounded-md border px-3 text-xs font-medium focus-within:ring-2 focus-within:ring-ring"
                :class="selected[field.key].includes(choice) ? 'border-primary/50 bg-primary/10 text-primary' : 'text-muted-foreground hover:bg-muted'">
                <input v-model="selected[field.key]" type="checkbox" class="sr-only" :value="choice" />
                <Check v-if="selected[field.key].includes(choice)" class="size-3" />{{ choice }}
              </label>
            </div>
            <p v-if="field.key === 'sources'" class="mt-1 text-xs text-muted-foreground">WEB includes both WEB-DL and WEBRip.</p>
          </fieldset>
          <div class="space-y-1.5">
            <label for="quality-audio" class="font-medium">Required audio languages</label>
            <Input id="quality-audio" v-model="audio" placeholder="Japanese, English" maxlength="512" />
            <p class="text-xs text-muted-foreground">Include every language you want, separated by commas.</p>
            <label class="flex cursor-pointer items-center gap-2 py-1"><input v-model="dual" type="checkbox" class="size-4 accent-primary" /> Require at least two audio languages</label>
          </div>
          <p class="rounded-md bg-muted p-3 text-xs text-muted-foreground">These preferences only guide recommendations. RSS rules and existing files stay unchanged.</p>
        </fieldset>
        <p v-if="error" role="alert" class="text-destructive">{{ error }}</p>
        <div class="flex flex-wrap justify-end gap-2 border-t pt-4">
          <Button v-if="profiles[series] && !reset" type="button" class="mr-auto" size="sm" variant="ghost" :disabled="busy" @click="reset = true; error = ''"><RotateCcw />{{ restore }}</Button>
          <Button type="button" variant="outline" :disabled="busy" @click="reset ? reset = false : emit('close')">{{ reset ? 'Back' : 'Cancel' }}</Button>
          <Button type="submit" :disabled="busy"><Loader2 v-if="busy" class="animate-spin" />{{ reset ? restore : 'Save preferences' }}</Button>
        </div>
      </form>
    </DialogContent>
  </Dialog>
</template>
