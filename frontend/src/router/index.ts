import { createRouter, createWebHistory } from 'vue-router'

const router = createRouter({
  history: createWebHistory(import.meta.env.BASE_URL),
  routes: [
    {
      path: '/login',
      name: 'login',
      component: () => import('@/views/LoginView.vue'),
      meta: { public: true },
    },
    {
      path: '/',
      name: 'dashboard',
      component: () => import('@/views/DashboardView.vue'),
    },
    {
      path: '/library',
      name: 'library',
      component: () => import('@/views/LibraryView.vue'),
    },
    {
      path: '/library/series/:id',
      name: 'series-detail',
      component: () => import('@/views/SeriesDetailView.vue'),
    },
    {
      path: '/link',
      name: 'link',
      component: () => import('@/views/LinkWizardView.vue'),
    },
    {
      path: '/downloads',
      name: 'downloads',
      component: () => import('@/views/DownloadsView.vue'),
    },
    {
      path: '/rss',
      name: 'rss',
      component: () => import('@/views/RSSView.vue'),
    },
    { path: '/quality', name: 'quality', component: () => import('@/views/QualityView.vue') },
    { path: '/missing', name: 'missing', component: () => import('@/views/MissingView.vue') },
    { path: '/repairs', name: 'repairs', component: () => import('@/views/RepairCenterView.vue') },
    { path: '/activity', name: 'activity', component: () => import('@/views/ActivityView.vue') },
    { path: '/tasks', name: 'tasks', component: () => import('@/views/TasksView.vue') },
    { path: '/system', name: 'system', component: () => import('@/views/SystemView.vue') },
    { path: '/backups', name: 'backups', component: () => import('@/views/BackupsView.vue') },
    {
      path: '/history',
      name: 'history',
      component: () => import('@/views/HistoryView.vue'),
    },
    {
      path: '/settings',
      name: 'settings',
      component: () => import('@/views/SettingsView.vue'),
    },
  ],
})

export default router
