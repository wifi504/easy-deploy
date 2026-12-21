import type { RouteRecordRaw } from 'vue-router'

export const routes: RouteRecordRaw[] = [
  {
    path: '/',
    redirect: { name: 'dashboard' },
  },
  {
    path: '/dashboard',
    name: 'dashboard',
    component: () => import('@/views/DashboardView.vue'),
  },
  {
    path: '/ssh',
    name: 'ssh',
    component: () => import('@/views/SSHView.vue'),
  },
  {
    path: '/personal-settings',
    name: 'personal-settings',
    meta: { navigation: 'personal' },
    component: () => import('@/views/SettingsPlaceholderView.vue'),
    props: { title: '个人设置' },
  },
  {
    path: '/panel-management',
    name: 'panel-management',
    meta: { navigation: 'panel' },
    component: () => import('@/views/SettingsPlaceholderView.vue'),
    props: { title: '面板管理' },
  },
  {
    path: '/:pathMatch(.*)*',
    redirect: { name: 'dashboard' },
  },
]
