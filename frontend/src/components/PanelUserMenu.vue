<template>
  <a-dropdown trigger="click" :position="position" @select="select">
    <a-button type="text" class="min-w-0" :title="username" aria-haspopup="menu">
      <template #icon>
        <icon-user />
      </template>
      <span class="inline-flex min-w-0 items-center gap-2 align-middle">
        <span class="max-w-24 truncate">{{ username }}</span>
        <icon-down class="shrink-0" />
      </span>
    </a-button>
    <template #content>
      <a-doption value="personal-settings">
        <template #icon>
          <icon-user />
        </template>
        个人设置
      </a-doption>
      <a-doption value="panel-management">
        <template #icon>
          <icon-settings />
        </template>
        面板管理
      </a-doption>
      <a-doption value="logout">
        <template #icon>
          <icon-export />
        </template>
        退出登录
      </a-doption>
    </template>
  </a-dropdown>
</template>

<script setup lang="ts">
import { IconDown, IconExport, IconSettings, IconUser } from '@arco-design/web-vue/es/icon'
import { useRouter } from 'vue-router'

withDefaults(defineProps<{ username: string, position?: 'br' | 'tr' }>(), { position: 'br' })
const emit = defineEmits<{ logout: [], navigate: [] }>()
const router = useRouter()

function select(value: unknown) {
  if (value === 'logout') {
    emit('logout')
  }
  else if (value === 'personal-settings' || value === 'panel-management') {
    emit('navigate')
    void router.push({ name: value })
  }
}
</script>
