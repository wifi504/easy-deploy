<template>
  <app-modal
    :visible="!!request && !sending"
    :title="request?.title"
    :ok-text="request?.okText ?? '执行'"
    :ok-button-props="{ disabled: loading }"
    :mask-closable="false"
    @ok="submit"
    @cancel="cancel"
    @close="runAfterClose"
  >
    <div class="space-y-3">
      <a-alert v-if="error" type="error">
        {{ error }}
      </a-alert>
      <div class="flex flex-col gap-2">
        <span>执行终端</span>
        <a-select v-model="target" :loading="loading" :disabled="loading || sending" aria-label="执行终端">
          <a-option value="">
            新建终端
          </a-option>
          <a-option v-for="session in sessions" :key="session.id" :value="session.id">
            {{ session.name }}
          </a-option>
        </a-select>
      </div>
      <div v-if="request?.choice" class="flex flex-col gap-2">
        <span>{{ request.choice.label }}</span>
        <a-select v-model="choice" :aria-label="request.choice.label" :disabled="sending">
          <a-option v-for="option in request.choice.values" :key="option" :value="option">
            {{ option }}
          </a-option>
        </a-select>
      </div>
      <static-code-block v-if="request" :text="request.command(choice)" label="待执行命令" language="shell" />
    </div>
  </app-modal>
</template>

<script setup lang="ts">
import { computed, ref, shallowRef } from 'vue'
import { useTerminalStore } from '@/stores/terminal'

interface CommandRequest {
  title: string
  okText?: string
  choice?: { label: string, values: readonly [string, ...string[]], storageKey: string }
  command: (choice: string) => string
}

const terminal = useTerminalStore()
const request = shallowRef<CommandRequest>()
const sessions = computed(() => terminal.sessions.filter(session => session.running))
const target = ref('')
const choice = ref('')
const loading = ref(false)
const sending = ref(false)
const error = ref('')

async function open(next: CommandRequest) {
  if (request.value || sending.value)
    return
  target.value = ''
  const options = next.choice
  const saved = options && terminal.readCommandChoice(options.storageKey)
  choice.value = saved && options?.values.includes(saved)
    ? saved
    : options?.values[0] ?? ''
  error.value = ''
  loading.value = true
  request.value = next
  try {
    await terminal.refresh()
    if (request.value !== next)
      return
    const last = terminal.lastCommandSession
    if (last && sessions.value.some(session => session.id === last))
      target.value = last
  }
  catch (cause) {
    if (request.value === next) {
      error.value = cause instanceof Error
        ? cause.message
        : '无法读取终端会话'
    }
  }
  finally {
    if (request.value === next)
      loading.value = false
  }
}

function cancel() {
  if (!sending.value)
    request.value = undefined
}

function submit() {
  if (!request.value || loading.value || sending.value)
    return
  error.value = ''
  sending.value = true
  const options = request.value.choice
  if (options?.values.includes(choice.value))
    terminal.rememberCommandChoice(options.storageKey, choice.value)
}

async function runAfterClose() {
  if (!sending.value || !request.value)
    return
  try {
    await terminal.runCommand(target.value || undefined, request.value.command(choice.value))
    request.value = undefined
  }
  catch (cause) {
    error.value = cause instanceof Error
      ? cause.message
      : '无法发送终端命令'
  }
  finally {
    sending.value = false
  }
}

defineExpose({ open })
</script>
