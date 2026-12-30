<template>
  <app-modal
    :visible="visible"
    title="文件传输"
    :width="step === 1 || step === 2 ? 'min(64rem, 94vw)' : 'min(38rem, 94vw)'"
    unmount-on-close
    :closable="!busy"
    :esc-to-close="!busy"
    :mask-closable="false"
    @cancel="close"
    @close="reset"
  >
    <div class="space-y-4">
      <a-steps
        :current="step + 1"
        label-placement="vertical"
        small
        class="grid! grid-cols-4 [&>.arco-steps-item]:m-0! [&>.arco-steps-item]:text-center! [&_.arco-steps-item-content]:w-full! [&_.arco-steps-item-node]:mx-0! [&_.arco-steps-item-tail]:left-1/2! [&_.arco-steps-item-tail]:px-[18px]!"
      >
        <a-step title="方向" />
        <a-step title="来源" />
        <a-step title="目标" />
        <a-step title="确认" />
      </a-steps>
      <a-radio-group
        v-if="step === 0"
        v-model="direction"
        class="grid! min-w-0 grid-cols-[minmax(0,1fr)] gap-2"
        :disabled="busy"
        aria-label="传输方向"
      >
        <a-radio
          v-for="option in directions"
          :key="option.value"
          :value="option.value"
          class="m-0! box-border min-w-0 rounded-md border border-solid px-3! py-3!"
          :class="direction === option.value ? 'border-[rgb(var(--primary-6))] bg-[var(--color-primary-light-1)]' : 'border-divider bg-surface'"
        >
          <span class="flex flex-wrap items-center gap-x-2 gap-y-1 font-medium">
            <component :is="option.sourceIcon" aria-hidden="true" />
            {{ option.source }}
            <icon-arrow-right aria-hidden="true" class="text-[var(--color-text-3)]" />
            <component :is="option.destinationIcon" aria-hidden="true" />
            {{ option.destination }}
          </span>
        </a-radio>
      </a-radio-group>
      <div v-if="step >= 1" class="min-w-0">
        <div v-show="step === 1" class="min-w-0">
          <server-file-browser
            :key="`source-${direction}`"
            v-model:selection="sourceSelection"
            mode="picker"
            transfer-picker
            :picker-title="`在 ${direction === 'toHost' ? containerName : '宿主机'} 选择路径`"
            :container-id="direction === 'toHost' ? containerId : undefined"
            :picker-disabled="busy"
          />
        </div>
        <div v-if="step >= 2" v-show="step === 2" class="min-w-0">
          <server-file-browser
            :key="`destination-${direction}`"
            v-model:selection="destinationSelection"
            mode="picker"
            transfer-picker
            :picker-title="`在 ${direction === 'toHost' ? '宿主机' : containerName} 选择路径`"
            :container-id="direction === 'toContainer' ? containerId : undefined"
            :selectable-kinds="['directory']"
            follow-directory
            :picker-disabled="busy"
          />
        </div>
      </div>
      <dl v-if="step === 3" class="m-0 space-y-3 rounded-md border border-solid border-divider bg-surface p-3 text-sm">
        <div class="space-y-1">
          <dt class="text-xs text-[var(--color-text-2)]">
            来源 · {{ direction === 'toHost' ? containerName : '宿主机' }}
          </dt>
          <dd class="m-0 break-all font-mono">
            {{ source }}
          </dd>
        </div>
        <div class="space-y-1">
          <dt class="text-xs text-[var(--color-text-2)]">
            预计落点 · {{ direction === 'toHost' ? '宿主机' : containerName }}
          </dt>
          <dd class="m-0 break-all font-mono">
            {{ target }}
          </dd>
        </div>
      </dl>
      <a-alert v-if="error" type="error">
        {{ error }}
      </a-alert>
      <div v-if="step === 3 && conflicts.length" class="space-y-2">
        <a-alert type="warning">
          目标位置有 {{ conflicts.length }} 项同名，请选择处理方式。
        </a-alert>
        <file-conflict-strategy v-model="strategy" :incompatible="conflicts.some(item => item.kind === 'incompatible')" />
      </div>
    </div>
    <template #footer>
      <app-modal-footer>
        <a-button v-if="step > 0" :disabled="busy" @click="step--">
          上一步
        </a-button>
        <a-button :disabled="busy" @click="close">
          取消
        </a-button>
        <a-button v-if="step < 3" type="primary" :loading="busy" :disabled="(step === 1 && (!source || source === '/')) || (step === 2 && !destination)" @click="nextStep">
          下一步
        </a-button>
        <a-button v-else type="primary" :loading="busy" :disabled="!target || (conflicts.length > 0 && !strategy)" @click="submit">
          {{ submitLabel }}
        </a-button>
      </app-modal-footer>
    </template>
  </app-modal>
</template>

<script setup lang="ts">
import type { FileConflict, FileConflictStrategy } from '@/utils/fileConflicts'
import { Message } from '@arco-design/web-vue'
import { IconArrowRight, IconDesktop, IconStorage } from '@arco-design/web-vue/es/icon'
import { computed, ref, watch } from 'vue'
import ServerFileBrowser from '@/components/ServerFileBrowser.vue'
import { checked } from '@/utils/filePaths'

const props = defineProps<{ containerId: string, containerName: string }>()
const visible = defineModel<boolean>('visible', { required: true })
const direction = ref<'toHost' | 'toContainer'>('toHost')
const directions = [
  {
    value: 'toHost',
    source: '容器',
    destination: '宿主机',
    sourceIcon: IconStorage,
    destinationIcon: IconDesktop,
  },
  {
    value: 'toContainer',
    source: '宿主机',
    destination: '容器',
    sourceIcon: IconDesktop,
    destinationIcon: IconStorage,
  },
] as const
const sourceSelection = ref<string[]>([])
const destinationSelection = ref<string[]>([])
const source = computed(() => sourceSelection.value[0] ?? '')
const destination = computed(() => destinationSelection.value[0] ?? '')
const target = computed(() => source.value && source.value !== '/' && destination.value
  ? `${destination.value.replace(/\/$/, '')}/${source.value.slice(source.value.lastIndexOf('/') + 1)}`
  : '')
const conflicts = ref<FileConflict[]>([])
const strategy = ref<FileConflictStrategy>()
const error = ref('')
const busy = ref(false)
const step = ref(0)
const submitLabel = computed(() => direction.value === 'toHost'
  ? '复制到宿主机'
  : '复制到容器')

function reset() {
  sourceSelection.value = []
  destinationSelection.value = []
  step.value = 0
  error.value = ''
  conflicts.value = []
  strategy.value = undefined
}
watch(direction, () => {
  sourceSelection.value = []
  destinationSelection.value = []
})
watch([source, destination, direction], () => {
  error.value = ''
  conflicts.value = []
  strategy.value = undefined
})

function close() {
  if (!busy.value)
    visible.value = false
}

function request(operation: string, input: object) {
  const base = `/api/v1/docker/containers/${encodeURIComponent(props.containerId)}/files/`
  return fetch(base + operation, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(input),
  }).then(checked)
}

function transferInput() {
  return { direction: direction.value, source: source.value, destination: destination.value }
}

async function nextStep() {
  if (step.value < 2) {
    step.value++
    return
  }
  busy.value = true
  error.value = ''
  try {
    const response = await request('transfer-check', transferInput())
    const result = await response.json() as { conflicts: FileConflict[] }
    conflicts.value = result.conflicts
    strategy.value = undefined
    step.value = 3
  }
  catch (cause) {
    error.value = cause instanceof Error
      ? cause.message
      : '无法检查目标路径'
  }
  finally {
    busy.value = false
  }
}

async function submit() {
  if (!target.value || busy.value)
    return
  busy.value = true
  error.value = ''
  try {
    await request('transfer', {
      ...transferInput(),
      strategy: strategy.value ?? 'skip',
      conflicts: conflicts.value,
    })
    visible.value = false
    Message.success('文件传输已排队，可在后台任务中查看')
  }
  catch (cause) {
    error.value = cause instanceof Error
      ? cause.message
      : '无法提交文件传输'
  }
  finally {
    busy.value = false
  }
}
</script>
