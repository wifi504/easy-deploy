<template>
  <guest-layout v-if="loading || error">
    <a-spin v-if="loading" aria-label="正在检查登录状态" />
    <div v-else class="flex w-full max-w-sm flex-col gap-4">
      <a-alert type="error">
        {{ error }}
      </a-alert>
      <a-button @click="loadStatus">
        重试
      </a-button>
    </div>
  </guest-layout>
  <app-layout v-else-if="user" :username="user.username" :version="version" @logout="logout">
    <router-view @session-changed="loadStatus" />
    <terminal-windows :user-id="user.id" />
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
    error.value = '无法读取登录状态，请检查服务是否正在运行。'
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
