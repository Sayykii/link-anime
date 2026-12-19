<script setup lang="ts">
import { computed, ref } from 'vue'
import { Activity, CircleCheck, Loader2, RefreshCw } from 'lucide-vue-next'
import { useApi } from '@/composables/useApi'
import { fileLabels } from '@/lib/history'
import type { HealthReport } from '@/lib/types'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle, DialogTrigger } from '@/components/ui/dialog'

const api = useApi()
const loading = ref(false)
const failed = ref(false)
const report = ref<HealthReport>()
const filter = ref('all')
const limit = ref(50)
const counts = computed(() => {
  const values = new Map<string, number>()
  for (const issue of report.value?.issues ?? []) {
    const label = fileLabels[issue.kind]
    values.set(label, (values.get(label) ?? 0) + 1)
  }
  return values
})
const visible = computed(() => (report.value?.issues ?? []).filter(i => filter.value === 'all' || filter.value === fileLabels[i.kind]))

async function scan() {
  if (loading.value) return
  loading.value = true
  failed.value = false
  filter.value = 'all'
  limit.value = 50
  try {
    report.value = await api.health()
  } catch {
    failed.value = true
  } finally {
    loading.value = false
  }
}
</script>

<template>
  <Dialog @update:open="value => { if (value) scan() }">
    <DialogTrigger as-child>
      <Button variant="outline" size="sm"><Activity /> Check links</Button>
    </DialogTrigger>
    <DialogContent class="max-h-[90dvh] overflow-y-auto sm:max-w-2xl">
      <DialogHeader>
        <DialogTitle>Library health</DialogTitle>
        <DialogDescription>Checks recorded links and scans local folders for untracked videos and duplicate seasons. This check never changes files.</DialogDescription>
      </DialogHeader>
      <div v-if="loading" role="status" class="flex items-center gap-2 text-sm"><Loader2 class="size-4 animate-spin" /> Checking library files…</div>
      <p v-else-if="failed" role="alert" class="text-sm text-destructive">Couldn’t read link history or the library. Check the directory settings and try again.</p>
      <template v-else-if="report">
        <p class="flex items-center gap-2 text-sm font-medium" role="status">
          <CircleCheck v-if="!report.issues.length" class="size-5 text-emerald-600" />
          {{ report.checked }} tracked link{{ report.checked === 1 ? '' : 's' }} checked · {{ report.issues.length || 'Nothing' }} to review
        </p>
        <template v-if="report.issues.length">
          <select v-model="filter" class="filter-select max-w-full" aria-label="Filter health results" @change="limit = 50">
            <option value="all">All findings</option>
            <option v-for="[label, count] in counts" :key="label" :value="label">{{ label }} ({{ count }})</option>
          </select>
          <div class="max-h-[44dvh] divide-y overflow-auto rounded-lg border bg-card px-3">
            <div v-for="(issue, index) in visible.slice(0, limit)" :key="index" class="space-y-1 py-3 text-xs">
              <strong class="text-sm">{{ fileLabels[issue.kind] }}</strong>
              <code class="block wrap-anywhere">{{ issue.path }}</code>
              <code v-if="issue.related" class="block wrap-anywhere text-muted-foreground">{{ issue.kind === 'duplicate-season' ? 'Also' : 'Source' }} · {{ issue.related }}</code>
              <p v-if="issue.kind === 'untracked'" class="text-muted-foreground">No active history record. This may be an intentional import.</p>
              <p v-else-if="issue.kind === 'missing-source'" class="text-amber-700 dark:text-amber-400">Keep the library file. It may be your last copy.</p>
              <p v-else-if="issue.kind === 'missing-link'" class="text-muted-foreground">Check the download before linking it again.</p>
            </div>
            <Button v-if="visible.length > limit" size="sm" variant="ghost" class="my-2" @click="limit += 50">Show more</Button>
          </div>
        </template>
      </template>
      <Button v-if="!loading" variant="outline" size="sm" class="justify-self-end" @click="scan"><RefreshCw /> Check again</Button>
    </DialogContent>
  </Dialog>
</template>
