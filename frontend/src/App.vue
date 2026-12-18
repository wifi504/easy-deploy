<template>
  <a-scrollbar v-if="loading || error" outer-class="h-dvh" class="h-full overflow-auto bg-canvas">
    <main class="box-border grid min-h-full place-items-center p-4">
      <a-spin v-if="loading" aria-label="正在检查登录状态" />
      <div v-else class="flex w-full max-w-sm flex-col gap-4">
        <a-alert type="error">
          {{ error }}
        </a-alert>
        <a-button @click="loadStatus">
          重试
        </a-button>
      </div>
    </main>
  </a-scrollbar>
  <app-layout v-else-if="user" :username="user.username" :version="version" @logout="logout">
    <router-view />
  </app-layout>
  <auth-view v-else :key="setup ? 'setup' : 'login'" :setup="setup" @initialized="setup = false" @logged-in="user = $event" />
</template>

<script setup lang="ts">
import type { User } from '@/utils/auth'
import { Message } from '@arco-design/web-vue'
import { onMounted, ref } from 'vue'
import { auth } from '@/utils/auth'
import AuthView from '@/views/AuthView.vue'
import '@arco-design/web-vue/es/message/style/css.js'

const loading = ref(true)
const error = ref('')
const setup = ref(false)
const user = ref<User | null>(null)
const version = ref<string>()

async function loadStatus() {
  loading.value = true
  error.value = ''
  try {
    const status = await auth.status()
    setup.value = status.setupRequired
    user.value = status.user
    version.value = status.version
  }
  catch {
    error.value = '无法读取登录状态，请确认后端已更新并运行。'
  }
  finally {
    loading.value = false
  }
}

async function logout() {
  try {
    await auth.logout()
    user.value = null
  }
  catch {
    Message.error('退出失败，请重试。')
  }
}

onMounted(loadStatus)
</script>
