<template>
  <app-modal
    :visible="true"
    :title="title"
    ok-text="提交任务"
    :ok-loading="saving"
    :ok-button-props="{ disabled: !capabilities || !!unavailable || !name.trim() }"
    :mask-closable="false"
    @before-ok="submit"
    @cancel="!saving && emit('close')"
  >
    <card-skeleton v-if="loading" :widths="['45%', '82%', '64%']" />
    <a-form v-else-if="capabilities" layout="vertical" :model="formState">
      <a-form-item v-if="action === 'compress'" label="压缩格式" required>
        <a-select v-model="format" :disabled="saving">
          <a-option v-for="option in archiveFormats" :key="option" :value="option" :disabled="!!capabilities.compress[option]">
            {{ option }}
          </a-option>
        </a-select>
      </a-form-item>
      <a-form-item :label="action === 'compress' ? '压缩包名称' : '输出文件夹名称'" required>
        <a-input v-model="name" :disabled="saving" />
        <template #extra>
          输出位置 {{ destination }}
        </template>
      </a-form-item>
      <a-form-item v-if="supportsPassword" label="密码">
        <a-input-password v-model="password" autocomplete="new-password" :max-length="127" :disabled="saving" placeholder="可选" />
        <template #extra>
          密码只在当前服务进程中保留，服务重启后需重新提交带密码的任务。
        </template>
      </a-form-item>
      <a-form-item v-if="action === 'compress'" label="分卷大小（MiB）">
        <a-input-number v-model="volumeMiB" :min="1" :max="1048576" :precision="0" :disabled="saving" placeholder="留空生成单个压缩包" />
        <template #extra>
          分卷会放在同一个文件夹内。
        </template>
      </a-form-item>
      <a-form-item label="CPU 资源">
        <div class="w-full">
          <a-slider v-if="capabilities.canLimitCPU" v-model="cpuPercent" :min="1" :max="100" :step="1" :disabled="saving" />
          <div class="text-sm text-[var(--color-text-2)]">
            分配整机 CPU 的 {{ cpuPercent }}% · 等效 {{ allocatedCores }} 核 · 系统共 {{ capabilities.totalCores }} 个逻辑核<span v-if="cpuPercent === 100"> · 不额外限额</span>
          </div>
          <p v-if="!capabilities.canLimitCPU" class="my-1 text-sm text-[var(--color-text-2)]">
            当前环境无法设置 CPU 配额。
          </p>
        </div>
      </a-form-item>
      <a-alert v-if="unavailable" type="warning">
        {{ unavailable }}
      </a-alert>
      <a-form-item v-if="capabilities.canLimitMemory" label="内存上限（MiB）">
        <a-input-number v-model="memoryMiB" :min="1" :max="1048576" :precision="0" :disabled="saving" placeholder="留空不限" class="w-full" />
      </a-form-item>
    </a-form>
    <a-alert v-if="error" class="mt-2" type="error">
      {{ error }}
    </a-alert>
  </app-modal>
</template>

<script setup lang="ts">
import type { ArchiveFormat } from '@/utils/fileArchives'
import { Message } from '@arco-design/web-vue'
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { archiveBaseName, archiveFormat, archiveFormats } from '@/utils/fileArchives'

interface ArchiveCapabilities {
  totalCores: number
  canLimitCPU: boolean
  canLimitMemory: boolean
  compress: Record<ArchiveFormat, string>
  extract: Record<string, string>
}

const props = defineProps<{ action: 'compress' | 'extract', paths: string[], destination: string }>()
const emit = defineEmits<{ close: [], submitted: [] }>()
const sourceName = props.paths[0]?.split('/').at(-1) ?? '归档'
const sourceFormat = archiveFormat(sourceName)
const name = ref(props.action === 'extract'
  ? archiveBaseName(sourceName) || '解压文件'
  : props.paths.length === 1
    ? sourceName
    : '归档')
const format = ref<ArchiveFormat>('zip')
const volumeMiB = ref<number>()
const password = ref('')
const cpuPercent = ref(50)
const memoryMiB = ref<number>()
const capabilities = ref<ArchiveCapabilities>()
const loading = ref(true)
const saving = ref(false)
const error = ref('')
const controller = new AbortController()
const formState = computed(() => ({
  name: name.value,
  format: format.value,
  volumeMiB: volumeMiB.value,
  cpuPercent: cpuPercent.value,
}))
const title = computed(() => props.action === 'compress'
  ? '压缩文件'
  : '解压文件')
const allocatedCores = computed(() => ((capabilities.value?.totalCores ?? 0) * cpuPercent.value / 100).toLocaleString('zh-CN', {
  maximumFractionDigits: 2,
}))
const supportsPassword = computed(() => ['zip', '7z', 'rar'].includes(props.action === 'compress'
  ? format.value
  : sourceFormat))
const unavailable = computed(() => props.action === 'compress'
  ? capabilities.value?.compress[format.value]
  : capabilities.value?.extract[sourceFormat])

onMounted(async () => {
  try {
    const response = await fetch('/api/v1/files/archive-capabilities', { signal: controller.signal })
    if (!response.ok)
      throw new Error('无法读取服务器归档能力')
    const data = await response.json() as ArchiveCapabilities
    if (controller.signal.aborted)
      return
    capabilities.value = data
    if (!data.canLimitCPU)
      cpuPercent.value = 100
    if (data.compress[format.value])
      format.value = archiveFormats.find(option => !data.compress[option]) ?? format.value
  }
  catch (cause) {
    if (!controller.signal.aborted) {
      error.value = cause instanceof Error
        ? cause.message
        : '无法读取服务器归档能力'
    }
  }
  finally {
    loading.value = false
  }
})

onBeforeUnmount(() => controller.abort())

async function submit() {
  if (saving.value || !capabilities.value || unavailable.value || !name.value.trim())
    return false
  saving.value = true
  error.value = ''
  try {
    const response = await fetch('/api/v1/files/archive-tasks', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        action: props.action,
        paths: props.paths,
        destination: props.destination,
        name: name.value.trim(),
        format: format.value,
        volumeMiB: volumeMiB.value || 0,
        cpuPercent: cpuPercent.value,
        memoryMiB: memoryMiB.value ?? 0,
        password: supportsPassword.value ? password.value : '',
      }),
    })
    if (!response.ok) {
      const data = await response.json().catch(() => ({})) as { error?: string }
      throw new Error(data.error || '无法提交归档任务')
    }
    password.value = ''
    Message.success(`${title.value}已排队，可在后台任务中查看进度`)
    emit('submitted')
    return true
  }
  catch (cause) {
    error.value = cause instanceof Error
      ? cause.message
      : '无法提交归档任务'
    return false
  }
  finally {
    saving.value = false
  }
}
</script>
