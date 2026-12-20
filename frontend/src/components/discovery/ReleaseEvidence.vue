<script setup lang="ts">
import { CheckCircle2, PackageOpen, TrendingDown, TrendingUp } from 'lucide-vue-next'
import type { Candidate } from '@/lib/discovery'

defineProps<{ row: Candidate; detail?: boolean }>()
</script>

<template>
  <div class="space-y-1 text-xs leading-[1.4] wrap-anywhere">
    <div class="flex flex-wrap items-center gap-x-3 gap-y-1 font-medium">
      <span v-if="row.recommended" class="inline-flex items-center gap-1 text-teal-800 dark:text-teal-300"><CheckCircle2 class="size-3.5" />Best match</span>
      <span v-else-if="row.suitable" class="text-muted-foreground">Alternative</span>
      <span v-if="row.blocked" class="text-muted-foreground">{{ row.blocked }}</span>
      <span v-if="row.identity.kind === 'pack'" class="inline-flex items-center gap-1 text-primary"><PackageOpen class="size-4" />Season pack</span>
      <span v-else-if="row.identity.kind === 'ambiguous' || row.identity.kind === 'wrong'" class="text-amber-800 dark:text-amber-300">{{ row.identity.reason }}</span>
      <span v-else-if="!row.recommended" class="text-muted-foreground">{{ row.identity.reason }}</span>
      <span v-if="row.current" class="font-medium">In library</span>
      <span v-if="row.change?.kind === 'upgrade'" class="inline-flex items-center gap-1 text-teal-800 dark:text-teal-300"><TrendingUp class="size-3.5" />Potential upgrade</span>
      <span v-else-if="row.change?.kind === 'downgrade'" class="inline-flex items-center gap-1 text-amber-800 dark:text-amber-300"><TrendingDown class="size-3.5" />Possible downgrade</span>
      <span v-else-if="row.change">{{ row.change.kind === 'unknown' ? 'Incomplete comparison' : 'Similar to current' }}</span>
      <a v-if="row.pick" :href="'https://seadex.moe/' + row.pick.anilist + '/'" class="text-primary underline-offset-2 hover:underline" target="_blank" rel="noopener noreferrer" title="Exact torrent hash on SeaDex">SeaDex {{ row.pick.best ? 'Best' : 'Alternative' }}</a>
      <span v-if="row.tier" title="TRaSH Guides group ranking">{{ row.tier.source }} tier {{ row.tier.number }}</span>
    </div>
    <p v-if="row.change?.reasons.length" class="text-muted-foreground">{{ row.change.reasons.join(' · ') }}</p>
    <p v-if="row.fit.reasons.length" class="text-amber-800 dark:text-amber-300">{{ row.fit.reasons.join(' · ') }}</p>
    <p v-if="row.fit.unknown.length" class="text-muted-foreground">Unknown {{ row.fit.unknown.join(', ') }}</p>
    <p v-else-if="row.recommended" class="text-muted-foreground"><template v-if="detail">{{ row.identity.reason }}. Meets your preferences. </template>{{ row.explanation }}.</p>
    <p v-if="row.warnings.length" class="text-amber-800 dark:text-amber-300">{{ row.warnings.join(' · ') }}</p>
    <p v-if="detail && row.pick" class="text-muted-foreground">Exact SeaDex hash for {{ row.pick.group }}{{ row.pick.dual ? ' · Dual audio' : '' }}. Check the episode coverage separately.</p>
  </div>
</template>
