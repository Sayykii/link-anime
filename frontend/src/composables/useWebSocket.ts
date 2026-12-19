import { ref, getCurrentScope, onScopeDispose } from 'vue'
import { resetReads } from '@/lib/transport'
import type { WSMessage } from '@/lib/types'

const connected = ref(false)
const reconnecting = ref(false)
const lastMessage = ref<WSMessage | null>(null)
const listeners = new Map<string, Set<(data: unknown) => void>>()
let socket: WebSocket | undefined
let retry: ReturnType<typeof setTimeout> | undefined
let deadline: ReturnType<typeof setTimeout> | undefined
let enabled = false
let attempts = 0
let lastSync = 0
let hiddenAt = 0

function emit(type: string, data?: unknown) {
  for (const listener of listeners.get(type) ?? []) listener(data)
}

function sync() {
  if (Date.now() - lastSync < 750) return
  lastSync = Date.now()
  resetReads()
  emit('resync')
}

function closeSocket() {
  clearTimeout(deadline)
  clearTimeout(retry)
  const previous = socket
  socket = undefined
  connected.value = false
  previous?.close()
}

function retryConnection() {
  closeSocket()
  if (!enabled) return
  reconnecting.value = true
  const delay = Math.min(30_000, 1000 * 2 ** Math.min(attempts++, 5))
  if (navigator.onLine !== false) retry = setTimeout(open, delay + Math.random() * 300)
}

function watchConnection(ms: number) {
  clearTimeout(deadline)
  deadline = setTimeout(retryConnection, ms)
}

function open() {
  if (!enabled || socket || navigator.onLine === false) return
  const protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:'
  let ws: WebSocket
  try {
    ws = new WebSocket(protocol + '//' + window.location.host + '/api/ws')
  } catch {
    retryConnection()
    return
  }
  socket = ws
  watchConnection(12_000)
  ws.onopen = () => {
    if (socket !== ws) return
    const returning = reconnecting.value
    connected.value = true
    reconnecting.value = false
    attempts = 0
    watchConnection(45_000)
    if (returning) sync()
  }
  ws.onmessage = event => {
    if (socket !== ws) return
    watchConnection(45_000)
    let msg: WSMessage
    try { msg = JSON.parse(event.data) }
    catch { return }
    if (!msg?.type || msg.type === 'heartbeat') return
    lastMessage.value = msg
    emit(msg.type, msg.data)
    emit('*', msg)
  }
  ws.onclose = ws.onerror = () => {
    if (socket === ws) retryConnection()
  }
}

function resume() {
  if (!enabled || document.hidden || navigator.onLine === false) return
  // Backgrounded mobile tabs may retain a socket with buffered, old frames.
  if (!connected.value || hiddenAt && Date.now() - hiddenAt > 15_000) {
    closeSocket()
    reconnecting.value = true
    open()
  }
  hiddenAt = 0
  sync()
}

function visibility() {
  if (document.hidden) hiddenAt = Date.now()
  else resume()
}

function restored(event: PageTransitionEvent) {
  if (event.persisted) resume()
}

function connect() {
  if (enabled) return
  enabled = true
  window.addEventListener('offline', retryConnection)
  window.addEventListener('online', resume)
  window.addEventListener('pageshow', restored)
  document.addEventListener('visibilitychange', visibility)
  if (navigator.onLine === false) reconnecting.value = true
  else open()
}

function disconnect() {
  enabled = false
  closeSocket()
  reconnecting.value = false
  lastMessage.value = null
  attempts = lastSync = hiddenAt = 0
  window.removeEventListener('offline', retryConnection)
  window.removeEventListener('online', resume)
  window.removeEventListener('pageshow', restored)
  document.removeEventListener('visibilitychange', visibility)
}

function on(type: string, callback: (data: unknown) => void) {
  if (!listeners.has(type)) listeners.set(type, new Set())
  listeners.get(type)!.add(callback)
  const off = () => { listeners.get(type)?.delete(callback) }
  if (getCurrentScope()) onScopeDispose(off)
  return off
}

export function useWebSocket() {
  return { connected, reconnecting, lastMessage, connect, disconnect, on }
}
