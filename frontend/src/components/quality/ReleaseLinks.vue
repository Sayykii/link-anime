<script setup lang="ts">
import { BadgeCheck } from 'lucide-vue-next'
import type { ShokoReview } from '@/lib/types'
import { Button } from '@/components/ui/button'

defineProps<{ file: ShokoReview }>()
</script>

<template>
  <template v-if="file.status === 'recognized'">
    <Button v-for="match in file.matches" :key="match.episode" as-child size="sm" variant="outline">
      <RouterLink :to="{ path: '/quality', query: { series: match.series, episode: match.episode } }">
        <BadgeCheck />{{ file.duplicates?.length ? 'Compare releases' : 'Release details' }}{{ file.matches.length > 1 ? ' · ' + (match.number ?? match.episode) : '' }}
      </RouterLink>
    </Button>
  </template>
</template>
