<template>
  <nav :aria-label="menu.label">
    <a-menu v-model:open-keys="openKeys" :selected-keys="[String(route.name)]" @menu-item-click="navigate">
      <a-menu-item v-if="menu !== mainMenu" key="dashboard">
        <template #icon>
          <icon-arrow-left />
        </template>
        返回主面板
      </a-menu-item>
      <a-menu-item v-for="item in menu.items" :key="item.name">
        <template #icon>
          <component :is="item.icon" />
        </template>
        {{ item.label }}
      </a-menu-item>
      <a-sub-menu v-if="menu === mainMenu" key="server-management" title="服务器管理">
        <template #icon>
          <icon-storage />
        </template>
        <a-menu-item v-for="item in serverItems" :key="item.name">
          <template #icon>
            <component :is="item.icon" />
          </template>
          {{ item.label }}
        </a-menu-item>
      </a-sub-menu>
      <a-sub-menu v-if="menu === mainMenu" key="docker-management" title="Docker 管理">
        <template #icon>
          <icon-storage />
        </template>
        <a-menu-item v-for="item in dockerPages" :key="`docker-${item.key}`">
          <template #icon>
            <component :is="dockerIcons[item.key]" />
          </template>
          {{ item.label }}
        </a-menu-item>
      </a-sub-menu>
    </a-menu>
  </nav>
</template>

<script setup lang="ts">
import { IconApps, IconArchive, IconArrowLeft, IconCodeSquare, IconDashboard, IconFile, IconLayers, IconSafe, IconSettings, IconShareInternal, IconStorage, IconUser, IconUserGroup } from '@arco-design/web-vue/es/icon'
import { computed, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { dockerPages } from '@/utils/docker'

const emit = defineEmits<{ navigate: [] }>()
const route = useRoute()
const router = useRouter()

const mainMenu = {
  label: '主面板导航',
  items: [
    { name: 'dashboard', label: 'Dashboard', icon: IconDashboard },
  ],
}
const serverItems = [
  { name: 'general-settings', label: '通用设置', icon: IconSettings },
  { name: 'ssh', label: 'SSH / 系统用户管理', icon: IconCodeSquare },
  { name: 'firewall', label: '防火墙管理', icon: IconSafe },
  { name: 'system-services', label: '系统服务管理', icon: IconSettings },
  { name: 'terminal', label: '终端', icon: IconCodeSquare },
  { name: 'files', label: '文件管理', icon: IconFile },
  { name: 'disks', label: '磁盘管理', icon: IconStorage },
]
const dockerIcons = {
  containers: IconApps,
  compose: IconCodeSquare,
  images: IconLayers,
  networks: IconShareInternal,
  volumes: IconStorage,
  repositories: IconArchive,
  settings: IconSettings,
}

const openKeys = ref<string[]>([])
watch(() => route.name, (name) => {
  const group = serverItems.some(item => item.name === name)
    ? 'server-management'
    : dockerPages.some(item => `docker-${item.key}` === name)
      ? 'docker-management'
      : ''
  if (group && !openKeys.value.includes(group))
    openKeys.value = [...openKeys.value, group]
}, { immediate: true })

const personalMenu = {
  label: '个人设置导航',
  items: [
    { name: 'personal-settings', label: '个人设置', icon: IconUser },
  ],
}
const panelMenu = {
  label: '面板管理导航',
  items: [
    { name: 'panel-management', label: '面板用户', icon: IconUserGroup },
    { name: 'panel-audit', label: '审计日志', icon: IconFile },
  ],
}

const menu = computed(() => {
  switch (route.meta.navigation) {
    case 'personal': return personalMenu
    case 'panel': return panelMenu
    default: return mainMenu
  }
})

function navigate(name: string) {
  emit('navigate')
  return router.push({ name })
}
</script>
