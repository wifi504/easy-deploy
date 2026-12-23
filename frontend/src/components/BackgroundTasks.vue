<template>
  <a-dropdown trigger="click" position="br" @popup-visible-change="refreshWhenOpened">
    <a-button type="text" class="relative" :aria-label="tasks.length ? `后台任务，${tasks.length} 项` : '后台任务'">
      <template #icon>
        <icon-list />
        <span v-if="tasks.length" aria-hidden="true" class="pointer-events-none absolute -top-0.5 -right-1 inline-flex h-3.5 min-w-3.5 items-center justify-center rounded-full bg-[rgb(var(--red-6))] px-0.5 text-[9px] leading-none font-semibold text-white">
          {{ tasks.length > 99 ? '99+' : tasks.length }}
        </span>
      </template>
    </a-button>
    <template #content>
      <a-doption v-if="loadError" disabled>
        {{ loadError }}
      </a-doption>
      <a-doption v-else-if="!tasks.length" disabled>
        暂无后台任务
      </a-doption>
      <a-doption v-for="task in tasks" :key="task.id" @click="openTask(task.id)">
        <span class="mr-3">{{ task.title }}</span>
        <a-tag size="small">
          {{ labels[task.state] }}
        </a-tag>
      </a-doption>
    </template>
  </a-dropdown>
  <app-modal :visible="!!selected" :title="selected?.title" @cancel="selectedId = ''">
    <template #title>
      <div v-if="selected" class="flex flex-wrap items-center justify-center gap-2">
        <span>{{ selected.title }}</span>
        <a-tag size="small" :color="stateColors[selected.state]">
          {{ labels[selected.state] }}
        </a-tag>
      </div>
    </template>
    <template v-if="selected">
      <section
        v-if="selected.state === 'trial' && selected.deadline"
        class="space-y-4"
      >
        <div class="flex flex-wrap items-center justify-between gap-3 rounded-md border border-solid border-divider bg-surface p-4">
          <div>
            <p v-if="remainingSeconds <= 0" class="m-0 font-semibold">
              正在检查回退结果
            </p>
            <p class="m-0 mt-1 text-sm text-[var(--color-text-2)]">
              到期后由服务器自动回退
            </p>
          </div>
          <div class="flex items-center gap-2 font-mono text-xl font-semibold tabular-nums" aria-label="自动回退倒计时">
            <icon-clock-circle />
            {{ countdown }}
          </div>
        </div>
        <a-alert type="warning">
          {{ isSSHTrial ? '请用新配置建立一个 SSH 连接并登录，再确认保留。立即回退可能中断现有 SSH 会话。' : '请确认面板仍可访问，并从另一终端验证新的 SSH 连接，再确认保留。' }}
        </a-alert>
      </section>
      <log-viewer v-else :key="selected.id" v-model:follow="followOutput" class="h-52 max-h-[45dvh]" :entries="entries" label="任务输出" empty-text="暂无输出" />
      <a-alert v-if="actionError" class="mt-3" type="error">
        {{ actionError }}
      </a-alert>
    </template>
    <template #footer>
      <a-button v-if="selected?.state === 'queued' || (selected?.state === 'running' && selected.kind === 'docker-image-pull')" status="warning" :loading="acknowledging" @click="cancelTask">
        取消任务
      </a-button>
      <a-button v-if="selected && isFinished(selected)" type="primary" :loading="acknowledging" @click="acknowledge">
        完成
      </a-button>
      <a-button v-else @click="selectedId = ''">
        后台继续
      </a-button>
      <template v-if="selected?.state === 'trial'">
        <a-button status="warning" :loading="resolving === 'rollback'" :disabled="!!resolving" @click="resolveTrial('rollback')">
          立即回退
        </a-button>
        <a-button type="primary" :loading="resolving === 'confirm'" :disabled="remainingSeconds <= 0 || !!resolving" @click="resolveTrial('confirm')">
          确认保留
        </a-button>
      </template>
    </template>
  </app-modal>
</template>

<script setup lang="ts">
import { IconClockCircle, IconList } from '@arco-design/web-vue/es/icon'
import { computed, onMounted, onUnmounted, ref } from 'vue'
import AppModal from './AppModal.vue'
import LogViewer from './LogViewer.vue'

const labels = {
  queued: '排队中',
  running: '运行中',
  cancelling: '正在取消',
  succeeded: '已完成',
  failed: '失败',
  cancelled: '已取消',
  interrupted: '结果待确认',
  trial: '等待确认',
}
const stateColors: Partial<Record<keyof typeof labels, string>> = {
  running: 'arcoblue',
  cancelling: 'orange',
  succeeded: 'green',
  failed: 'red',
  interrupted: 'orange',
  trial: 'orange',
}

interface Task {
  id: string
  kind: string
  deadline?: string
  trialRef?: string
  title: string
  state: keyof typeof labels
  output: string
}

const tasks = ref<Task[]>([])
const selectedId = ref('')
const followOutput = ref(true)
const loadError = ref('')
const actionError = ref('')
const acknowledging = ref(false)
const resolving = ref<'confirm' | 'rollback'>()
const clock = ref(Date.now())
const selected = computed(() => tasks.value.find(task => task.id === selectedId.value))
const isSSHTrial = computed(() => selected.value?.kind === 'ssh-trial' || selected.value?.kind === 'apply-trial-ssh')
const remainingSeconds = computed(() => Math.max(0, Math.ceil((Date.parse(selected.value?.deadline ?? '') - clock.value) / 1000)) || 0)
const countdown = computed(() => [
  Math.floor(remainingSeconds.value / 60),
  remainingSeconds.value % 60,
].map(value => String(value).padStart(2, '0')).join(':'))
const entries = computed(() => selected.value?.output.split('\n').filter((_, index, lines) => index < lines.length - 1 || !!lines[index]).map((message, index) => ({
  message,
  cursor: String(index),
})) ?? [])
let refreshRequest: AbortController | undefined
let poll: ReturnType<typeof setInterval> | undefined
let clockTimer: ReturnType<typeof setInterval> | undefined
let clockOffset = 0

function isFinished(task: Task) {
  return task.state !== 'queued' && task.state !== 'running' && task.state !== 'cancelling' && task.state !== 'trial'
}

async function refresh() {
  refreshRequest?.abort()
  const request = new AbortController()
  refreshRequest = request
  const startedAt = Date.now()
  try {
    const response = await fetch('/api/v1/tasks', { signal: request.signal })
    if (!response.ok)
      throw new Error('无法读取后台任务')
    const result: Task[] = await response.json()
    if (!request.signal.aborted) {
      const serverDate = Date.parse(response.headers.get('Date') ?? '')
      if (Number.isFinite(serverDate)) {
        clockOffset = serverDate + 500 - (startedAt + Date.now()) / 2
        clock.value = Date.now() + clockOffset
      }
      const previous = tasks.value.filter(task => task.state === 'trial').map(task => task.id).sort().join(',')
      const next = result.filter(task => task.state === 'trial').map(task => task.id).sort().join(',')
      const previousTasks = new Map(tasks.value.map(task => [task.id, task]))
      tasks.value = result
      loadError.value = ''
      if (previous !== next)
        window.dispatchEvent(new Event('easy-deploy:trial-updated'))
      for (const task of result) {
        const previousTask = previousTasks.get(task.id)
        const justFinished = previousTask
          ? !isFinished(previousTask)
          : task.id === selectedId.value
        if (task.kind.startsWith('docker-') && task.state === 'succeeded' && justFinished)
          window.dispatchEvent(new CustomEvent('easy-deploy:docker-updated', { detail: task.kind }))
        if ((task.kind === 'file-force-delete' || task.kind === 'file-batch') && isFinished(task) && (!previousTask || justFinished))
          window.dispatchEvent(new Event('easy-deploy:files-updated'))
      }
    }
  }
  catch {
    if (!request.signal.aborted)
      loadError.value = '无法读取后台任务'
  }
}

function refreshWhenOpened(open: boolean) {
  if (open)
    void refresh()
}

function openTask(id: string) {
  actionError.value = ''
  followOutput.value = true
  selectedId.value = id
  void refresh()
}

function onOpenTask(event: Event) {
  openTask((event as CustomEvent<string>).detail)
}

async function acknowledge() {
  const task = selected.value
  if (!task || acknowledging.value)
    return
  acknowledging.value = true
  actionError.value = ''
  try {
    const response = await fetch(`/api/v1/tasks/${encodeURIComponent(task.id)}`, { method: 'DELETE' })
    if (!response.ok)
      throw new Error('无法标记任务完成，请重试')
    if (selectedId.value === task.id)
      selectedId.value = ''
    await refresh()
  }
  catch {
    actionError.value = '无法标记任务完成，请重试'
  }
  finally {
    acknowledging.value = false
  }
}

async function resolveTrial(resolution: 'confirm' | 'rollback') {
  const task = selected.value
  if (!task || task.state !== 'trial' || !task.deadline || resolving.value)
    return
  const ssh = isSSHTrial.value
  const path = ssh
    ? `/api/v1/ssh/policy/${resolution}`
    : `/api/v1/firewall/trial/${encodeURIComponent((task.trialRef ?? task.id).slice('firewall-trial:'.length))}/${resolution}`
  resolving.value = resolution
  actionError.value = ''
  try {
    const response = await fetch(path, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(ssh
        ? { trialDeadline: task.deadline }
        : {}),
    })
    if (!response.ok)
      throw new Error((await response.json().catch(() => null))?.error ?? '无法处理试用变更')
    window.dispatchEvent(new Event('easy-deploy:trial-updated'))
    await refresh()
  }
  catch (cause) {
    actionError.value = (cause as Error).message
    await refresh()
  }
  finally {
    resolving.value = undefined
  }
}

async function cancelTask() {
  const task = selected.value
  if (!task || acknowledging.value)
    return
  acknowledging.value = true
  actionError.value = ''
  try {
    const response = await fetch(`/api/v1/tasks/${encodeURIComponent(task.id)}/cancel`, { method: 'POST' })
    if (!response.ok)
      throw new Error((await response.json().catch(() => null))?.error ?? '无法取消任务')
  }
  catch (cause) {
    actionError.value = (cause as Error).message
  }
  finally {
    await refresh()
    acknowledging.value = false
  }
}

onMounted(() => {
  void refresh()
  poll = setInterval(() => void refresh(), 3000)
  clockTimer = setInterval(() => {
    clock.value = Date.now() + clockOffset
  }, 1000)
  window.addEventListener('easy-deploy:open-task', onOpenTask)
})

onUnmounted(() => {
  clearInterval(poll)
  clearInterval(clockTimer)
  refreshRequest?.abort()
  window.removeEventListener('easy-deploy:open-task', onOpenTask)
})
</script>
