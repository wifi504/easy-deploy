<template>
  <a-button status="danger" @click="preview">
    预览彻底清理
  </a-button>
  <app-modal v-model:visible="visible" title="彻底清理 Docker" :ok-button-props="{ status: 'danger', disabled: !items.length || !token }" ok-text="确认清理" :ok-loading="submitting" @before-ok="submit">
    <a-spin :loading="loading" class="w-full">
      <a-alert v-if="error" type="error">
        {{ error }}
      </a-alert>
      <a-empty v-else-if="!loading && !items.length" description="没有待清理目录" />
      <template v-if="items.length">
        <p>以下 Docker 数据和配置目录将被永久删除。</p>
        <a-table :data="items" :pagination="false" row-key="path" :columns="columns">
          <template #size="{ record }">
            {{ formatBytes(record.bytes) }}
          </template>
        </a-table>
        <p>共 {{ items.reduce((total, item) => total + item.files, 0) }} 个文件 · {{ formatBytes(items.reduce((total, item) => total + item.bytes, 0)) }}</p>
      </template>
    </a-spin>
  </app-modal>
</template>

<script setup lang="ts">
import { ref } from 'vue'

const path = '/api/v1/docker/settings/cleanup'
const visible = ref(false)
const loading = ref(false)
const submitting = ref(false)
const error = ref('')
const token = ref('')
const items = ref<{ path: string, bytes: number, files: number }[]>([])
const columns = [
  { title: '待删除目录', dataIndex: 'path' },
  { title: '大小', slotName: 'size' },
  { title: '文件数量', dataIndex: 'files' },
]

function formatBytes(bytes: number) {
  if (bytes < 1024)
    return `${bytes} B`
  const units = ['KiB', 'MiB', 'GiB', 'TiB']
  const power = Math.min(units.length, Math.floor(Math.log(bytes) / Math.log(1024)))
  return `${(bytes / 1024 ** power).toFixed(2)} ${units[power - 1]}`
}

async function preview() {
  items.value = []
  token.value = ''
  error.value = ''
  visible.value = true
  loading.value = true
  try {
    const response = await fetch(path)
    if (!response.ok)
      throw new Error((await response.json().catch(() => null))?.error ?? '无法读取清理预览')
    const result = await response.json()
    items.value = result.items
    token.value = result.token
  }
  catch (cause) {
    error.value = (cause as Error).message
  }
  finally {
    loading.value = false
  }
}

async function submit() {
  if (submitting.value || !token.value || !items.value.length)
    return false
  submitting.value = true
  error.value = ''
  try {
    const response = await fetch(path, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ token: token.value }),
    })
    if (!response.ok)
      throw new Error((await response.json().catch(() => null))?.error ?? '无法提交清理任务')
    const task: { id: string } = await response.json()
    window.dispatchEvent(new CustomEvent('easy-deploy:open-task', { detail: task.id }))
    return true
  }
  catch (cause) {
    error.value = (cause as Error).message
    return false
  }
  finally {
    submitting.value = false
  }
}
</script>
