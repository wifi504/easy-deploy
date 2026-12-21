<template>
  <section class="mx-auto grid w-full max-w-5xl min-w-0 grid-cols-1 gap-5">
    <header class="flex flex-wrap items-center justify-between gap-3">
      <h1 class="m-0 text-2xl font-semibold">
        防火墙管理
      </h1>
      <a-button :loading="loading" @click="load(result.page)">
        <template #icon>
          <icon-refresh />
        </template>
        刷新
      </a-button>
    </header>
    <a-alert v-if="error" type="error">
      {{ error }}
    </a-alert>
    <configuration-trial-card
      v-if="trial"
      title="试用变更 · 防火墙"
      :deadline="trial.deadline"
      guidance="请确认面板仍可访问，并从另一终端验证新的 SSH 连接。"
      :busy="resolving"
      :error="resolutionError"
      @confirm="resolveTrial('confirm')"
      @rollback="resolveTrial('rollback')"
    />
    <a-card v-if="(!error && initialLoading) || backends.length" title="防火墙状态" :aria-busy="loading || initialLoading">
      <div class="grid gap-3 @min-[30rem]:grid-cols-2 @min-[45rem]:grid-cols-3">
        <template v-if="initialLoading">
          <card-skeleton v-for="index in 4" :key="index" :widths="['34%', '70%', '53%']" class="min-h-[100px]" />
        </template>
        <article v-for="backend in backends" :key="backend.name" class="min-w-0 rounded-md border border-solid border-divider p-3">
          <h2 class="m-0 mb-2 text-sm font-semibold">
            {{ backend.name }}
          </h2>
          <dl class="m-0 grid grid-cols-[auto_minmax(0,1fr)] gap-x-2 gap-y-1 text-sm">
            <dt class="text-[var(--color-text-2)]">
              运行状态
            </dt>
            <dd class="m-0">
              <status-indicator :label="runtimeStatuses[backend.runtime]?.label ?? '未知'" :tone="runtimeStatuses[backend.runtime]?.tone" />
            </dd>
            <dt class="text-[var(--color-text-2)]">
              开机自启
            </dt>
            <dd class="m-0">
              <status-indicator v-if="bootStatuses[backend.boot]" :label="bootStatuses[backend.boot].label" :tone="bootStatuses[backend.boot].tone" />
              <a-tooltip v-else content="没有查到明确的开机自启状态，当前是否生效请看运行状态">
                <span tabindex="0"><status-indicator label="未知" /></span>
              </a-tooltip>
            </dd>
          </dl>
          <div v-if="backend.name === 'UFW' && canManage" class="mt-3 flex flex-wrap gap-2">
            <disabled-action-hint :reason="trialLockReason">
              <a-button :class="{ 'pointer-events-none': !!trial }" type="secondary" size="mini" :status="ufwActive ? 'warning' : 'success'" :disabled="!!trial" @click="openRuleForm(ufwActive ? 'disable' : 'enable')">
                <template #icon>
                  <icon-poweroff />
                </template>
                {{ ufwActive ? '停用' : '启用' }}
              </a-button>
            </disabled-action-hint>
            <disabled-action-hint :reason="trialLockReason">
              <a-button :class="{ 'pointer-events-none': !!trial }" type="secondary" size="mini" :disabled="!!trial" @click="openRuleForm('policy')">
                <template #icon>
                  <icon-settings />
                </template>
                默认策略
              </a-button>
            </disabled-action-hint>
            <disabled-action-hint v-if="!ufwActive" :reason="trialLockReason">
              <a-button :class="{ 'pointer-events-none': !!trial }" type="secondary" size="mini" :disabled="!!trial" @click="openRuleForm('initialize')">
                <template #icon>
                  <icon-plus />
                </template>
                初始化
              </a-button>
            </disabled-action-hint>
          </div>
          <div v-if="backend.name === 'firewalld' && canManageFirewalld" class="mt-3 flex flex-wrap gap-2">
            <disabled-action-hint :reason="trialLockReason">
              <a-button :class="{ 'pointer-events-none': !!trial }" type="secondary" size="mini" :status="backend.runtime === 'active' ? 'warning' : 'success'" :disabled="!!trial" @click="openRuleForm(backend.runtime === 'active' ? 'disable' : 'enable', 'firewalld')">
                <template #icon>
                  <icon-poweroff />
                </template>
                {{ backend.runtime === 'active' ? '停用' : '启用' }}
              </a-button>
            </disabled-action-hint>
            <template v-if="backend.runtime === 'active'">
              <disabled-action-hint :reason="trialLockReason">
                <a-button :class="{ 'pointer-events-none': !!trial }" type="secondary" size="mini" :disabled="!!trial" @click="openRuleForm('policy', 'firewalld')">
                  <template #icon>
                    <icon-settings />
                  </template>
                  默认策略
                </a-button>
              </disabled-action-hint>
            </template>
            <disabled-action-hint v-else :reason="trialLockReason">
              <a-button :class="{ 'pointer-events-none': !!trial }" type="secondary" size="mini" :disabled="!!trial" @click="openRuleForm('initialize', 'firewalld')">
                <template #icon>
                  <icon-plus />
                </template>
                初始化
              </a-button>
            </disabled-action-hint>
          </div>
          <disabled-action-hint v-if="(backend.name === 'iptables-legacy' || backend.name === 'iptables-nft') && native?.available?.includes(backend.name)" :reason="trialLockReason">
            <a-button :class="{ 'pointer-events-none': !!trial }" class="mt-3" type="secondary" size="mini" :disabled="!!trial" @click="openRuleForm('initialize', backend.name)">
              <template #icon>
                <icon-plus />
              </template>
              初始化
            </a-button>
          </disabled-action-hint>
        </article>
      </div>
    </a-card>
    <a-card v-if="native?.engine" title="主机防火墙配置">
      <div class="flex flex-wrap items-center gap-2">
        <status-indicator :tone="native.enabled ? 'green' : 'gray'" :label="native.enabled ? '已启用' : '已停用'" />
        <span>默认入站 {{ actionLabels[native.incoming] }} · 默认出站 {{ actionLabels[native.outgoing] }}</span>
      </div>
      <div class="mt-3 flex flex-wrap gap-2">
        <disabled-action-hint :reason="trialLockReason">
          <a-button :class="{ 'pointer-events-none': !!trial }" type="secondary" size="mini" :status="native.enabled ? 'warning' : 'success'" :disabled="!!trial" @click="openRuleForm(native.enabled ? 'disable' : 'enable', native.engine)">
            <template #icon>
              <icon-poweroff />
            </template>
            {{ native.enabled ? '停用' : '启用' }}
          </a-button>
        </disabled-action-hint>
        <disabled-action-hint :reason="trialLockReason">
          <a-button :class="{ 'pointer-events-none': !!trial }" type="secondary" size="mini" :disabled="!!trial" @click="openRuleForm('policy', native.engine)">
            <template #icon>
              <icon-settings />
            </template>
            默认策略
          </a-button>
        </disabled-action-hint>
      </div>
    </a-card>
    <disabled-action-hint v-else-if="native?.available?.length && !canManage" :reason="trialLockReason">
      <a-button :class="{ 'pointer-events-none': !!trial }" class="justify-self-start" type="primary" :disabled="!!trial" @click="openRuleForm('initialize', native.available[0])">
        <template #icon>
          <icon-plus />
        </template>
        初始化防火墙
      </a-button>
    </disabled-action-hint>
    <a-alert v-if="warnings.length" type="warning">
      <ul class="m-0 grid gap-1 pl-4">
        <li v-for="warning in warnings" :key="warning">
          {{ warning }}
        </li>
      </ul>
    </a-alert>
    <a-card v-if="!error" :body-style="{ padding: 0 }">
      <a-tabs :active-key="direction" @change="changeDirection">
        <template #extra>
          <div v-if="ruleBackends.length" class="mr-4 shrink-0">
            <disabled-action-hint :reason="trialLockReason">
              <a-dropdown v-if="ruleBackends.length > 1" trigger="click" position="br" popup-container="body" @select="selectRuleBackend">
                <a-button :class="{ 'pointer-events-none': !!trial }" type="primary" size="small" :disabled="loading || !!trial">
                  <template #icon>
                    <icon-plus />
                  </template>
                  新增规则
                </a-button>
                <template #content>
                  <a-doption v-for="backend in ruleBackends" :key="backend" :value="backend">
                    {{ backend }}
                  </a-doption>
                </template>
              </a-dropdown>
              <a-button v-else :class="{ 'pointer-events-none': !!trial }" type="primary" size="small" :disabled="loading || !!trial" @click="selectRuleBackend(ruleBackends[0])">
                <template #icon>
                  <icon-plus />
                </template>
                新增规则
              </a-button>
            </disabled-action-hint>
          </div>
        </template>
        <a-tab-pane v-for="tab in ruleTabs" :key="tab.key" :title="tab.title">
          <responsive-management-list v-if="tab.key === direction" class="px-4 pb-4" wide :loading="loading" :initial-loading="initialLoading || directionLoading" :card-skeleton-widths="['35%', '52%', '45%']" :page="result.page" :page-size="pageSize" :total="result.total" :total-pages="result.totalPages" :has-next="result.hasNext" @page-change="load" @page-size-change="load(1, $event)">
            <template #table>
              <a-table :data="visibleRules" :loading="loading || initialLoading || directionLoading" :pagination="false" row-key="id">
                <template #columns>
                  <a-table-column title="规则视图" :width="180">
                    <template #cell="{ record }">
                      <span>{{ record.source }}</span>
                      <p v-if="record.scope" class="m-0 text-xs text-[var(--color-text-2)] [overflow-wrap:anywhere]">
                        {{ record.scope }}
                      </p>
                    </template>
                  </a-table-column>
                  <a-table-column title="动作" :width="90">
                    <template #cell="{ record }">
                      {{ actionLabels[record.action] ?? record.action }}
                    </template>
                  </a-table-column>
                  <a-table-column title="协议 / 端口" :width="220">
                    <template #cell="{ record }">
                      <span class="[overflow-wrap:anywhere]">{{ endpoint(record) }}</span>
                    </template>
                  </a-table-column>
                  <a-table-column :title="peerLabel" data-index="peer" :width="170">
                    <template #cell="{ record }">
                      <span class="[overflow-wrap:anywhere]">{{ record.peer || '—' }}</span>
                    </template>
                  </a-table-column>
                  <a-table-column title="说明">
                    <template #cell="{ record }">
                      <span class="[overflow-wrap:anywhere]">{{ record.description || '—' }}</span>
                    </template>
                  </a-table-column>
                  <a-table-column v-if="visibleRules.some(rule => rule.editable || rule.source === 'nf_tables')" title="操作" :width="176">
                    <template #cell="{ record }">
                      <div v-if="record.editable" class="flex items-center gap-2 whitespace-nowrap">
                        <disabled-action-hint :reason="trialLockReason">
                          <a-button :class="{ 'pointer-events-none': !!trial }" size="mini" type="secondary" :disabled="!!trial" @click="openRuleForm('edit', record.source, record.editable)">
                            <template #icon>
                              <icon-edit />
                            </template>
                            编辑
                          </a-button>
                        </disabled-action-hint>
                        <disabled-action-hint :reason="trialLockReason">
                          <a-button :class="{ 'pointer-events-none': !!trial }" size="mini" type="secondary" status="danger" :disabled="!!trial" @click="openRuleForm('delete', record.source, record.editable)">
                            <template #icon>
                              <icon-delete />
                            </template>
                            删除
                          </a-button>
                        </disabled-action-hint>
                      </div>
                      <a-tooltip v-else-if="record.source === 'nf_tables'" content="归属未确认的内核规则仅供查看">
                        <span class="inline-block" tabindex="0">
                          <a-button class="pointer-events-none" type="secondary" size="mini" disabled>
                            <template #icon><icon-lock /></template>
                            只读
                          </a-button>
                        </span>
                      </a-tooltip>
                    </template>
                  </a-table-column>
                </template>
              </a-table>
            </template>
            <template #cards>
              <div class="grid min-w-0 gap-3 @min-[38rem]:grid-cols-2">
                <a-empty v-if="!visibleRules.length" class="col-span-full" description="未读到此方向的规则" />
                <article v-for="rule in visibleRules" :key="rule.id" class="min-w-0 rounded-md border border-solid border-divider bg-surface p-3 [overflow-wrap:anywhere]">
                  <header class="flex flex-wrap items-center gap-2">
                    <h2 class="m-0 text-sm font-semibold">
                      {{ actionLabels[rule.action] ?? rule.action }}
                    </h2>
                    <a-tag>{{ rule.source }}</a-tag>
                  </header>
                  <p v-if="rule.scope" class="my-2 text-xs text-[var(--color-text-2)]">
                    {{ rule.scope }}
                  </p>
                  <dl class="mb-0 grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-2 text-sm">
                    <dt>协议 / 端口</dt>
                    <dd class="m-0">
                      {{ endpoint(rule) }}
                    </dd>
                    <dt>{{ peerLabel }}</dt>
                    <dd class="m-0">
                      {{ rule.peer || '—' }}
                    </dd>
                    <dt v-if="rule.description">
                      说明
                    </dt>
                    <dd v-if="rule.description" class="m-0">
                      {{ rule.description }}
                    </dd>
                  </dl>
                  <div v-if="rule.editable || rule.source === 'nf_tables'" class="mt-3 flex flex-wrap items-center gap-1 border-0 border-t border-solid border-divider pt-2">
                    <template v-if="rule.editable">
                      <disabled-action-hint :reason="trialLockReason">
                        <a-button :class="{ 'pointer-events-none': !!trial }" size="mini" type="secondary" :disabled="!!trial" @click="openRuleForm('edit', rule.source, rule.editable)">
                          <template #icon>
                            <icon-edit />
                          </template>
                          编辑
                        </a-button>
                      </disabled-action-hint>
                      <disabled-action-hint :reason="trialLockReason">
                        <a-button :class="{ 'pointer-events-none': !!trial }" size="mini" type="secondary" status="danger" :disabled="!!trial" @click="openRuleForm('delete', rule.source, rule.editable)">
                          <template #icon>
                            <icon-delete />
                          </template>
                          删除
                        </a-button>
                      </disabled-action-hint>
                    </template>
                    <a-tooltip v-else content="归属未确认的内核规则仅供查看">
                      <span class="inline-block" tabindex="0">
                        <a-button class="pointer-events-none" type="secondary" size="mini" disabled>
                          <template #icon><icon-lock /></template>
                          只读
                        </a-button>
                      </span>
                    </a-tooltip>
                  </div>
                </article>
              </div>
            </template>
          </responsive-management-list>
        </a-tab-pane>
      </a-tabs>
    </a-card>
    <a-modal v-model:visible="ruleFormOpen" width="min(480px, calc(100vw - 24px))" :title="operationLabels[operation]" ok-text="试用变更" :on-before-ok="saveRule" :mask-closable="false">
      <p class="mt-0">
        试用变更会立即生效。请在 3 分钟内验证面板和 SSH 连接并确认保留，超时会自动回退。
      </p>
      <p v-if="operation === 'delete' && previousRule">
        试用变更将删除 {{ actionLabels[previousRule.action] }} {{ previousRule.protocol.toUpperCase() }}/{{ previousRule.port }} 的规则。
      </p>
      <a-form v-if="operation === 'add' || operation === 'edit'" :model="ruleForm" layout="vertical">
        <a-form-item field="action" label="动作">
          <a-radio-group v-model="ruleForm.action">
            <a-radio v-for="action in actions" :key="action" :value="action">
              {{ actionLabels[action] }}
            </a-radio>
          </a-radio-group>
        </a-form-item>
        <a-form-item field="protocol" label="协议">
          <a-radio-group v-model="ruleForm.protocol">
            <a-radio value="tcp">
              TCP
            </a-radio>
            <a-radio value="udp">
              UDP
            </a-radio>
          </a-radio-group>
        </a-form-item>
        <a-form-item field="port" label="端口" required>
          <a-input v-model.trim="ruleForm.port" placeholder="单个端口或范围，如 8080-8090" :max-length="11" />
        </a-form-item>
        <a-form-item field="peer" :label="ruleForm.direction === 'in' ? '来源 IP / CIDR' : '目标 IP / CIDR'">
          <a-input v-model.trim="ruleForm.peer" placeholder="留空表示任意地址" :max-length="64" />
        </a-form-item>
        <a-form-item v-if="selectedBackend === 'UFW' && operation === 'edit'" field="local" label="本机 IP / CIDR">
          <a-input v-model.trim="ruleForm.local" placeholder="留空表示任意本机地址" :max-length="64" />
        </a-form-item>
        <a-form-item v-if="selectedBackend !== 'firewalld'" field="remark" label="备注">
          <a-input v-model.trim="ruleForm.remark" :max-length="120" />
        </a-form-item>
      </a-form>
      <a-form v-if="operation === 'policy' || operation === 'initialize'" :model="settingsForm" layout="vertical">
        <template v-if="operation === 'policy'">
          <a-form-item field="direction" label="方向">
            <a-radio-group v-model="settingsForm.direction">
              <a-radio value="incoming">
                入站
              </a-radio>
              <a-radio value="outgoing">
                出站
              </a-radio>
            </a-radio-group>
          </a-form-item>
          <a-form-item field="policy" label="默认策略">
            <a-radio-group v-model="settingsForm.policy">
              <a-radio v-for="action in actions" :key="action" :value="action">
                {{ actionLabels[action] }}
              </a-radio>
            </a-radio-group>
          </a-form-item>
        </template>
        <a-form-item v-else field="ports" label="面板与 SSH 的 TCP 端口" required>
          <a-input v-model.trim="settingsForm.ports" placeholder="用逗号分隔端口，如 10086,22" />
          <template #extra>
            初始化后，默认丢弃入站连接并允许出站连接。
          </template>
        </a-form-item>
      </a-form>
      <a-alert v-if="ruleFormError" type="error">
        {{ ruleFormError }}
      </a-alert>
    </a-modal>
  </section>
</template>

<script setup lang="ts">
import type { FirewallAction, FirewallBackend, FirewallChange, FirewallDirection, FirewallEngine, FirewallOperation, FirewallRule, FirewallRuleInput, FirewallTrial, NativeFirewall } from '@/utils/firewall'
import type { ManagementPageSize } from '@/utils/managementPage'
import { IconDelete, IconEdit, IconLock, IconPlus, IconPoweroff, IconRefresh, IconSettings } from '@arco-design/web-vue/es/icon'
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { AuthResponseError } from '@/utils/auth'
import { finishFirewallTrial, readFirewallRules, startFirewallTrial } from '@/utils/firewall'
import { useManagementPage } from '@/utils/managementPage'

const emit = defineEmits<{ sessionChanged: [] }>()
const direction = ref<FirewallDirection>('in')
const ruleTabs = [
  { key: 'in', title: '入站规则' },
  { key: 'out', title: '出站规则' },
] as const
const loadedDirection = ref<FirewallDirection>()
const backends = ref<FirewallBackend[]>([])
const warnings = ref<string[]>([])
const error = ref('')
const canManage = ref(false)
const canManageFirewalld = ref(false)
const selectedBackend = ref<FirewallEngine>('UFW')
const native = ref<NativeFirewall>()
const initialPorts = ref<number[]>([])
const previousRule = ref<FirewallRuleInput>()
const ufwActive = computed(() => canManage.value && backends.value.some(backend => backend.name === 'UFW' && backend.runtime === 'active'))
const ruleBackends = computed(() => {
  const available: FirewallEngine[] = []
  if (ufwActive.value)
    available.push('UFW')
  if (canManageFirewalld.value && backends.value.some(backend => backend.name === 'firewalld' && backend.runtime === 'active'))
    available.push('firewalld')
  if (native.value?.engine)
    available.push(native.value.engine)
  return available
})
const trial = ref<FirewallTrial>()
const trialLockReason = computed(() => trial.value ? '请先确认或回退当前试用变更，再修改防火墙。' : undefined)
const resolving = ref(false)
const resolutionError = ref('')
const operation = ref<FirewallOperation>('add')
const operationLabels: Record<FirewallOperation, string> = {
  add: '新增规则',
  edit: '编辑规则',
  delete: '删除规则',
  enable: '启用防火墙',
  disable: '停用防火墙',
  policy: '修改默认策略',
  initialize: '初始化防火墙',
}
const actions = ['allow', 'deny', 'reject'] as const
const settingsForm = reactive({ direction: 'incoming' as 'incoming' | 'outgoing', policy: 'deny' as FirewallAction, ports: '' })
const ruleFormOpen = ref(false)
const ruleFormError = ref('')
const ruleForm = reactive<FirewallRuleInput>({
  action: 'allow',
  direction: 'in',
  protocol: 'tcp',
  port: '',
  peer: '',
})
const peerLabel = computed(() => direction.value === 'in'
  ? '来源'
  : '目标')
interface FirewallStatus { label: string, tone: 'green' | 'blue' | 'gray' }

const runtimeStatuses: Record<string, FirewallStatus> = {
  active: { label: '管理器运行中', tone: 'green' },
  inactive: { label: '管理器未运行', tone: 'gray' },
  observed: { label: '已检测到规则', tone: 'blue' },
  empty: { label: '未检测到规则', tone: 'gray' },
}
const bootStatuses: Record<string, FirewallStatus> = {
  enabled: { label: '已启用', tone: 'green' },
  disabled: { label: '未启用', tone: 'gray' },
}
const actionLabels: Record<string, string> = {
  allow: '允许',
  accept: '允许',
  deny: '丢弃',
  drop: '丢弃',
  reject: '拒绝',
  limit: '限速',
  custom: '自定义',
  default: '默认',
}

const { result, pageSize, loading, initialLoading, loadPage } = useManagementPage(async (page, size) => readFirewallRules(direction.value, page, size))
const directionLoading = computed(() => loadedDirection.value !== direction.value)
const visibleRules = computed(() => !directionLoading.value
  ? result.value.items
  : [])
let requestID = 0

function endpoint(rule: FirewallRule) {
  return [
    rule.protocol?.toUpperCase(),
    rule.port,
  ].filter(Boolean).join(' / ') || '—'
}

async function load(target: number, size?: ManagementPageSize) {
  const id = ++requestID
  const requestedDirection = direction.value
  error.value = ''
  try {
    const response = await loadPage(target, size)
    if (response && id === requestID) {
      backends.value = response.backends
      canManage.value = response.canManageUFW === true
      canManageFirewalld.value = response.canManageFirewalld === true
      native.value = response.native
      initialPorts.value = response.initialPorts ?? []
      trial.value = response.trial
      warnings.value = response.warnings ?? []
      loadedDirection.value = requestedDirection
    }
  }
  catch (cause) {
    if (cause instanceof AuthResponseError && cause.status === 401)
      emit('sessionChanged')
    error.value = cause instanceof Error
      ? cause.message
      : '无法读取防火墙状态和规则'
  }
}

function changeDirection(value: string | number) {
  if (value === 'in' || value === 'out') {
    direction.value = value
    void load(1)
  }
}

function selectRuleBackend(value: unknown) {
  const backend = ruleBackends.value.find(candidate => candidate === value)
  if (backend !== undefined)
    openRuleForm('add', backend)
}

function openRuleForm(value: FirewallOperation, backend: FirewallEngine | 'nf_tables' = 'UFW', previous?: FirewallRuleInput) {
  if (backend === 'nf_tables')
    return
  operation.value = value
  selectedBackend.value = backend
  previousRule.value = previous
  if (value === 'initialize')
    settingsForm.ports = initialPorts.value.join(',')
  if (value === 'policy' && native.value?.engine === backend) {
    settingsForm.direction = direction.value === 'in'
      ? 'incoming'
      : 'outgoing'
    settingsForm.policy = direction.value === 'in'
      ? native.value.incoming
      : native.value.outgoing
  }
  Object.assign(ruleForm, value === 'edit' && previous
    ? { ...previous, remark: previous.remark ?? '', local: previous.local ?? '' }
    : {
        action: 'allow',
        direction: direction.value,
        protocol: 'tcp',
        port: '',
        peer: '',
        remark: '',
        local: '',
      })
  ruleFormError.value = ''
  ruleFormOpen.value = true
}

function buildChange(): FirewallChange {
  const change: FirewallChange = { operation: operation.value, backend: selectedBackend.value }
  switch (operation.value) {
    case 'add':
    case 'edit':
      change.rule = { ...ruleForm }
      if (operation.value === 'edit')
        change.previous = previousRule.value
      break
    case 'delete':
      change.previous = previousRule.value
      break
    case 'policy':
      change.direction = settingsForm.direction
      change.policy = settingsForm.policy
      break
    case 'initialize':
      change.ports = settingsForm.ports.split(/[,，]/).map(port => Number(port.trim()))
      break
  }
  return change
}

async function saveRule() {
  ruleFormError.value = ''
  try {
    trial.value = await startFirewallTrial(buildChange())
    await load(result.value.page)
    return true
  }
  catch (cause) {
    if (cause instanceof AuthResponseError && cause.status === 401)
      emit('sessionChanged')
    ruleFormError.value = cause instanceof Error
      ? cause.message
      : '防火墙变更失败'
    return false
  }
}

async function resolveTrial(resolution: 'confirm' | 'rollback') {
  if (!trial.value)
    return
  resolutionError.value = ''
  resolving.value = true
  try {
    await finishFirewallTrial(trial.value, resolution)
    await load(result.value.page)
  }
  catch (cause) {
    if (cause instanceof AuthResponseError && cause.status === 401)
      emit('sessionChanged')
    resolutionError.value = cause instanceof Error
      ? cause.message
      : '无法处理防火墙的试用变更'
  }
  finally {
    resolving.value = false
  }
}

watch(trial, (pending, _previous, cleanup) => {
  if (!pending)
    return
  const remaining = new Date(pending.deadline).getTime() - Date.now()
  if (remaining < 0)
    return
  const timer = setTimeout(() => {
    void load(result.value.page)
  }, remaining + 3000)
  cleanup(() => clearTimeout(timer))
})

onMounted(() => load(1))
</script>
