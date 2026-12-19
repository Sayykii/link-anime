import { computed, ref, watch } from 'vue'
import { defineStore } from 'pinia'
import { toast } from 'vue-sonner'
import { ApiError, useApi } from '@/composables/useApi'
import { useWebSocket } from '@/composables/useWebSocket'
import type { TorrentProgress, TorrentStatus } from '@/lib/types'
import { formatSize } from '@/lib/utils'

export const useTransfers = defineStore('transfers', () => {
  const api = useApi()
  const socket = useWebSocket()
  const torrents = ref<TorrentStatus[]>([])
  const status = ref<'checking' | 'unconfigured' | 'offline' | 'ready'>('checking')
  const loading = ref(false)
  const streaming = ref(false)
  let revision = 0
  let fallback: ReturnType<typeof setTimeout> | undefined
  const lastUpdate = ref<number>()
  function snapshot() {
    streaming.value = false
    clearTimeout(fallback)
    if (status.value === 'unconfigured') return
    fallback = setTimeout(() => {
      if (document.hidden) snapshot()
      else refresh()
    }, 15_000)
  }

  watch(socket.connected, online => {
    if (!online) snapshot()
  }, { flush: 'sync' })
  socket.on('resync', () => {
    snapshot()
    refresh()
  })

  const live = computed(() => socket.connected.value && streaming.value && status.value === 'ready')
  const active = computed(() => status.value !== 'ready' ? [] : torrents.value.filter(t =>
    t.progress < 1 && !/paused|stopped|error|missingFiles/i.test(t.state)
  ))
  const speed = computed(() => active.value.reduce((sum, t) => sum + t.dlSpeed, 0))
  const eta = computed(() => Math.max(0, ...active.value.map(t => t.eta)))
  const percent = computed(() => {
    const bytes = active.value.reduce((sum, t) => sum + t.size, 0)
    const received = active.value.reduce((sum, t) => sum + t.progress * t.size, 0)
    return bytes ? Math.round(received / bytes * 100) : 0
  })

  async function refresh() {
    const request = ++revision
    loading.value = true
    try {
      const current = await api.getQbitTorrents()
      if (request !== revision) return
      torrents.value = current
      lastUpdate.value = Date.now()
      status.value = 'ready'
      if (!streaming.value) snapshot()
    } catch (error) {
      if (request !== revision) return
      status.value = error instanceof ApiError && error.status === 400 ? 'unconfigured' : 'offline'
      if (status.value === 'unconfigured') {
        torrents.value = []
        lastUpdate.value = undefined
      }
      snapshot()
    } finally {
      if (request === revision) loading.value = false
    }
  }

  socket.on('torrent_progress', data => {
    const update = data as TorrentProgress
    revision++
    loading.value = false
    clearTimeout(fallback)
    fallback = setTimeout(() => {
      snapshot()
      if (!document.hidden) refresh()
    }, 15_000)
    lastUpdate.value = Date.now()
    streaming.value = true
    status.value = 'ready'
    torrents.value = update.torrents ?? []
    for (const t of update.completed ?? []) {
      toast.success('Download complete', { description: t.name + ' (' + formatSize(t.size) + ')' })
    }
  })
  socket.on('torrent_error', () => {
    revision++
    loading.value = false
    status.value = 'offline'
    snapshot()
  })

  function stop() {
    revision++
    socket.disconnect()
    clearTimeout(fallback)
    lastUpdate.value = undefined
    streaming.value = false
    torrents.value = []
    status.value = 'checking'
    loading.value = false
  }

  return { torrents, status, loading, live, lastUpdate, active, speed, eta, percent, refresh, stop }
})
