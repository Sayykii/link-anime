<script setup lang="ts">
import { computed } from 'vue'
import { Link2, ScanSearch, Wrench } from 'lucide-vue-next'
import ReleaseLinks from '@/components/quality/ReleaseLinks.vue'
import type { ShokoReview } from '@/lib/types'
import ReleaseLine from '@/components/quality/ReleaseLine.vue'
import { fileRelease } from '@/lib/release'
import { formatSize } from '@/lib/utils'
import { fileLabels } from '@/lib/history'
import { episodeLabel, shokoLabels } from '@/lib/repairs'
import { problem } from '@/lib/collection'
import { Button } from '@/components/ui/button'

const props = defineProps<{ file: ShokoReview; showMatches?: boolean }>()
defineEmits<{ review: [file: ShokoReview] }>()
const release = computed(() => fileRelease(props.file))
const filename = computed(() => props.file.path.split(/[\\/]/).pop())
</script>

<template>
  <article class="min-w-0 space-y-2 py-4 text-sm">
    <div class="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs">
      <span v-if="!file.linkStatus" class="text-muted-foreground">Shoko location only</span>
      <span v-else class="inline-flex items-center gap-1 font-medium" :class="file.linkStatus === 'linked' ? 'text-emerald-700 dark:text-emerald-400' : 'text-muted-foreground'">
        <Link2 v-if="file.linkStatus === 'linked'" class="size-4" /> {{ fileLabels[file.linkStatus] }}
      </span>
      <span :class="problem(file) ? 'font-medium text-amber-700 dark:text-amber-400' : 'text-muted-foreground'">{{ shokoLabels[file.status] }}</span>
      <span v-if="file.reviewed" class="text-teal-700 dark:text-teal-300">Versions reviewed</span>
      <span v-else-if="file.duplicates?.length" class="font-medium text-amber-700 dark:text-amber-400">Duplicate episode</span>
      <span v-if="file.size" class="text-muted-foreground">{{ formatSize(file.size) }}</span>
      <span v-if="file.id" class="text-muted-foreground">Shoko #{{ file.id }}</span>
    </div>
    <h4 class="wrap-anywhere font-medium">{{ filename }}</h4>
    <ReleaseLine :release="release" />
    <p v-if="release.inferred.size" class="text-xs text-muted-foreground">* Inferred from filename</p>
    <dl class="grid min-w-0 grid-cols-[auto_1fr] gap-x-3 gap-y-1 text-xs">
      <dt class="text-muted-foreground">{{ file.linkStatus ? 'Library' : 'Shoko' }}</dt><dd class="min-w-0 wrap-anywhere">{{ file.path }}</dd>
      <template v-if="file.source">
        <dt class="text-muted-foreground">Download</dt><dd class="min-w-0 wrap-anywhere">{{ file.source }}</dd>
      </template>
      <template v-if="showMatches || file.matches.length > 1">
        <template v-for="match in file.matches" :key="match.episode">
          <dt class="text-muted-foreground">Match</dt><dd class="min-w-0 wrap-anywhere">{{ episodeLabel(match) }}</dd>
        </template>
      </template>
      <template v-for="other in file.duplicates" :key="other">
        <dt class="text-amber-700 dark:text-amber-400">Also at</dt><dd class="min-w-0 wrap-anywhere">{{ other }}</dd>
      </template>
    </dl>
    <p v-if="file.status === 'different' && file.expected" class="text-xs">Expected {{ file.expected }} for this folder.</p>
    <p v-if="file.filenameSeason != null && !file.seasonConfirmed" class="text-xs">The filename suggests season {{ file.filenameSeason }}. Check the folder numbering.</p>
    <div class="flex flex-wrap gap-2">
      <ReleaseLinks :file="file" />
      <Button v-if="file.id && file.revision && file.status !== 'ignored'" size="sm" variant="outline" @click="$emit('review', file)">
        <ScanSearch /> {{ file.status === 'unrecognized' ? 'Identify file' : 'Review match' }}
      </Button>
      <Button v-if="file.linkId" as-child size="sm" variant="outline">
        <RouterLink :to="{ path: '/repairs', query: { file: file.linkId } }"><Wrench /> Review link</RouterLink>
      </Button>
      <Button v-if="['not-found', 'size-mismatch', 'ambiguous'].includes(file.status)" as-child size="sm" variant="outline">
        <RouterLink to="/activity?tab=shoko">Check import</RouterLink>
      </Button>
    </div>
  </article>
</template>
