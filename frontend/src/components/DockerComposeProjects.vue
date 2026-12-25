<template>
  <a-card title="托管编排">
    <template #extra>
      <a-button type="primary" size="small" @click="open()">
        新增编排
      </a-button>
    </template>
    <a-alert v-if="listError" type="error">
      {{ listError }}
    </a-alert>
    <a-empty v-else-if="!projects.length" description="暂无托管编排" />
    <ul v-else class="m-0 list-none p-0">
      <li v-for="project in projects" :key="project" class="flex flex-wrap items-center justify-between gap-2 border-0 border-b border-solid border-divider py-2">
        <span>{{ project }}</span>
        <a-space wrap>
          <a-button size="mini" @click="open(project)">
            编辑
          </a-button>
          <a-button size="mini" @click="confirmAction(project, 'up')">
            部署
          </a-button>
          <a-button size="mini" @click="confirmAction(project, 'stop')">
            停止
          </a-button>
          <a-button size="mini" status="danger" @click="confirmAction(project, 'down')">
            移除容器
          </a-button>
        </a-space>
      </li>
    </ul>
  </a-card>
  <app-modal v-model:visible="editorOpen" title="编排配置" :ok-loading="saving" expandable @before-ok="save" @cancel="formError = ''">
    <a-form :model="{ name, content }" layout="vertical">
      <a-form-item label="项目名称" required>
        <a-input v-model="name" :readonly="!!existing" />
      </a-form-item>
      <a-form-item label="配置文件">
        <a-select v-model="file" :disabled="!existing || saving">
          <a-option value="compose.yaml">
            compose.yaml
          </a-option>
          <a-option value=".env">
            .env
          </a-option>
        </a-select>
      </a-form-item>
      <a-form-item :label="file">
        <monaco-editor v-if="editorOpen" v-model="content" :language="file === '.env' ? 'shell' : 'yaml'" :label="file" :disabled="reading || saving" />
      </a-form-item>
    </a-form>
    <a-alert v-if="formError" type="error">
      {{ formError }}
    </a-alert>
  </app-modal>
  <app-modal v-model:visible="actionOpen" :title="actionNames[action]" :ok-loading="saving" @before-ok="submitAction">
    <p>{{ actionNames[action] }}「{{ name }}」</p>
    <a-alert v-if="formError" type="error">
      {{ formError }}
    </a-alert>
  </app-modal>
</template>

<script setup lang="ts">
import { Message } from '@arco-design/web-vue'
import { onMounted, onUnmounted, ref, watch } from 'vue'

const root = '/api/v1/docker/compose/projects'
const projects = ref<string[]>([])
const name = ref('')
const existing = ref('')
const file = ref<'compose.yaml' | '.env'>('compose.yaml')
const content = ref('')
const listError = ref('')
const formError = ref('')
const editorOpen = ref(false)
const actionOpen = ref(false)
const reading = ref(false)
const saving = ref(false)
const actionNames = { up: '部署编排', stop: '停止编排', down: '移除编排容器' }
const action = ref<keyof typeof actionNames>('up')

async function request(path: string, init?: RequestInit) {
  const response = await fetch(`${root}${path}`, init)
  if (!response.ok)
    throw new Error((await response.json().catch(() => null))?.error ?? '编排请求失败')
  return response
}

async function load() {
  try {
    projects.value = await (await request('')).json()
    listError.value = ''
  }
  catch (cause) {
    listError.value = (cause as Error).message
  }
}

function open(project = '') {
  name.value = project
  existing.value = project
  file.value = 'compose.yaml'
  content.value = ''
  formError.value = ''
  editorOpen.value = true
}

watch([editorOpen, file], async ([visible, currentFile], _old, onCleanup) => {
  reading.value = false
  if (!visible || !existing.value)
    return
  const controller = new AbortController()
  onCleanup(() => controller.abort())
  content.value = ''
  formError.value = ''
  reading.value = true
  try {
    const response = await request(`/${encodeURIComponent(existing.value)}/${currentFile}`, { signal: controller.signal })
    const result = await response.json()
    if (!controller.signal.aborted)
      content.value = result.content
  }
  catch (cause) {
    if (!controller.signal.aborted)
      formError.value = (cause as Error).message
  }
  finally {
    if (!controller.signal.aborted)
      reading.value = false
  }
})

async function save() {
  if (reading.value || saving.value)
    return false
  const project = name.value.trim()
  if (!project || (!existing.value && projects.value.includes(project))) {
    formError.value = '请输入尚未使用的项目名称'
    return false
  }
  saving.value = true
  formError.value = ''
  try {
    await request(`/${encodeURIComponent(project)}/${file.value}`, {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ content: content.value }),
    })
    Message.success('编排配置已保存')
    content.value = ''
    await load()
    return true
  }
  catch (cause) {
    formError.value = (cause as Error).message
    return false
  }
  finally {
    saving.value = false
  }
}

function confirmAction(project: string, next: keyof typeof actionNames) {
  name.value = project
  action.value = next
  formError.value = ''
  actionOpen.value = true
}

async function submitAction() {
  if (saving.value)
    return false
  saving.value = true
  formError.value = ''
  try {
    const response = await request(`/${encodeURIComponent(name.value)}/tasks/${action.value}`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
    })
    const task: { id: string } = await response.json()
    window.dispatchEvent(new CustomEvent('easy-deploy:open-task', { detail: task.id }))
    return true
  }
  catch (cause) {
    formError.value = (cause as Error).message
    return false
  }
  finally {
    saving.value = false
  }
}

function refreshAfterTask(event: Event) {
  if ((event as CustomEvent<string>).detail === 'docker-compose-import')
    void load()
}

onMounted(() => {
  void load()
  window.addEventListener('easy-deploy:docker-updated', refreshAfterTask)
})

onUnmounted(() => window.removeEventListener('easy-deploy:docker-updated', refreshAfterTask))
</script>
