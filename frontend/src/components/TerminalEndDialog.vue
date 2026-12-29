<template>
  <app-modal :visible="!!session" title="结束会话" :ok-button-props="{ status: 'danger' }" :ok-loading="loading" ok-text="结束会话" @ok="end" @cancel="emit('close')">
    <p>{{ session?.running ? '结束会话会终止 Shell 及前台任务，并删除此会话的输出历史。' : '该会话已经停止。确认后将删除此会话及其输出历史。' }}</p>
    <a-alert v-if="error" type="error">
      {{ error }}
    </a-alert>
  </app-modal>
</template>

<script setup lang="ts">
import type { TerminalSession } from '@/stores/terminal'
import { ref, watch } from 'vue'
import { useTerminalStore } from '@/stores/terminal'

const props = defineProps<{ session?: TerminalSession }>()
const emit = defineEmits<{ close: [] }>()
const terminal = useTerminalStore()
const loading = ref(false)
const error = ref('')
watch(() => props.session, () => {
  error.value = ''
})

async function end() {
  if (!props.session || loading.value)
    return
  loading.value = true
  try {
    await terminal.end(props.session.id)
    emit('close')
  }
  catch (cause) {
    error.value = cause instanceof Error
      ? cause.message
      : '无法结束会话'
  }
  finally {
    loading.value = false
  }
}
</script>
