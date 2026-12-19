<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { Archive, CalendarClock, CalendarDays, CheckCircle, CircleAlert, Download, Ellipsis, FileCheck2, Loader2, RotateCcw, Shield, Trash2 } from 'lucide-vue-next'
import { backupDate, backupKinds, type Backup } from '@/lib/backups'
import { formatSize } from '@/lib/utils'
import { Button } from '@/components/ui/button'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'

const props = defineProps<{ backups: Backup[]; zone: string; busy: string; verified: string }>()
defineEmits<{ preview: [backup: Backup]; verify: [backup: Backup]; delete: [backup: Backup]; download: [backup: Backup] }>()
const icons = { manual: Archive, migration: CalendarClock, scheduled: CalendarDays, rollback: RotateCcw, safety: Shield, invalid: CircleAlert }
const filter = ref('')
const visible = computed(() => filter.value ? props.backups.filter(b => b.kind === filter.value) : props.backups)
const limit = ref(15)
watch(filter, () => { limit.value = 15 })
watch(() => props.backups[0]?.id, id => {
  if (id && id === props.verified) filter.value = ''
})
</script>

<template>
  <div v-if="!backups.length" class="rounded-xl border bg-card px-5 py-9 text-center">
    <Archive class="mx-auto mb-2 size-7 text-muted-foreground" />
    <p class="font-medium">No backups yet</p>
    <p class="mt-1 text-sm text-muted-foreground">Select Back up now to save your first copy.</p>
  </div>
  <div v-else class="space-y-3">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <select v-model="filter" class="filter-select min-w-0 text-sm" aria-label="Filter backups">
        <option value="">All backups</option>
        <option v-for="(label, kind) in backupKinds" :key="kind" :value="kind">{{ label }}</option>
      </select>
      <span class="text-xs text-muted-foreground">{{ visible.length }} {{ visible.length === 1 ? 'copy' : 'copies' }}</span>
    </div>
    <div class="divide-y overflow-hidden rounded-xl border bg-card">
      <p v-if="!visible.length" class="p-6 text-center text-sm text-muted-foreground">No backups of this type.</p>
      <article v-for="b in visible.slice(0, limit)" :key="b.id" class="flex flex-wrap items-center gap-x-3 gap-y-2 px-3 py-3.5 sm:px-4">
        <div class="flex min-w-0 flex-1 basis-64 gap-3">
          <component :is="icons[b.kind]" class="mt-0.5 size-5 shrink-0" :class="b.problem ? 'text-amber-700 dark:text-amber-300' : 'text-primary'" />
          <div class="min-w-0 space-y-1">
            <time class="block text-sm font-semibold tabular-nums" :datetime="b.created">{{ backupDate(b.created, zone) }}</time>
            <p class="text-xs leading-5 text-muted-foreground wrap-anywhere">{{ b.reason || backupKinds[b.kind] }}</p>
            <p class="flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-muted-foreground">
              <span>{{ formatSize(b.bytes) }}</span>
              <code v-if="b.version" class="rounded bg-muted px-1.5 py-0.5 text-[11px] wrap-anywhere" title="App image">{{ b.version }}</code>
              <span v-if="verified === b.id" class="inline-flex items-center gap-1 text-teal-700 dark:text-teal-300"><CheckCircle class="size-3.5" /> Verified</span>
            </p>
            <p v-if="b.problem" role="alert" class="text-xs font-medium text-destructive">{{ b.problem }}</p>
          </div>
        </div>
        <div class="ml-auto flex flex-wrap items-center gap-1">
          <Button size="sm" variant="outline" class="h-10" :disabled="!!busy || !!b.problem" @click="$emit('preview', b)">
            <Loader2 v-if="busy === b.id" class="animate-spin" /> Review restore
          </Button>
          <Button size="icon" variant="ghost" class="size-10" :aria-label="'Download backup from ' + backupDate(b.created, zone)" title="Download backup"
            :disabled="!!busy || b.kind === 'invalid'" @click="$emit('download', b)"><Download /></Button>
          <DropdownMenu>
            <DropdownMenuTrigger as-child>
              <Button size="icon" variant="ghost" class="size-10" :disabled="!!busy" :aria-label="'More actions for ' + backupDate(b.created, zone)"><Ellipsis /></Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end" :collision-padding="8" class="w-48">
              <DropdownMenuItem class="py-2.5" @select="$emit('verify', b)"><FileCheck2 /> Verify backup</DropdownMenuItem>
              <DropdownMenuItem class="py-2.5 text-destructive" @select="$emit('delete', b)"><Trash2 /> Delete backup</DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
        </div>
      </article>
    </div>
    <Button v-if="visible.length > limit" size="sm" variant="outline" @click="limit += 15">More backups ({{ limit }}/{{ visible.length }})</Button>
  </div>
</template>
