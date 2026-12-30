<template>
  <teleport v-if="!compact || triggerTarget" :to="triggerTarget ?? 'body'" :disabled="!compact">
    <a-dropdown v-model:popup-visible="taskMenuOpen" trigger="click" :position="compact ? 'tl' : 'br'" @popup-visible-change="refreshWhenOpened">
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
          <span class="block max-w-[min(26rem,calc(100vw-2rem))] truncate">{{ loadError }}</span>
        </a-doption>
        <a-doption v-else-if="!tasks.length" disabled>
          暂无后台任务
        </a-doption>
        <a-doption v-for="task in tasks" :key="task.id" @click="openTask(task.id)">
          <div class="flex max-w-[min(26rem,calc(100vw-2rem))] items-center gap-3">
            <span class="min-w-0 flex-1 truncate">{{ task.title }}</span>
            <a-tag class="shrink-0" size="small">
              {{ labels[task.state] }}
            </a-tag>
          </div>
        </a-doption>
      </template>
      <template #footer>
        <div class="flex justify-end gap-1 px-2 py-1">
          <a-button size="mini" type="text" :disabled="!hasSucceededTasks || !!loadError" @click="openClearTasks('succeeded')">
            清除已成功
          </a-button>
          <a-button size="mini" type="text" :disabled="!hasClearableTasks || !!loadError" @click="openClearTasks('finished')">
            清除所有
          </a-button>
        </div>
      </template>
    </a-dropdown>
  </teleport>
  <app-modal
    :visible="!!clearScope"
    :title="clearScope === 'succeeded' ? '清除已成功任务' : '清除所有已结束任务'"
    ok-text="清除"
    :ok-loading="clearing"
    :ok-button-props="{ status: 'danger' }"
    :mask-closable="false"
    @cancel="!clearing && (clearScope = undefined)"
    @before-ok="clearFinishedTasks"
  >
    <p v-if="clearScope === 'succeeded'">
      将删除任务列表中的成功记录。
    </p>
    <p v-else>
      将删除任务列表中的成功、失败和已取消记录。运行中、排队和待确认的任务会保留。
    </p>
    <a-alert v-if="clearError" type="error">
      {{ clearError }}
    </a-alert>
  </app-modal>
  <app-modal :visible="!!selected" title="任务详情" :expandable="!(selected?.state === 'trial' && selected.deadline)" @cancel="selectedId = ''">
    <template #title>
      <div v-if="selected" class="flex flex-wrap items-center justify-center gap-2">
        <span>任务详情</span>
        <a-tag size="small" :color="stateColors[selected.state]">
          {{ labels[selected.state] }}
        </a-tag>
      </div>
    </template>
    <template v-if="selected">
      <dl class="mt-0 mb-5 grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-2 text-sm wrap-anywhere sm:grid-cols-[auto_minmax(0,1fr)_auto_minmax(0,1fr)]">
        <dt class="text-[var(--color-text-2)]">
          触发事件
        </dt>
        <dd class="m-0 sm:col-span-3">
          {{ selected.title }}
        </dd>
        <dt class="text-[var(--color-text-2)]">
          触发人
        </dt>
        <dd class="m-0">
          {{ selected.actor || '—' }}
        </dd>
        <dt class="text-[var(--color-text-2)]">
          触发时间
        </dt>
        <dd class="m-0">
          {{ taskTime(selected.createdAt) }}
        </dd>
        <dt class="text-[var(--color-text-2)]">
          开始时间
        </dt>
        <dd class="m-0">
          {{ taskTime(selected.startedAt) }}
        </dd>
        <dt class="text-[var(--color-text-2)]">
          结束时间
        </dt>
        <dd class="m-0">
          {{ taskTime(selected.finishedAt) }}
        </dd>
        <dt class="text-[var(--color-text-2)]">
          运行时长
        </dt>
        <dd class="m-0">
          {{ runDuration }}
        </dd>
        <dt v-if="selected.schedulingClass" class="text-[var(--color-text-2)]">
          调度方式
        </dt>
        <dd v-if="selected.schedulingClass" class="m-0">
          {{ schedulingLabels[selected.schedulingClass] }}
        </dd>
      </dl>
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
      <section v-else class="app-modal-expand" aria-labelledby="task-log-heading">
        <h2 id="task-log-heading" class="mt-0 mb-2 text-left text-sm font-semibold">
          运行日志
        </h2>
        <log-viewer :key="selected.id" v-model:follow="followOutput" class="app-modal-expand h-52 max-h-[45dvh]" :entries="entries" label="运行日志" empty-text="暂无输出" />
      </section>
      <a-alert v-if="actionError" class="mt-3" type="error">
        {{ actionError }}
      </a-alert>
    </template>
    <template #footer>
      <a-popconfirm
        v-if="(selected?.kind === 'file-archive' || selected?.kind === 'file-search') && selected.state === 'running'"
        :content="selected.kind === 'file-search' ? '确认中断搜索？已经找到的结果会保留。' : '确认发送 Ctrl+C 中断归档？本次生成的临时文件将被清理。'"
        type="warning"
        @ok="cancelTask"
      >
        <a-button status="warning" :loading="acknowledging">
          {{ selected.kind === 'file-search' ? '中断搜索' : '中断（Ctrl+C）' }}
        </a-button>
      </a-popconfirm>
      <a-button v-if="selected?.state === 'queued' || (selected?.state === 'running' && ['docker-image-pull', 'docker-container-directory-size'].includes(selected.kind))" status="warning" :loading="acknowledging" @click="cancelTask">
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
import { Message } from '@arco-design/web-vue'
import { IconClockCircle, IconList } from '@arco-design/web-vue/es/icon'
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import AppModal from './AppModal.vue'
import LogViewer from './LogViewer.vue'

defineProps<{ compact?: boolean, triggerTarget?: HTMLElement | null }>()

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
const schedulingLabels = {
  resource: '资源队列',
  direct: '直接执行',
  trial: '试用变更',
}

interface Task {
  id: string
  kind: string
  deadline?: string
  trialRef?: string
  title: string
  state: keyof typeof labels
  output: string
  actor?: string
  createdAt?: string
  startedAt?: string
  finishedAt?: string
  schedulingClass?: keyof typeof schedulingLabels
}

const tasks = ref<Task[]>([])
const taskMenuOpen = ref(false)
const clearScope = ref<'succeeded' | 'finished'>()
const clearing = ref(false)
const clearError = ref('')
const hasSucceededTasks = computed(() => tasks.value.some(task => task.state === 'succeeded'))
const hasClearableTasks = computed(() => tasks.value.some(task => ['succeeded', 'failed', 'cancelled'].includes(task.state)))
const selectedId = ref('')
const streamedTask = ref<Task>()
const followOutput = ref(true)
const loadError = ref('')
const actionError = ref('')
const acknowledging = ref(false)
const resolving = ref<'confirm' | 'rollback'>()
const clock = ref(Date.now())
const selected = computed(() => streamedTask.value?.id === selectedId.value
  ? streamedTask.value
  : tasks.value.find(task => task.id === selectedId.value))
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
let poll: ReturnType<typeof setTimeout> | undefined
let polling = false
let clockTimer: ReturnType<typeof setInterval> | undefined
let clockOffset = 0

function isFinished(task: Task) {
  return task.state !== 'queued' && task.state !== 'running' && task.state !== 'cancelling' && task.state !== 'trial'
}

function taskTime(value?: string) {
  return value
    ? new Date(value).toLocaleString()
    : '—'
}

const runDuration = computed(() => {
  const task = selected.value
  if (!task?.startedAt || (!task.finishedAt && task.state !== 'running' && task.state !== 'cancelling'))
    return '—'
  const end = task.finishedAt
    ? Date.parse(task.finishedAt)
    : clock.value
  const seconds = Math.max(0, Math.floor((end - Date.parse(task.startedAt)) / 1000))
  const hours = Math.floor(seconds / 3600)
  const minutes = Math.floor(seconds / 60) % 60
  return [
    hours
      ? `${hours} 小时`
      : '',
    minutes
      ? `${minutes} 分`
      : '',
    `${seconds % 60} 秒`,
  ].filter(Boolean).join(' ')
})

watch(selectedId, (id, _, onCleanup) => {
  streamedTask.value = undefined
  if (!id || tasks.value.some(task => task.id === id && task.state === 'trial'))
    return

  const source = new EventSource(`/api/v1/tasks/${encodeURIComponent(id)}/events`)
  onCleanup(() => source.close())
  source.addEventListener('task', (event: MessageEvent<string>) => {
    if (selectedId.value !== id)
      return
    const task = JSON.parse(event.data) as Task
    streamedTask.value = task
    if (isFinished(task)) {
      source.close()
      void refresh()
    }
  })
  source.addEventListener('task-trial', () => {
    source.close()
    if (selectedId.value === id) {
      streamedTask.value = undefined
      void refresh()
    }
  })
})

async function refresh() {
  refreshRequest?.abort()
  const request = new AbortController()
  refreshRequest = request
  const startedAt = Date.now()
  try {
    const response = await fetch('/api/v1/tasks?summary=true', { signal: request.signal })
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
        if ((task.kind === 'file-force-delete' || task.kind === 'file-batch' || task.kind === 'file-archive') && isFinished(task) && (!previousTask || justFinished))
          window.dispatchEvent(new Event('easy-deploy:files-updated'))
        if (task.kind === 'file-search' && isFinished(task) && (!previousTask || justFinished))
          window.dispatchEvent(new Event('easy-deploy:search-reports-updated'))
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

function openClearTasks(scope: 'succeeded' | 'finished') {
  taskMenuOpen.value = false
  clearError.value = ''
  clearScope.value = scope
}

async function clearFinishedTasks() {
  const scope = clearScope.value
  if (clearing.value || !scope)
    return false
  clearing.value = true
  clearError.value = ''
  try {
    const response = await fetch(`/api/v1/tasks?scope=${scope}`, { method: 'DELETE' })
    if (!response.ok)
      throw new Error('无法清除任务记录，请重试')
    const { removed } = await response.json() as { removed: number }
    clearScope.value = undefined
    Message.success(removed
      ? `已清除 ${removed} 条任务记录`
      : '暂无可清除的任务记录')
    await refresh()
    return true
  }
  catch (error) {
    clearError.value = error instanceof Error
      ? error.message
      : '无法清除任务记录，请重试'
    return false
  }
  finally {
    clearing.value = false
  }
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

async function pollTasks() {
  await refresh()
  if (!polling)
    return
  poll = setTimeout(pollTasks, 3000)
}

onMounted(() => {
  polling = true
  void pollTasks()
  clockTimer = setInterval(() => {
    clock.value = Date.now() + clockOffset
  }, 1000)
  window.addEventListener('easy-deploy:open-task', onOpenTask)
})

onUnmounted(() => {
  polling = false
  clearTimeout(poll)
  clearInterval(clockTimer)
  refreshRequest?.abort()
  window.removeEventListener('easy-deploy:open-task', onOpenTask)
})
</script>
