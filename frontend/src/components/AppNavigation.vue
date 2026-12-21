<template>
  <nav :aria-label="menu.label">
    <a-menu :selected-keys="[String(route.name)]" @menu-item-click="navigate">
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
    </a-menu>
  </nav>
</template>

<script setup lang="ts">
import { IconArrowLeft, IconCodeSquare, IconDashboard, IconFile, IconSafe, IconSettings, IconUser, IconUserGroup } from '@arco-design/web-vue/es/icon'
import { computed } from 'vue'
import { useRoute, useRouter } from 'vue-router'

const emit = defineEmits<{ navigate: [] }>()
const route = useRoute()
const router = useRouter()

const mainMenu = {
  label: '主面板导航',
  items: [
    { name: 'dashboard', label: 'Dashboard', icon: IconDashboard },
    { name: 'ssh', label: 'SSH / 系统用户管理', icon: IconCodeSquare },
    { name: 'firewall', label: '防火墙管理', icon: IconSafe },
    { name: 'system-services', label: '系统服务管理', icon: IconSettings },
  ],
}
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
