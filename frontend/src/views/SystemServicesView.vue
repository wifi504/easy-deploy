<template>
  <section class="mx-auto grid w-full max-w-5xl min-w-0 gap-5">
    <header class="flex flex-wrap items-center justify-between gap-3">
      <h1 class="m-0 text-2xl font-semibold">
        系统服务管理
      </h1>
      <a-button :loading="loading" @click="load()">
        <template #icon>
          <icon-refresh />
        </template>
        刷新
      </a-button>
    </header>
    <a-card class="min-w-0">
      <div class="grid min-w-0 gap-4">
        <div class="grid gap-2 @container">
          <div class="grid gap-2 @min-[36rem]:grid-cols-[minmax(0,1fr)_18.5rem]">
            <form class="flex min-w-0 gap-2" role="search" @submit.prevent="submitSearch()">
              <a-input v-model="query" allow-clear aria-label="搜索服务" placeholder="服务名称或描述" @clear="submitSearch('')" />
              <a-button type="primary" html-type="submit">
                <template #icon>
                  <icon-search />
                </template>
                搜索
              </a-button>
            </form>
            <div class="grid min-w-0 grid-cols-2 gap-2">
              <a-select v-model="active" aria-label="运行状态筛选" @change="load(1)">
                <a-option value="">
                  全部运行状态
                </a-option>
                <a-option v-for="(status, key) in activeStates" :key="key" :value="key">
                  {{ status.label }}
                </a-option>
              </a-select>
              <a-select v-model="boot" aria-label="开机自启筛选" @change="load(1)">
                <a-option value="">
                  全部自启状态
                </a-option>
                <a-option value="enabled">
                  已启用
                </a-option>
                <a-option value="disabled">
                  未启用
                </a-option>
                <a-option value="static">
                  静态
                </a-option>
                <a-option value="masked">
                  已屏蔽
                </a-option>
              </a-select>
            </div>
          </div>
        </div>
        <a-alert v-if="listError" type="error">
          {{ listError }}
        </a-alert>
        <responsive-management-list :loading="loading" :initial-loading="initialLoading" :page="result.page" :page-size="pageSize" :total="result.total" :total-pages="result.totalPages" :has-next="result.hasNext" @page-change="load" @page-size-change="load(1, $event)">
          <template #table>
            <a-table :data="result.items" :loading="loading || initialLoading" :pagination="false" row-key="name">
              <template #columns>
                <a-table-column title="服务">
                  <template #cell="{ record }">
                    <div class="[overflow-wrap:anywhere]">
                      {{ record.name }}
                    </div>
                    <div v-if="record.description" class="text-xs text-[var(--color-text-2)]">
                      {{ record.description }}
                    </div>
                  </template>
                </a-table-column>
                <a-table-column title="运行状态" :width="120">
                  <template #cell="{ record }">
                    <status-indicator v-bind="statusOf(activeStates, record.active)" />
                  </template>
                </a-table-column>
                <a-table-column title="开机自启" :width="120">
                  <template #cell="{ record }">
                    <status-indicator v-bind="statusOf(bootStates, record.boot)" />
                  </template>
                </a-table-column>
                <a-table-column title="操作" :width="115">
                  <template #cell="{ record }">
                    <a-button size="mini" @click="open(record.name)">
                      <template #icon>
                        <icon-file />
                      </template>
                      详情
                    </a-button>
                  </template>
                </a-table-column>
              </template>
              <template #empty>
                <a-empty v-if="!listError" description="暂无匹配的服务" />
              </template>
            </a-table>
          </template>
          <template #cards>
            <div class="grid min-w-0 gap-3 @min-[38rem]:grid-cols-2">
              <a-empty v-if="!loading && !listError && !result.items.length" class="col-span-full" description="暂无匹配的服务" />
              <article v-for="item in result.items" :key="item.name" class="flex min-w-0 flex-col rounded-md border border-solid border-divider bg-surface p-3 [overflow-wrap:anywhere]">
                <h2 class="m-0 text-sm font-semibold">
                  {{ item.name }}
                </h2>
                <p v-if="item.description" class="my-1 text-xs text-[var(--color-text-2)]">
                  {{ item.description }}
                </p>
                <dl class="m-0 mt-auto flex flex-wrap gap-x-4 gap-y-2 pt-3 text-sm">
                  <div class="flex min-w-0 flex-[1_1_8rem] items-center gap-2">
                    <dt class="shrink-0">
                      运行状态
                    </dt>
                    <dd class="m-0 min-w-0">
                      <status-indicator v-bind="statusOf(activeStates, item.active)" />
                    </dd>
                  </div>
                  <div class="flex min-w-0 flex-[1_1_8rem] items-center gap-2">
                    <dt class="shrink-0">
                      开机自启
                    </dt>
                    <dd class="m-0 min-w-0">
                      <status-indicator v-bind="statusOf(bootStates, item.boot)" />
                    </dd>
                  </div>
                </dl>
                <div class="pt-3">
                  <div class="border-0 border-t border-solid border-divider pt-2">
                    <a-button size="mini" @click="open(item.name)">
                      <template #icon>
                        <icon-file />
                      </template>
                      详情
                    </a-button>
                  </div>
                </div>
              </article>
            </div>
          </template>
        </responsive-management-list>
      </div>
    </a-card>
    <a-drawer :visible="Boolean(selected)" width="min(42rem, 100vw)" :footer="false" :body-style="{ display: 'flex', flexDirection: 'column' }" :title="selected" @cancel="close">
      <a-alert v-if="detailError" type="error">
        {{ detailError }}
      </a-alert>
      <a-skeleton v-if="detailLoading" animation>
        <a-skeleton-line :rows="4" />
      </a-skeleton>
      <div v-if="detail" class="flex min-h-0 flex-1 flex-col gap-5">
        <div class="shrink-0">
          <p v-if="detail.description" class="mt-0">
            {{ detail.description }}
          </p>
          <dl class="grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-2 text-sm [overflow-wrap:anywhere]">
            <dt>运行状态</dt><dd class="m-0">
              <status-indicator v-bind="statusOf(activeStates, detail.active)" /> <span v-if="detail.sub">· {{ detail.sub }}</span>
            </dd>
            <dt class="self-center">
              开机自启
            </dt><dd class="m-0 flex flex-wrap items-center gap-2">
              <status-indicator v-bind="statusOf(bootStates, detail.boot)" />
              <a-switch
                v-if="!detail.protected && (canApply(detail, 'enable') || canApply(detail, 'disable'))"
                size="small"
                aria-label="开机自启"
                :model-value="detail.boot !== 'disabled'"
                :before-change="requestBootChange"
                :disabled="Boolean(pending) || applying"
              />
            </dd>
            <template v-if="detail.fragment">
              <dt class="self-center">
                单元文件
              </dt><dd class="m-0 flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
                <code>{{ detail.fragment }}</code>
                <a-button size="mini" @click="viewUnitFiles">
                  <template #icon>
                    <icon-file />
                  </template>
                  查看单元文件
                </a-button>
              </dd>
            </template>
            <template v-if="detail.aliases?.length">
              <dt>别名</dt><dd class="m-0">
                {{ detail.aliases.join('、') }}
              </dd>
            </template>
          </dl>
          <p v-if="detail.protected" class="mb-0 text-sm text-[var(--color-text-2)]">
            关键服务，仅供查看。
          </p>
          <div v-else class="flex flex-wrap gap-2">
            <a-button v-for="item in runtimeActions" :key="item.key" :status="item.key === 'stop' ? 'danger' : undefined" :disabled="Boolean(pending) || !canApply(detail, item.key)" @click="pending = item.key">
              <template #icon>
                <component :is="item.icon" />
              </template>
              {{ item.label }}
            </a-button>
          </div>
        </div>
        <log-viewer
          :key="detail.name"
          :entries="logs"
          :follow="logFollowing"
          label="服务日志内容"
          :empty-text="logEmptyText"
          class="min-h-36! flex-1"
          @update:follow="setLogFollowing"
          @reach-start="loadOlderLogs"
        >
          <template #title>
            <h2 class="m-0 text-base font-semibold">
              服务日志
            </h2>
          </template>
          <template #actions>
            <span v-if="historyLoading" role="status" class="text-xs text-[var(--color-text-2)]">正在读取更早的日志…</span>
            <label class="flex items-center gap-2 text-sm">
              实时跟随
              <a-switch size="small" :model-value="logFollowing" aria-label="实时跟随" @change="setLogFollowing($event === true)" />
            </label>
            <span v-if="logs.length && logFollowing && logState === 'connecting' && showLogFeedback" class="text-xs text-[var(--color-text-2)]">连接中</span>
          </template>
          <template #notice>
            <p v-if="logError || historyError" class="mt-0 text-sm text-[var(--color-text-2)]">
              {{ logError || historyError }}
            </p>
          </template>
          <template #prefix="{ entry }">
            <time class="text-[var(--color-text-2)]">{{ new Date(entry.time).toLocaleString() }}</time>{{ ' ' }}
          </template>
        </log-viewer>
      </div>
    </a-drawer>
    <app-modal v-model:visible="unitFilesVisible" width="56rem" title="单元文件" :footer="false">
      <a-skeleton v-if="unitFilesLoading" animation>
        <a-skeleton-line :rows="8" />
      </a-skeleton>
      <a-alert v-else-if="unitFilesError" type="error">
        {{ unitFilesError }}
      </a-alert>
      <a-scrollbar v-else class="max-h-[65dvh] overflow-auto rounded-md border border-solid border-divider bg-surface">
        <pre class="m-0 p-3 text-xs whitespace-pre-wrap [overflow-wrap:anywhere]"><code><template v-for="(part, index) in highlightedUnitFile" :key="index"><span v-if="part.color" :class="part.color">{{ part.text }}</span><template v-else>{{ part.text }}</template></template></code></pre>
      </a-scrollbar>
    </app-modal>
    <app-modal :visible="Boolean(pending)" :title="actionLabel" :ok-text="actionLabel" :ok-loading="applying" :mask-closable="false" @cancel="cancelAction" @ok="apply">
      <p class="mt-0">
        {{ confirmation }}
      </p>
      <a-alert v-if="actionError" type="error">
        {{ actionError }}
      </a-alert>
    </app-modal>
  </section>
</template>

<script setup lang="ts">
import type { ManagementPageSize } from '@/utils/managementPage'
import type { ServiceAction, ServiceLog, SystemService } from '@/utils/systemService'
import { IconFile, IconPause, IconPlayArrow, IconPoweroff, IconRefresh, IconSearch } from '@arco-design/web-vue/es/icon'
import { computed, onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue'
import { AuthResponseError } from '@/utils/auth'
import { useManagementPage } from '@/utils/managementPage'
import { systemServices } from '@/utils/systemService'

interface Status { label: string, tone: 'green' | 'orange' | 'blue' | 'red' | 'gray' }
const emit = defineEmits<{ sessionChanged: [] }>()

const activeStates: Record<string, Status> = {
  active: { label: '运行中', tone: 'green' },
  inactive: { label: '未运行', tone: 'gray' },
  failed: { label: '失败', tone: 'red' },
  activating: { label: '启动中', tone: 'blue' },
  deactivating: { label: '停止中', tone: 'orange' },
  reloading: { label: '重载中', tone: 'blue' },
}
const bootStates: Record<string, Status> = {
  'enabled': { label: '已启用', tone: 'green' },
  'enabled-runtime': { label: '临时启用', tone: 'blue' },
  'disabled': { label: '未启用', tone: 'gray' },
  'static': { label: '静态', tone: 'gray' },
  'masked': { label: '已屏蔽', tone: 'red' },
  'masked-runtime': { label: '临时屏蔽', tone: 'red' },
}

const actions = [
  { key: 'start', label: '启动', icon: IconPlayArrow },
  { key: 'stop', label: '停止', icon: IconPause },
  { key: 'restart', label: '重启', icon: IconRefresh },
  { key: 'enable', label: '启用自启', icon: IconPoweroff },
  { key: 'disable', label: '关闭自启', icon: IconPoweroff },
] as const
const runtimeActions = actions.filter(item => item.key !== 'enable' && item.key !== 'disable')

const query = ref('')
const active = ref('')
const boot = ref('')
const submittedQuery = ref('')
const { result, pageSize, loading, initialLoading, loadPage } = useManagementPage<SystemService>((page, size) => systemServices.list(page, size, { q: submittedQuery.value, active: active.value, boot: boot.value }))
const listError = ref('')
const detailError = ref('')
const detailLoading = ref(false)
const selected = ref('')
const detail = shallowRef<SystemService>()
const pending = ref<ServiceAction>()
const applying = ref(false)
const actionError = ref('')
const unitFilesVisible = ref(false)
const unitFilesLoading = ref(false)
const unitFilesContent = ref('')
const highlightedUnitFile = computed(() =>
  unitFilesContent.value.split(/(\r\n|[\r\n])/).flatMap((line, index) => {
    if (index % 2 === 1) {
      return [
        { text: line },
      ]
    }
    if (/^\s*[#;]/.test(line)) {
      return [
        { text: line, color: 'text-[var(--log-muted)]' },
      ]
    }
    if (/^\s*\[[^\]]+\]\s*$/.test(line)) {
      return [
        { text: line, color: 'font-semibold text-[var(--log-info)]' },
      ]
    }

    const assignment = /^(\s*[A-Z][A-Z0-9]*)(\s*=)(.*)$/i.exec(line)
    if (!assignment) {
      return [
        { text: line },
      ]
    }

    return [
      { text: assignment[1], color: 'text-[var(--log-warning)]' },
      { text: assignment[2] },
      { text: assignment[3], color: 'text-[var(--code-value)]' },
    ]
  }),
)
const unitFilesError = ref('')
let unitFilesRequest = 0
const actionLabel = computed(() => actions.find(action => action.key === pending.value)?.label ?? '')
const confirmation = computed(() => {
  const name = detail.value?.name
  if (pending.value === 'stop' || pending.value === 'restart')
    return `${actionLabel.value} ${name} 会中断该服务提供的功能。确认继续？`
  return `确认${actionLabel.value} ${name}？`
})

const logs = shallowRef<ServiceLog[]>([])
const logState = ref<'connecting' | 'live'>('connecting')
const logError = ref('')
const logFollowing = ref(true)
const showLogFeedback = ref(false)
const logEmptyText = computed(() => {
  if (!logFollowing.value)
    return '暂无日志'
  if (!showLogFeedback.value)
    return ''
  return logState.value === 'connecting'
    ? '正在读取日志…'
    : '暂无日志'
})

watch([logFollowing, logState], ([following], _, onCleanup) => {
  showLogFeedback.value = false
  if (!following)
    return
  const timer = window.setTimeout(() => {
    showLogFeedback.value = true
  }, 350)
  onCleanup(() => window.clearTimeout(timer))
}, { immediate: true })
let resetLogCursor = false
const historyLoading = ref(false)
const historyError = ref('')
let historyExhausted = false
let historyRequest: AbortController | undefined
let stream: EventSource | undefined
let detailRequest = 0

function statusOf(states: Record<string, Status>, key: string): Status {
  return Object.hasOwn(states, key)
    ? states[key]!
    : {
        label: key && key !== 'unknown'
          ? key
          : '未知',
        tone: 'gray',
      }
}

function message(error: unknown) {
  if (error instanceof AuthResponseError && error.status === 401)
    emit('sessionChanged')
  return error instanceof AuthResponseError
    ? error.message
    : '请求失败，请重试。'
}

function submitSearch(value = query.value) {
  submittedQuery.value = value.trim()
  void load(1)
}

async function load(page = result.value.page, size?: ManagementPageSize) {
  listError.value = ''
  try {
    await loadPage(page, size)
  }
  catch (error) {
    listError.value = message(error)
  }
}

function canApply(unit: SystemService, action: ServiceAction) {
  if (unit.protected || unit.load !== 'loaded')
    return false
  switch (action) {
    case 'start': return unit.canStart && ['inactive', 'failed'].includes(unit.active)
    case 'stop': return unit.canStop && unit.active === 'active'
    case 'restart': return unit.canStart && unit.canStop && unit.active === 'active'
    case 'enable': return ['disabled', 'enabled-runtime'].includes(unit.boot)
    case 'disable': return ['enabled', 'enabled-runtime'].includes(unit.boot)
  }
}

async function readDetail(name: string, follow = false) {
  const id = ++detailRequest
  detailError.value = ''
  if (follow)
    detailLoading.value = true
  try {
    const unit = await systemServices.detail(name)
    if (id !== detailRequest)
      return
    detail.value = unit
    if (follow)
      setLogFollowing(true)
  }
  catch (error) {
    if (id === detailRequest)
      detailError.value = message(error)
  }
  finally {
    if (id === detailRequest)
      detailLoading.value = false
  }
}

function open(name: string) {
  close()
  selected.value = name
  void readDetail(name, true)
}

function requestBootChange() {
  if (detail.value) {
    pending.value = detail.value.boot === 'disabled'
      ? 'enable'
      : 'disable'
  }
  return false
}

async function viewUnitFiles() {
  if (!detail.value)
    return
  const id = ++unitFilesRequest
  unitFilesVisible.value = true
  unitFilesLoading.value = true
  unitFilesError.value = ''
  unitFilesContent.value = ''
  try {
    const { content } = await systemServices.unitFiles(detail.value.name)
    if (id === unitFilesRequest)
      unitFilesContent.value = content
  }
  catch (error) {
    if (id === unitFilesRequest)
      unitFilesError.value = message(error)
  }
  finally {
    if (id === unitFilesRequest)
      unitFilesLoading.value = false
  }
}

function close() {
  resetLogHistory()
  ++unitFilesRequest
  unitFilesVisible.value = false
  ++detailRequest
  stream?.close()
  stream = undefined
  selected.value = ''
  detail.value = undefined
  logs.value = []
  logFollowing.value = false
  resetLogCursor = false
  pending.value = undefined
  actionError.value = ''
}

function setLogFollowing(follow: boolean) {
  logFollowing.value = follow
  stream?.close()
  stream = undefined
  logError.value = ''
  if (follow) {
    resetLogHistory()
    connect()
  }
}

function resetLogHistory() {
  historyRequest?.abort()
  historyRequest = undefined
  historyLoading.value = false
  historyError.value = ''
  historyExhausted = false
}

async function loadOlderLogs() {
  const before = logs.value[0]?.cursor
  if (!before || !detail.value || logFollowing.value || historyLoading.value || historyExhausted)
    return
  const request = new AbortController()
  historyRequest = request
  historyLoading.value = true
  historyError.value = ''
  try {
    const { items, hasMore } = await systemServices.olderLogs(detail.value.name, before, request.signal)
    if (historyRequest !== request)
      return
    const current = new Set(logs.value.map(entry => entry.cursor))
    const older = items.filter(entry => !current.has(entry.cursor))
    historyExhausted = !hasMore || older.length === 0
    logs.value = [
      ...older,
      ...logs.value,
    ]
  }
  catch (error) {
    if (historyRequest === request)
      historyError.value = message(error)
  }
  finally {
    if (historyRequest === request) {
      historyRequest = undefined
      historyLoading.value = false
    }
  }
}

function connect() {
  if (!detail.value)
    return
  const cursor = resetLogCursor
    ? ''
    : logs.value.at(-1)?.cursor ?? ''
  const connection = systemServices.logs(detail.value.name, cursor)
  stream = connection
  logError.value = ''
  logState.value = 'connecting'
  connection.onopen = () => {
    if (stream === connection)
      logState.value = 'live'
  }
  connection.onmessage = (event) => {
    if (stream !== connection)
      return
    if (resetLogCursor) {
      logs.value = []
      resetLogCursor = false
    }
    const entry: ServiceLog = JSON.parse(event.data)
    if (logs.value.some(item => item.cursor === entry.cursor))
      return
    logs.value = [
      ...logs.value.slice(-499),
      entry,
    ]
  }
  connection.onerror = () => {
    if (stream !== connection)
      return
    if (connection.readyState === EventSource.CLOSED) {
      setLogFollowing(false)
      logError.value = '日志连接已断开，可开启实时跟随重新连接。'
    }
    else {
      logState.value = 'connecting'
    }
  }
  connection.addEventListener('journal-error', (event) => {
    if (stream !== connection)
      return
    setLogFollowing(false)
    resetLogCursor = true
    logError.value = (event as MessageEvent<string>).data
  })
}

function cancelAction() {
  if (!applying.value) {
    pending.value = undefined
    actionError.value = ''
  }
}

async function apply() {
  const unit = detail.value
  const action = pending.value
  if (!unit || !action || applying.value)
    return
  const id = detailRequest
  applying.value = true
  actionError.value = ''
  try {
    await systemServices.apply(unit.name, action)
    if (id === detailRequest) {
      pending.value = undefined
      void readDetail(unit.name)
    }
    void load()
  }
  catch (error) {
    if (id === detailRequest)
      actionError.value = message(error)
  }
  finally {
    applying.value = false
  }
}

onMounted(() => load(1))
onBeforeUnmount(close)
</script>
