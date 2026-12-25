<template>
  <app-modal
    :visible="true"
    title="搜索文件内容"
    ok-text="开始搜索"
    :ok-loading="saving"
    :ok-button-props="{ disabled: !valid }"
    :mask-closable="false"
    @before-ok="submit"
    @cancel="!saving && emit('close')"
  >
    <a-form layout="vertical" :model="form">
      <a-form-item label="搜索目录" required>
        <a-input v-model="form.path" :disabled="saving" placeholder="输入绝对路径，/ 表示从根目录扫描" />
      </a-form-item>
      <a-form-item label="关键词" required>
        <a-textarea v-model="form.words" :auto-size="{ minRows: 3 }" :disabled="saving" placeholder="每行一个关键词" />
        <template #extra>
          最多 32 个关键词，每个最多 512 字节。
        </template>
      </a-form-item>
      <a-form-item label="区分大小写">
        <a-switch v-model="form.caseSensitive" :disabled="saving" />
      </a-form-item>
      <a-form-item label="单文件大小上限（MiB）">
        <a-input-number v-model="maxFileMiB" :min="1" :max="1073741824" :precision="0" :disabled="saving" placeholder="留空不限" class="w-full" />
      </a-form-item>
      <a-form-item :label="cpuLabel">
        <div class="w-full">
          <a-slider v-model="form.cpuPercent" :min="1" :max="100" :disabled="saving" />
        </div>
      </a-form-item>
      <a-form-item label="内存上限（MiB）">
        <a-input-number v-model="memoryMiB" :min="1" :max="1048576" :precision="0" :disabled="saving" placeholder="留空不限" class="w-full" />
      </a-form-item>
      <a-form-item label="并行扫描数">
        <a-input-number v-model="workers" :min="1" :max="128" :precision="0" :disabled="saving" placeholder="留空自动" class="w-full" />
      </a-form-item>
      <a-form-item :label="`磁盘读取 · ${formatReadSpeed(form.readPosition)}`">
        <div class="w-full">
          <a-slider v-model="form.readPosition" :min="0" :max="unlimitedReadPosition" :format-tooltip="formatReadSpeed" :disabled="saving" />
        </div>
      </a-form-item>
    </a-form>
    <a-alert v-if="error" type="error">
      {{ error }}
    </a-alert>
  </app-modal>
</template>

<script setup lang="ts">
import { Message } from '@arco-design/web-vue'
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'

const props = defineProps<{ directory: string }>()
const emit = defineEmits<{ close: [] }>()
// 每十档翻倍，130 档对应 8192 MiB/s，最后一档单独表示不限。
const unlimitedReadPosition = 131
const form = reactive({
  path: props.directory,
  words: '',
  caseSensitive: false,
  cpuPercent: 100,
  readPosition: unlimitedReadPosition,
})
const saving = ref(false)
const totalCores = ref<number>()
const capabilityRequest = new AbortController()
const cpuLabel = computed(() => {
  if (form.cpuPercent === 100) {
    return totalCores.value
      ? `CPU 限制 · 不限（系统共 ${totalCores.value} 个逻辑核）`
      : 'CPU 限制 · 不限'
  }
  const label = `CPU 限制 · ${form.cpuPercent}%`
  if (!totalCores.value)
    return label
  const cores = (totalCores.value * form.cpuPercent / 100).toLocaleString('zh-CN', { maximumFractionDigits: 2 })
  return `${label}（等效 ${cores} 核）`
})

onMounted(async () => {
  try {
    const response = await fetch('/api/v1/files/archive-capabilities', { signal: capabilityRequest.signal })
    if (response.ok) {
      const data = await response.json() as { totalCores?: number }
      if (typeof data.totalCores === 'number' && Number.isInteger(data.totalCores) && data.totalCores > 0)
        totalCores.value = data.totalCores
    }
  }
  catch {
    // 服务器核数暂不可用时，仍可按百分比配置。
  }
})
onBeforeUnmount(() => capabilityRequest.abort())
const memoryMiB = ref<number>()
const maxFileMiB = ref<number>()
const workers = ref<number>()
const error = ref('')
const encoder = new TextEncoder()
const keywords = computed(() => [
  ...new Set(form.words.split(/\r?\n/)
    .map(word => word.trim())
    .filter(Boolean)),
])
const valid = computed(() => form.path.trim().startsWith('/') && keywords.value.length > 0 && keywords.value.length <= 32
  && keywords.value.every(word => encoder.encode(word).length <= 512))

function readSpeed(position: number) {
  return position === unlimitedReadPosition
    ? 0
    : Math.round(2 ** (position / 10))
}

function formatReadSpeed(position: number) {
  const speed = readSpeed(position)
  return speed === 0
    ? '不限'
    : `${speed} MiB/s`
}

async function submit() {
  if (saving.value || !valid.value)
    return false
  saving.value = true
  error.value = ''
  try {
    const response = await fetch('/api/v1/files/search-tasks', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        path: form.path.trim(),
        keywords: keywords.value,
        ignoreCase: !form.caseSensitive,
        maxFileMiB: maxFileMiB.value ?? 0,
        workers: workers.value ?? 0,
        match: 'any',
        cpuPercent: form.cpuPercent,
        memoryMiB: memoryMiB.value ?? 0,
        readMiB: readSpeed(form.readPosition),
      }),
    })
    const data = await response.json().catch(() => ({})) as { id?: string, error?: string }
    if (!response.ok || !data.id)
      throw new Error(data.error || '无法提交搜索任务')

    Message.success('搜索任务已排队')
    emit('close')
    window.dispatchEvent(new CustomEvent('easy-deploy:open-task', { detail: data.id }))
    return true
  }
  catch (cause) {
    error.value = cause instanceof Error
      ? cause.message
      : '无法提交搜索任务'
    return false
  }
  finally {
    saving.value = false
  }
}
</script>
