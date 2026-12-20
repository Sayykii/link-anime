import { computed, nextTick, onMounted, onUnmounted, ref, shallowRef, watch } from 'vue'
import { useDownloadQueue } from '@/stores/downloadQueue'
import { fillGaps, seasonSearch } from '@/lib/episodeSearch'
import {
  chooseEpisodes,
  episodeRange,
  gapQueries,
  groupName,
  planEpisodes,
  queueLimit,
  sizeTotal,
  summarizeEpisodes,
  type Choice,
  type EpisodePlan,
  type EpisodeSlot,
} from '@/lib/season'
import type { SearchContext } from '@/lib/discovery'
import type { NyaaResult } from '@/lib/types'

export interface SeasonProps {
  slots?: EpisodeSlot[]
  context: SearchContext
  results: NyaaResult[]
  initial?: number
  searched: string
  searchMore: (term: string, slots: EpisodeSlot[], signal: AbortSignal) => Promise<void>
  paused: boolean
  checkingGuides: boolean
}

export function useSeasonPicker(props: SeasonProps) {
  const queue = useDownloadQueue()
  const seasons = computed(() => [...new Set(props.slots?.map((s) => s.season ?? 0))])
  const requested = props.initial ?? props.context.target.season
  const firstMissing = props.slots?.find((s) => !s.owned && !s.upcoming && !s.reason)
  const season = ref(
    requested != null && seasons.value.includes(requested)
      ? requested
      : firstMissing
        ? (firstMissing.season ?? 0)
        : (seasons.value[0] ?? 0)
  )
  const group = ref('')
  const manual = shallowRef<EpisodeSlot[]>([])
  const page = ref(0)
  const overrides = ref(new Map<string, string>())
  const focus = ref('')
  const details = ref(false)
  const sending = ref(false)
  const searching = ref(false)
  const searchTerm = ref('')
  const searchError = ref('')
  const seen = ref(new Set([props.searched]))
  let controller: AbortController | undefined

  const seasonSlots = computed(() => props.slots?.filter((s) => (s.season ?? 0) === season.value) ?? manual.value)
  const visible = computed(() => seasonSlots.value.slice(page.value * queueLimit, (page.value + 1) * queueLimit))
  const plan = computed(() => planEpisodes(visible.value, props.results, props.context))
  const groups = computed(() => {
    const names = new Map<string, string>()
    for (const item of plan.value)
      for (const row of item.choices) {
        const name = groupName(row)
        if (row.release.group) names.set(name.toLowerCase(), name)
      }
    if (group.value) names.set(group.value.toLowerCase(), group.value)
    return [...names.values()].sort((a, b) => a.localeCompare(b))
  })
  const chosen = computed(() => chooseEpisodes(plan.value, group.value, overrides.value))
  const selected = computed(() => new Map(chosen.value.map((c) => [c.slot.key, c.row])))
  const size = computed(() => sizeTotal(chosen.value.map((c) => c.row.result.size)))
  const breakdown = computed(() => {
    const items = new Map<string, Choice[]>()
    for (const choice of chosen.value) {
      const name = groupName(choice.row).toLowerCase()
      if (!items.has(name)) items.set(name, [])
      items.get(name)!.push(choice)
    }
    return [...items.values()].map((list) => ({
      name: groupName(list[0]!.row),
      count: list.length,
      numbers: summarizeEpisodes(list.map((c) => c.slot.number)),
      size: sizeTotal(list.map((c) => c.row.result.size)),
    }))
  })
  const needsGroup = (item: EpisodePlan) =>
    !!group.value &&
    item.status === 'ready' &&
    !item.choices.some((c) => groupName(c).toLowerCase() === group.value.toLowerCase())
  const gaps = computed(() =>
    plan.value.filter((item) => item.status === 'review' || item.status === 'missing' || needsGroup(item))
  )
  const current = computed(() => plan.value.find((item) => item.slot.key === focus.value))
  const queries = computed(() => {
    if (props.context.unchecked || props.paused) return []
    return gapQueries(
      gaps.value.filter((item) => !overrides.value.has(item.slot.key)),
      group.value,
      props.searched
    )
  })
  const remaining = computed(() => queries.value.filter((q) => !seen.value.has(q)).length)

  function toggle(item: EpisodePlan) {
    const key = item.slot.key
    if (item.status !== 'ready' || (needsGroup(item) && !selected.value.has(key))) {
      focus.value = focus.value === key ? '' : key
    } else if (selected.value.has(key)) overrides.value.set(key, '')
    else overrides.value.delete(key)
  }
  function toggleAll() {
    overrides.value = chosen.value.length ? new Map(plan.value.map((p) => [p.slot.key, ''])) : new Map()
  }

  function stop() {
    controller?.abort()
    controller = undefined
    searching.value = false
    searchTerm.value = ''
  }
  async function search(single?: EpisodePlan) {
    if (searching.value || props.context.unchecked || props.paused) return
    const active = new AbortController()
    controller = active
    searching.value = true
    searchError.value = ''
    const load = async (q: string) => {
      searchTerm.value = q
      await props.searchMore(q, visible.value, active.signal)
      await nextTick()
    }
    try {
      if (single) {
        const q = gapQueries([single], group.value, props.searched)[0]
        if (q) {
          await load(q)
          if (!active.signal.aborted) seen.value.add(q)
        }
        return
      }
      const seasonTitle = visible.value[0] && seasonSearch(visible.value[0].target)?.broad
      const broad = seasonTitle ?? props.context.target.name
      const terms = () => {
        if (!queries.value.length) return []
        return seasonTitle || props.context.target.number || props.context.target.seasonal
          ? [broad, ...queries.value]
          : queries.value
      }
      await fillGaps(terms, seen.value, load, active.signal)
    } catch (e) {
      if (!active.signal.aborted) searchError.value = e instanceof Error ? e.message : 'Could not finish searching.'
    } finally {
      if (controller === active) stop()
    }
  }

  function reset() {
    stop()
    focus.value = group.value = searchError.value = ''
    overrides.value.clear()
    details.value = false
    search()
  }
  function findRange(s: number | undefined, from: number, to: number) {
    manual.value = episodeRange(props.context.target, s, from, to)
    reset()
  }
  function changePage(next: number) {
    page.value = next
    reset()
  }
  function changeGroup() {
    overrides.value = new Map([...overrides.value].filter(([, hash]) => !hash))
    focus.value = ''
    if (!searching.value && remaining.value) search()
  }
  async function submit() {
    if (!chosen.value.length || sending.value || searching.value || props.context.unchecked || props.checkingGuides)
      return
    sending.value = true
    const frozen = chosen.value
    if (await queue.add(frozen)) {
      // A retry is always explicit, even after a transfer drops out of view.
      for (const choice of frozen) overrides.value.set(choice.slot.key, '')
      focus.value = ''
    }
    sending.value = false
  }

  watch(season, () => changePage(0))
  watch(
    () => props.paused || props.context.unchecked,
    (paused) => {
      if (paused) stop()
    }
  )
  onMounted(() => {
    if (!props.slots) return
    const start = seasonSlots.value.findIndex((s) => !s.owned && !s.upcoming && !s.reason)
    if (start > 0) page.value = Math.floor(start / queueLimit)
    search()
  })
  onUnmounted(stop)
  return {
    seasons,
    season,
    group,
    groups,
    page,
    seasonSlots,
    visible,
    plan,
    chosen,
    selected,
    breakdown,
    size,
    current,
    focus,
    details,
    overrides,
    gaps,
    needsGroup,
    toggle,
    toggleAll,
    sending,
    searching,
    searchTerm,
    searchError,
    remaining,
    stop,
    search,
    findRange,
    changePage,
    changeGroup,
    submit,
  }
}
