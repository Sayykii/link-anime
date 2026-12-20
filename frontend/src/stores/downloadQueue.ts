import { computed, ref, shallowRef } from 'vue'
import { defineStore } from 'pinia'
import { toast } from 'vue-sonner'
import { useApi } from '@/composables/useApi'
import { useWebSocket } from '@/composables/useWebSocket'
import { batchRequest, batchStats, reservations, type DownloadBatch } from '@/lib/downloadQueue'
import type { Choice } from '@/lib/season'
import { useTransfers } from './transfers'

export const useDownloadQueue = defineStore('downloadQueue', () => {
  const api = useApi()
  const transfers = useTransfers()
  const batches = shallowRef<DownloadBatch[]>([])
  const error = ref('')
  const open = ref(false)
  const expanded = ref('')
  const pending = ref(new Map<string, string>())
  const retrying = ref(new Set<string>())
  const now = ref(Date.now())
  const held = computed(() => {
    const held = reservations(batches.value, now.value)
    for (const [hash, title] of pending.value) held.set(hash, { title, label: 'Adding to queue…' })
    return held
  })
  let timer: ReturnType<typeof setTimeout> | undefined
  let connected = false
  let revision = 0
  let session = 0
  function schedule(ms: number) {
    clearTimeout(timer)
    if (!connected) return
    timer = setTimeout(() => (document.hidden ? schedule(10_000) : refresh()), ms)
  }

  function show(id: string) {
    expanded.value = id
    open.value = true
  }

  async function refresh() {
    if (!connected) return
    clearTimeout(timer)
    const key = ++revision
    try {
      const data = await api.downloadQueue()
      if (key !== revision) return
      const previous = new Set(batches.value.filter((b) => b.running).map((b) => b.id))
      batches.value = data
      error.value = ''
      now.value = Date.now()
      const completed = data.filter((b) => previous.has(b.id) && !b.running)
      if (completed.length) {
        transfers.refresh()
        for (const batch of completed) {
          const { failed, unknown, skipped, added } = batchStats(batch)
          if (open.value) continue
          if (failed || unknown || skipped) {
            toast.warning(batch.name + ' · Check download queue', {
              description:
                batch.items.length === 1
                  ? batch.items[0]?.message
                  : added + ' added · ' + skipped + ' skipped · ' + failed + ' failed · ' + unknown + ' to check',
              action: { label: 'Details', onClick: () => show(batch.id) },
            })
          } else if (added === 1) toast.success('Added to qBittorrent', { description: batch.items[0]?.title })
          else toast.success(batch.name + ' · ' + added + ' downloads added')
        }
      }
      if (data.some((b) => b.running)) schedule(1000)
      else if (held.value.size) schedule(15_000)
    } catch (e) {
      if (key !== revision) return
      error.value = e instanceof Error ? e.message : 'Queue unavailable.'
      schedule(10_000)
    }
  }

  async function submit(action: () => Promise<DownloadBatch>, reveal: boolean) {
    const key = session
    try {
      const batch = await action()
      if (key !== session) return false
      revision++
      batches.value = [batch, ...batches.value.filter((b) => b.id !== batch.id)]
      now.value = Date.now()
      error.value = ''
      if (reveal) show(batch.id)
      schedule(200)
      return true
    } catch (e) {
      if (key === session) {
        toast.error(e instanceof Error ? e.message : 'Could not submit downloads.')
        refresh()
      }
      return false
    }
  }

  async function add(choices: Choice[], reveal = true) {
    if (transfers.status !== 'ready' || choices.some((c) => held.value.has(c.row.hash))) return false
    try {
      const input = batchRequest(choices)
      for (const item of input.items) pending.value.set(item.infoHash, item.title)
      return await submit(() => api.queueDownloads(input), reveal)
    } catch (e) {
      toast.error(e instanceof Error ? e.message : 'Could not prepare downloads.')
      return false
    } finally {
      for (const c of choices) pending.value.delete(c.row.hash)
    }
  }
  async function retry(batch: DownloadBatch) {
    if (retrying.value.has(batch.id) || batch.running || !batchStats(batch).failed) return
    retrying.value.add(batch.id)
    try {
      await submit(() => api.retryDownloads(batch.id, batch.attempt), true)
    } finally {
      retrying.value.delete(batch.id)
    }
  }
  function connect() {
    connected = true
    refresh()
  }
  function stop() {
    session++
    revision++
    connected = false
    clearTimeout(timer)
    open.value = false
    batches.value = []
    expanded.value = error.value = ''
    pending.value.clear()
    retrying.value.clear()
  }
  useWebSocket().on('resync', refresh)
  return { connect, stop, add, retry, refresh, held, batches, open, expanded, error, retrying, pending }
})
