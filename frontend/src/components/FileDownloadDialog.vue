<template>
  <app-modal :visible="true" title="下载文件" ok-text="下载" :ok-loading="saving" :mask-closable="false" @cancel="emit('close')" @before-ok="submit">
    <a-form layout="vertical" :model="{ name }">
      <a-form-item label="保存文件名" required>
        <a-input v-model="name" :max-length="255" />
      </a-form-item>
      <file-transfer-rate v-model="limit" />
    </a-form>
    <a-alert v-if="error" type="error">
      {{ error }}
    </a-alert>
  </app-modal>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { transferEndpoint, transferRate, transferResponse } from '@/utils/fileTransfers'

const props = defineProps<{ path: string, filename: string }>()
const emit = defineEmits<{ close: [] }>()
const name = ref(props.filename)
const limit = ref<number>()
const saving = ref(false)
const error = ref('')

async function submit() {
  if (saving.value)
    return false
  saving.value = true
  error.value = ''
  try {
    const response = await transferResponse(await fetch(transferEndpoint, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        kind: 'download',
        path: props.path,
        name: name.value.trim(),
        rate: transferRate(limit.value),
      }),
    }))
    const { id } = await response.json() as { id: string }
    const link = document.createElement('a')
    link.href = `${transferEndpoint}/${encodeURIComponent(id)}/download`
    link.download = name.value.trim()
    document.body.append(link)
    link.click()
    link.remove()
    emit('close')
    return true
  }
  catch (cause) {
    error.value = cause instanceof Error
      ? cause.message
      : '无法开始下载'
    return false
  }
  finally {
    saving.value = false
  }
}
</script>
