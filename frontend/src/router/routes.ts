import type { RouteRecordRaw } from 'vue-router'
import { dockerPages } from '@/utils/docker'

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
    path: '/general-settings',
    name: 'general-settings',
    component: () => import('@/views/GeneralSettingsView.vue'),
  },
  {
    path: '/ssh',
    name: 'ssh',
    component: () => import('@/views/SSHView.vue'),
  },
  {
    path: '/firewall',
    name: 'firewall',
    component: () => import('@/views/FirewallView.vue'),
  },
  {
    path: '/system-services',
    name: 'system-services',
    component: () => import('@/views/SystemServicesView.vue'),
  },
  {
    path: '/terminal',
    name: 'terminal',
    component: () => import('@/views/TerminalView.vue'),
  },
  {
    path: '/files',
    name: 'files',
    component: () => import('@/views/FileManagerView.vue'),
  },
  {
    path: '/disks',
    name: 'disks',
    component: () => import('@/views/DiskManagementView.vue'),
  },
  ...dockerPages.map(({ key, label }) => ({
    path: `/docker/${key}`,
    name: `docker-${key}`,
    component: () => import('@/views/DockerView.vue'),
    props: { kind: key, title: label },
  })),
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
    component: () => import('@/views/PanelUsersView.vue'),
  },
  {
    path: '/panel-management/audit',
    name: 'panel-audit',
    meta: { navigation: 'panel' },
    component: () => import('@/views/PanelAuditView.vue'),
  },
  {
    path: '/:pathMatch(.*)*',
    redirect: { name: 'dashboard' },
  },
]
