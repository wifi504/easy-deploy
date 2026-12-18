<template>
  <nav aria-label="后台导航">
    <a-menu :selected-keys="[String(route.name)]" @menu-item-click="navigate">
      <a-menu-item key="dashboard">
        Dashboard
      </a-menu-item>
      <a-menu-item key="ssh">
        SSH / 系统账号管理
      </a-menu-item>
    </a-menu>
  </nav>
</template>

<script setup lang="ts">
import { useRoute, useRouter } from 'vue-router'

const emit = defineEmits<{ navigate: [] }>()
const route = useRoute()
const router = useRouter()

function navigate(name: string) {
  emit('navigate')
  return router.push({ name })
}
</script>
