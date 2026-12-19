import { onUnmounted, ref, shallowRef } from 'vue'
import { useApi } from './useApi'
import type { Guides } from '@/lib/types'

// Each search and quality view owns its lookup. A late refresh must not
// put another series' recommendations on the screen.
export function useGuides(lookup: () => { anidb?: number; hashes?: string[] }) {
  const api = useApi()
  const guides = shallowRef<Guides>()
  const guideError = ref('')
  const guideBusy = ref(false)
  let revision = 0
  let timer: ReturnType<typeof setTimeout> | undefined

  function resetGuides() {
    revision++
    clearTimeout(timer)
    guides.value = undefined
    guideBusy.value = false
    guideError.value = ''
  }

  async function loadGuides(refresh = false) {
    const key = ++revision
    clearTimeout(timer)
    guideBusy.value = true
    guideError.value = ''
    try {
      const { anidb, hashes } = lookup()
      const data = await api.guides(hashes ?? [], anidb, refresh)
      if (key !== revision) return
      guides.value = data
      if (data.refreshing) timer = setTimeout(() => loadGuides(), 2500)
    } catch (e) {
      if (key === revision) guideError.value = e instanceof Error ? e.message : 'Could not read release guides.'
    } finally {
      if (key === revision) guideBusy.value = false
    }
  }

  onUnmounted(resetGuides)
  return { guides, guideError, guideBusy, resetGuides, loadGuides }
}
