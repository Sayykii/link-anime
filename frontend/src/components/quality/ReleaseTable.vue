<script setup lang="ts">
import { computed } from 'vue'
import { audioLabel, type Property, type Release } from '@/lib/release'
import { assess } from '@/lib/quality'
import { groupTier } from '@/lib/discovery'
import type { Guides, QualityProfile } from '@/lib/types'

const props = defineProps<{
  columns: { name: string; release: Release; size: string }[]
  profile: QualityProfile
  guides?: Guides
}>()
const rows: { name: string; key?: Property; read: (r: Release, size: string) => string | undefined }[] = [
  { name: 'Group', key: 'group', read: r => r.group },
  { name: 'Resolution', key: 'resolution', read: r => r.media.width && r.media.height ? r.media.width + ' × ' + r.media.height : r.lines ? r.lines + 'p' : undefined },
  { name: 'Video codec', key: 'codec', read: r => r.codec },
  { name: 'Bit depth', key: 'depth', read: r => r.depth ? r.depth + '-bit' : undefined },
  { name: 'Source', key: 'source', read: r => r.source },
  { name: 'Audio', key: 'audio', read: r => audioLabel(r) || (r.media.audioTracks ? r.media.audioTracks + ' tracks' : undefined) },
  { name: 'Subtitles', key: 'subtitles', read: r => r.subtitles.join(', ') || (r.media.subtitleTracks ? r.media.subtitleTracks + ' tracks' : undefined) },
  { name: 'Bitrate', key: 'bitrate', read: r => r.bitrate ? (r.bitrate / 1000000).toFixed(2) + ' Mb/s' + (r.media.videoRate ? ' (video)' : '') : undefined },
  { name: 'Size', read: (_,size) => size },
]
const columns = computed(() => props.columns.map(c => ({ ...c, fit: assess(c.release, props.profile) })))
const tiers = computed(() => columns.value.map(c => groupTier(c.release,props.guides)))
const hints = computed(() => columns.value.some(c => c.release.inferred.size))
</script>

<template>
  <div class="min-w-0 space-y-2">
    <div class="overflow-hidden rounded-lg border">
      <table class="w-full table-fixed text-left text-xs sm:text-sm">
        <thead class="bg-[#12263c] text-white">
          <tr>
            <th class="w-[32%] px-1.5 py-3 text-xs font-medium text-slate-300 sm:w-[25%] sm:px-4">Details</th>
            <th v-for="c in columns" :key="c.name" class="wrap-anywhere px-2 py-3 font-semibold sm:px-4">{{ c.name }}</th>
          </tr>
        </thead>
        <tbody class="divide-y">
          <tr v-if="tiers.some(Boolean)">
            <th scope="row" class="wrap-anywhere px-1.5 py-2 font-normal text-muted-foreground sm:px-4">TRaSH tier</th>
            <td v-for="(tier,index) in tiers" :key="index" class="border-l px-2 py-2 tabular-nums sm:px-4">
              <template v-if="tier">{{ tier.source }} tier {{ tier.number }}</template>
              <span v-else class="text-muted-foreground">Unknown</span>
            </td>
          </tr>
          <tr v-for="row in rows" :key="row.name" class="even:bg-muted/40">
            <th scope="row" class="wrap-anywhere px-1.5 py-2 font-normal text-muted-foreground sm:px-4">{{ row.name }}</th>
            <td v-for="c in columns" :key="c.name" class="border-l px-2 py-2 align-top wrap-anywhere tabular-nums sm:px-4">
              <template v-if="row.read(c.release,c.size)">{{ row.read(c.release,c.size) }}<sup v-if="row.key && c.release.inferred.has(row.key)" aria-label="inferred">*</sup></template>
              <span v-else class="text-muted-foreground">Unknown</span>
            </td>
          </tr>
          <tr class="bg-muted/40">
            <th scope="row" class="px-1.5 py-3 align-top font-medium sm:px-4">Profile</th>
            <td v-for="c in columns" :key="c.name" class="space-y-1 border-l px-2 py-3 align-top wrap-anywhere text-xs sm:px-4">
              <p v-for="reason in c.fit.reasons" :key="reason" class="text-amber-800 dark:text-amber-300">{{ reason }}</p>
              <p v-if="c.fit.unknown.length" class="text-muted-foreground">Check {{ c.fit.unknown.join(', ') }}</p>
              <p v-if="!c.fit.reasons.length && !c.fit.unknown.length" class="font-medium text-teal-700 dark:text-teal-300">Meets preferences</p>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
    <p v-if="hints" class="text-xs text-muted-foreground">* Inferred from the filename or release title. Verify the release before deciding.</p>
  </div>
</template>
