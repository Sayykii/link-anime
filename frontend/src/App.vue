<script setup lang="ts">
import { onMounted, onUnmounted, ref, watch } from 'vue'
import { useRouter, useRoute } from 'vue-router'
import { useTransfers } from '@/stores/transfers'
import { useWebSocket } from '@/composables/useWebSocket'
import { useLibraryStore } from '@/stores/library'
import { useAuthStore } from '@/stores/auth'
import AppSidebar from '@/components/layout/AppSidebar.vue'
import CommandPalette from '@/components/CommandPalette.vue'
import { Toaster } from '@/components/ui/sonner'
import { Sheet, SheetContent, SheetTrigger, SheetTitle } from '@/components/ui/sheet'
import { Button } from '@/components/ui/button'
import { toast } from 'vue-sonner'
import { useTasks } from '@/stores/tasks'
import type { Task } from '@/lib/system'
import { Menu, ListChecks, WifiOff } from 'lucide-vue-next'

const auth = useAuthStore()
const transfers = useTransfers()
const library = useLibraryStore()
const socket = useWebSocket()
const tasks = useTasks()
const router = useRouter()
const route = useRoute()
const { reconnecting } = socket
function refreshShelf() {
  // Do not tear down an open file dialog or a quality comparison.
  // Active views refresh themselves, other views recheck on the next visit.
  if (route.name === 'library') library.load(false, true)
  else library.expire()
}
socket.on('resync', refreshShelf)
socket.on('tasks_changed', data => {
  const task = data as Task
  if (task.status !== 'completed' && task.status !== 'failed') return
  if (task.kind === 'sync' || task.kind === 'rescan' || task.kind === 'scan') {
    refreshShelf()
  }
})
socket.on('autolink_complete', refreshShelf)
socket.on('shoko_import', data => {
  if ((data as { queued: boolean }).queued) {
    toast.success('Shoko import queued', { id: 'shoko-import' })
  } else {
    toast.warning('Files linked, but Shoko couldn’t queue the import', {
      description: 'Check the Shoko connection and import permissions in Settings.',
      id: 'shoko-import',
    })
  }
})
socket.on('shoko_verified', data => {
  refreshShelf()
  const result = data as { failed: boolean; message: string }
  const notify = result.failed ? toast.warning : toast.success
  notify(result.failed ? 'Review Shoko matches' : 'Shoko matches verified', {
    description: result.message,
    id: 'shoko-import',
    action: { label: 'Review', onClick: () => router.push('/activity?tab=shoko') },
  })
})
watch(() => auth.authenticated, signedIn => {
  if (signedIn) {
    socket.connect()
    tasks.connect()
    transfers.refresh()
  } else {
    transfers.stop()
    tasks.stop()
    library.reset()
  }
}, { immediate: true })
const commandOpen = ref(false)
const mobileOpen = ref(false)

function handleKeydown(e: KeyboardEvent) {
  if ((e.metaKey || e.ctrlKey) && e.key === 'k') {
    if (!auth.authenticated) return
    e.preventDefault()
    commandOpen.value = !commandOpen.value
  }
}

onMounted(async () => {
  // Apply saved theme
  const saved = localStorage.getItem('theme')
  const prefersDark = window.matchMedia('(prefers-color-scheme: dark)').matches
  document.documentElement.classList.toggle('dark', saved === 'dark' || (!saved && prefersDark))

  document.addEventListener('keydown', handleKeydown)
  await auth.checkAuth()
})

onUnmounted(() => {
  document.removeEventListener('keydown', handleKeydown)
  tasks.stop()
  transfers.stop()
})

watch(() => auth.authenticated, (isAuth) => {
  if (!isAuth && !auth.checking && route.meta.public !== true) {
    router.push('/login')
  }
})

watch(() => auth.checking, (isChecking) => {
  if (!isChecking && !auth.authenticated && route.meta.public !== true) {
    router.push('/login')
  }
})

// Close mobile drawer and scroll to top on navigation
watch(() => route.path, () => {
  mobileOpen.value = false
  const main = document.querySelector('main')
  if (main) main.scrollTo({ top: 0 })
})
</script>

<template>
  <div v-if="auth.checking" class="flex h-screen items-center justify-center">
    <div class="text-muted-foreground">Loading...</div>
  </div>

  <div v-else-if="!auth.authenticated || route.meta.public" class="min-h-screen">
    <router-view v-slot="{ Component }">
      <Transition name="page" mode="out-in">
        <component :is="Component" :key="route.path" />
      </Transition>
    </router-view>
  </div>

  <div v-else class="flex h-dvh overflow-hidden">
    <!-- Desktop sidebar: hidden on mobile -->
    <div class="hidden md:block">
      <AppSidebar @open-command="commandOpen = true" />
    </div>

    <main class="min-w-0 flex-1 overflow-auto">
      <!-- Mobile header bar -->
      <div class="sticky top-0 z-20 flex items-center gap-3 border-b bg-background/80 backdrop-blur-sm p-3 md:hidden">
        <Sheet v-model:open="mobileOpen">
          <SheetTrigger as-child>
            <Button variant="ghost" aria-label="Open navigation" size="icon" class="h-9 w-9">
              <Menu class="h-5 w-5" />
            </Button>
          </SheetTrigger>
          <SheetContent side="left" class="w-64 max-w-[85vw] bg-sidebar p-0 text-sidebar-foreground [&>button]:top-2 [&>button]:right-2 [&>button]:grid [&>button]:size-11 [&>button]:place-items-center">
            <SheetTitle class="sr-only">Navigation</SheetTitle>
            <AppSidebar @navigate="mobileOpen = false" @open-command="commandOpen = true; mobileOpen = false" />
          </SheetContent>
        </Sheet>
        <span class="font-display text-lg tracking-wider uppercase">link-anime</span>
        <RouterLink v-if="tasks.active.length" to="/tasks" class="ml-auto inline-flex min-h-9 items-center gap-1.5 rounded-lg bg-primary/10 px-2.5 text-xs font-medium text-primary">
          <ListChecks class="size-4" /> {{ tasks.active.length }} {{ tasks.active.length === 1 ? 'task' : 'tasks' }}
        </RouterLink>
      </div>

      <div v-if="reconnecting" role="status" class="flex items-center gap-2 border-b bg-amber-500/10 px-4 py-2 text-sm sm:px-6">
        <WifiOff class="size-4 shrink-0" /> Reconnecting to live updates. Data may be out of date.
      </div>
      <div class="p-4 sm:p-6">
        <router-view v-slot="{ Component }">
          <Transition name="page" mode="out-in">
            <component :is="Component" :key="route.path" />
          </Transition>
        </router-view>
      </div>
    </main>
  </div>

  <CommandPalette v-model="commandOpen" />
  <Toaster richColors position="top-right" />
</template>
