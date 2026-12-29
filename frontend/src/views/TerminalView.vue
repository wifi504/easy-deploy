<template>
  <section class="grid min-w-0 gap-5">
    <h1 class="m-0 text-2xl font-semibold">
      终端
    </h1>
    <a-card title="终端会话">
      <template #extra>
        <a-button size="small" type="primary" :loading="creating" @click="create">
          <template #icon>
            <icon-plus />
          </template>
          新建会话
        </a-button>
      </template>
      <a-alert v-if="error" type="error" class="mb-3">
        {{ error }}
      </a-alert>
      <a-spin :loading="loading" class="w-full">
        <a-empty v-if="!terminal.sessions.length" description="暂无终端会话" />
        <div v-else class="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
          <a-card v-for="session in terminal.sessions" :key="session.id" class="min-w-0">
            <div class="flex items-start justify-between gap-2">
              <h2 class="m-0 min-w-0 truncate text-base font-semibold">
                {{ session.name }}
              </h2>
              <a-tag class="shrink-0" :color="session.running ? 'green' : undefined">
                {{ session.running ? '运行中' : '已停止' }}
              </a-tag>
            </div>
            <div class="mt-2 text-sm text-[var(--color-text-2)]">
              {{ new Date(session.createdAt).toLocaleString() }}
            </div>
            <div class="mt-3 flex flex-wrap gap-2 border-0 border-t border-solid border-divider pt-2">
              <a-button size="mini" type="secondary" @click="terminal.open(session)">
                <template #icon>
                  <icon-code-square v-if="session.running" />
                  <icon-eye v-else />
                </template>
                {{ session.running ? '进入会话' : '查看历史' }}
              </a-button>
              <a-button size="mini" type="secondary" @click="showRename(session)">
                <template #icon>
                  <icon-edit />
                </template>
                重命名
              </a-button>
              <a-button size="mini" type="secondary" status="danger" @click="ending = session">
                <template #icon>
                  <icon-stop />
                </template>
                结束会话
              </a-button>
            </div>
          </a-card>
        </div>
      </a-spin>
    </a-card>
    <app-modal :visible="!!renaming" title="重命名会话" :ok-loading="saving" @ok="rename" @cancel="renaming = undefined">
      <a-input v-model="name" aria-label="会话名称" :max-length="maxNameLength" show-word-limit />
      <a-alert v-if="renameError" class="mt-2" type="error">
        {{ renameError }}
      </a-alert>
    </app-modal>
    <terminal-end-dialog :session="ending" @close="ending = undefined" />
  </section>
</template>

<script setup lang="ts">
import type { TerminalSession } from '@/stores/terminal'
import { IconCodeSquare, IconEdit, IconEye, IconPlus, IconStop } from '@arco-design/web-vue/es/icon'
import { onMounted, ref } from 'vue'
import { useTerminalStore } from '@/stores/terminal'

const maxNameLength = 32
const terminal = useTerminalStore()
const loading = ref(false)
const creating = ref(false)
const saving = ref(false)
const error = ref('')
const renameError = ref('')
const ending = ref<TerminalSession>()
const renaming = ref<TerminalSession>()
const name = ref('')

async function run(operation: () => Promise<unknown>) {
  error.value = ''
  try {
    await operation()
  }
  catch (cause) {
    error.value = cause instanceof Error
      ? cause.message
      : '终端请求失败'
  }
}

async function create() {
  creating.value = true
  await run(terminal.create)
  creating.value = false
}

function showRename(session: TerminalSession) {
  name.value = session.name
  renameError.value = ''
  renaming.value = session
}

async function rename() {
  if (!renaming.value || saving.value)
    return
  const nextName = name.value.trim()
  if (!nextName || Array.from(nextName).length > maxNameLength) {
    renameError.value = `会话名称需为 1 到 ${maxNameLength} 个字符`
    return
  }
  saving.value = true
  renameError.value = ''
  try {
    await terminal.rename(renaming.value.id, nextName)
    renaming.value = undefined
  }
  catch (cause) {
    renameError.value = cause instanceof Error
      ? cause.message
      : '重命名失败'
  }
  finally {
    saving.value = false
  }
}

onMounted(async () => {
  loading.value = true
  await run(terminal.refresh)
  loading.value = false
})
</script>
