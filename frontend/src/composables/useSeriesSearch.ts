import { ref, watch, type Ref } from 'vue'
import { useApi } from './useApi'
import type { ShokoSeries } from '@/lib/types'

// Query Shoko's title index (including aliases), independent of browse pagination.
export function useSeriesSearch(query: Ref<string>) {
  const api = useApi()
  const results = ref<ShokoSeries[]>([])
  const searching = ref(false)
  const failed = ref(false)
  watch(query, (value, _, onCleanup) => {
    failed.value = false
    results.value = []
    searching.value = !!value
    if (!value) return

    let stale = false
    const timer = setTimeout(async () => {
      try {
        const matches = await api.shokoSeriesSearch(value)
        if (!stale) results.value = matches
      } catch {
        if (!stale) failed.value = true
      } finally {
        if (!stale) searching.value = false
      }
    }, 250)
    onCleanup(() => {
      stale = true
      clearTimeout(timer)
    })
  }, { immediate: true })
  return { results, searching, failed }
}
