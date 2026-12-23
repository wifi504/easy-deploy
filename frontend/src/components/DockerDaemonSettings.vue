<template>
  <a-card title="服务配置">
    <a-form layout="vertical" :model="form">
      <a-form-item label="镜像加速地址">
        <a-textarea v-model="form.mirrors" :auto-size="{ minRows: 3, maxRows: 8 }" placeholder="每行一个 HTTPS 地址" />
      </a-form-item>
      <a-form-item label="单个日志文件上限">
        <a-input v-model="form.logSize" placeholder="例如 10m" />
      </a-form-item>
      <a-form-item label="日志保留文件数">
        <a-input-number v-model="form.logFiles" :min="1" :max="1000" placeholder="留空使用 Docker 默认值" />
      </a-form-item>
    </a-form>
    <a-alert v-if="error" class="mb-3" type="error">
      {{ error }}
    </a-alert>
    <a-space wrap>
      <a-button type="primary" :loading="saving" :disabled="!loaded" @click="save">
        保存配置
      </a-button>
      <a-button v-if="!running" @click="action = 'start'">
        启动服务
      </a-button>
      <a-button v-if="running" status="warning" @click="action = 'stop'">
        停止服务
      </a-button>
      <a-button v-if="running" @click="action = 'restart'">
        重启服务
      </a-button>
    </a-space>
  </a-card>
  <app-modal :visible="!!action" :title="action && labels[action]" :ok-loading="saving" @cancel="close" @before-ok="submitService">
    <p v-if="action !== 'start'">
      该操作可能中断运行中的容器。
    </p>
    <a-alert v-if="serviceError" type="error">
      {{ serviceError }}
    </a-alert>
  </app-modal>
</template>

<script setup lang="ts">
import { Message } from '@arco-design/web-vue'
import { onMounted, reactive, ref } from 'vue'

defineProps<{ running: boolean }>()

const form = reactive<{ mirrors: string, logSize: string, logFiles?: number }>({ mirrors: '', logSize: '' })
const loaded = ref(false)
const saving = ref(false)
const error = ref('')
const serviceError = ref('')
const labels = { start: '启动 Docker 服务', stop: '停止 Docker 服务', restart: '重启 Docker 服务' }
const action = ref<keyof typeof labels>()
const base = '/api/v1/docker/settings'

async function request(path: string, init?: RequestInit) {
  const response = await fetch(`${base}${path}`, init)
  if (!response.ok)
    throw new Error((await response.json().catch(() => null))?.error ?? 'Docker 服务请求失败')
  return response
}

async function load() {
  try {
    const result = await (await request('/config')).json()
    form.mirrors = (result.mirrors ?? []).join('\n')
    form.logSize = result.logSize
    form.logFiles = result.logFiles || undefined
    loaded.value = true
  }
  catch (cause) {
    error.value = (cause as Error).message
  }
}

async function save() {
  if (saving.value)
    return
  error.value = ''
  saving.value = true
  try {
    await request('/config', {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        mirrors: form.mirrors.split('\n').map(item => item.trim()).filter(Boolean),
        logSize: form.logSize.trim(),
        logFiles: form.logFiles ?? 0,
      }),
    })
    Message.success('已保存 Docker 配置，重启服务后生效')
  }
  catch (cause) {
    error.value = (cause as Error).message
  }
  finally {
    saving.value = false
  }
}

function close() {
  action.value = undefined
  serviceError.value = ''
}

async function submitService() {
  if (saving.value || !action.value)
    return false
  saving.value = true
  serviceError.value = ''
  try {
    const response = await request(`/service/${action.value}`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
    })
    const task: { id: string } = await response.json()
    window.dispatchEvent(new CustomEvent('easy-deploy:open-task', { detail: task.id }))
    close()
    return true
  }
  catch (cause) {
    serviceError.value = (cause as Error).message
    return false
  }
  finally {
    saving.value = false
  }
}

onMounted(() => void load())
</script>
