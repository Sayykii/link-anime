import { computed, ref, shallowRef, watch } from 'vue'
import { defineStore } from 'pinia'
import { useApi } from '@/composables/useApi'
import { useWebSocket } from '@/composables/useWebSocket'
import { isActive, orderedTasks, type Task, type TaskKind } from '@/lib/system'

export const useTasks = defineStore('tasks', () => {
  const api = useApi()
  const socket = useWebSocket()
  const items = shallowRef<Task[]>([])
  const error = ref('')
  const loading = ref(false)
  const active = computed(() => orderedTasks(items.value))
  const recent = computed(() => items.value.filter(item => !isActive(item)))
  let timer: ReturnType<typeof setTimeout> | undefined
  let revision = 0
  let enabled = false
  let changed = false

  function schedule(delay: number) {
    clearTimeout(timer)
    if (!enabled) return
    timer = setTimeout(() => {
      if (document.hidden) schedule(10_000)
      else refresh()
    }, delay)
  }

  async function refresh() {
    if (!enabled) return
    clearTimeout(timer)
    changed = false
    const current = ++revision
    loading.value = true
    try {
      const tasks = await api.tasks()
      if (current !== revision) return
      items.value = tasks
      error.value = ''
    } catch (e) {
      if (current === revision) error.value = e instanceof Error ? e.message : 'Tasks unavailable.'
    } finally {
      if (current === revision) {
        loading.value = false
        if (changed) schedule(120)
        else if (error.value) schedule(10_000)
        else if (active.value.length) schedule(1500)
        else if (!socket.connected.value) schedule(30_000)
      }
    }
  }

  function accept(task: Task) {
    if (!enabled) return task
    revision++
    loading.value = false
    items.value = [task, ...items.value.filter(t => t.id !== task.id)]
    schedule(150)
    return task
  }
  async function start(kind: TaskKind, target?: string) {
    return accept(await api.startTask(kind, target))
  }
  async function cancel(id: string) {
    return accept(await api.cancelTask(id))
  }
  async function retry(id: string) {
    return accept(await api.retryTask(id))
  }

  function connect() {
    enabled = true
    refresh()
  }
  function stop() {
    enabled = false
    revision++
    clearTimeout(timer)
    items.value = []
    error.value = ''
    loading.value = false
  }
  socket.on('resync', refresh)
  socket.on('tasks_changed', () => {
    if (loading.value) changed = true
    else schedule(120)
  })
  watch(socket.connected, online => {
    if (!online && !active.value.length && !loading.value) schedule(30_000)
  })
  return { items, active, recent, error, loading, refresh, connect, stop, start, cancel, retry }
})
