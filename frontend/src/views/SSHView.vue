<template>
  <div class="mx-auto grid w-full max-w-5xl min-w-0 grid-cols-1 gap-5">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <h1 class="m-0 min-w-0 text-xl font-semibold sm:text-2xl">
        SSH / 系统用户管理
      </h1>
      <a-button :loading="loading" @click="load">
        <template #icon>
          <icon-refresh />
        </template>
        刷新
      </a-button>
    </div>
    <a-alert v-if="error" type="error">
      {{ error }}
    </a-alert>
    <template v-else-if="!state || state.ssh?.available">
      <configuration-trial-card
        v-if="state?.pendingUntil"
        title="试用变更 · SSH"
        :deadline="state.pendingUntil"
        guidance="请从另一终端验证新的 SSH 连接。"
        @confirm="openPolicy('confirm')"
        @rollback="openPolicy('rollback')"
      />
      <a-card title="OpenSSH 状态" :aria-busy="!state || loading">
        <dl class="m-0 grid grid-cols-1 gap-3 @min-[24rem]:grid-cols-2 @min-[44rem]:grid-cols-3">
          <template v-if="!state">
            <card-skeleton v-for="index in 6" :key="index" class="min-h-[84px]" />
          </template>
          <div v-for="item in statusItems" :key="item.label" class="min-w-0 rounded-md border border-solid border-divider p-3">
            <dt class="flex min-h-6 items-center justify-between gap-2 text-sm text-[var(--color-text-2)]">
              {{ item.label }}
              <a-tooltip
                v-if="item.key !== 'service' && item.key !== 'socket'"
                :content="state?.pendingUntil ? '请先确认或回退当前试用变更，再修改 SSH 设置。' : `设置${item.label}`"
              >
                <span class="inline-flex" :tabindex="state?.pendingUntil ? 0 : undefined">
                  <a-button type="text" size="mini" :aria-label="`设置${item.label}`" :disabled="!!state?.pendingUntil" :class="{ 'pointer-events-none': !!state?.pendingUntil }" @click="openSetting(item.key)">
                    <template #icon>
                      <icon-settings />
                    </template>
                  </a-button>
                </span>
              </a-tooltip>
            </dt>
            <dd class="m-0 mt-2 flex flex-wrap items-center gap-2">
              <status-indicator v-if="item.color" :tone="item.color" :label="item.value" />
              <span v-else class="font-semibold">{{ item.value }}</span>
              <span v-if="item.detail" class="break-all font-mono text-xs text-[var(--color-text-2)]">
                {{ item.detail }}
              </span>
            </dd>
          </div>
        </dl>
        <a-alert v-if="state?.ssh?.configError" class="mt-4" type="error">
          {{ state.ssh.configError }}
        </a-alert>
        <a-alert v-else-if="state?.ssh?.configNotice" class="mt-4" type="info">
          {{ state.ssh.configNotice }}
        </a-alert>
      </a-card>
      <a-card title="系统用户">
        <template #extra>
          <a-button type="primary" :disabled="!state" @click="openCreate">
            <template #icon>
              <icon-plus />
            </template>
            新增系统用户
          </a-button>
        </template>
        <a-alert v-if="usersError" type="error" class="mb-3">
          {{ usersError }}
        </a-alert>
        <responsive-management-list wide :loading="loading || usersLoading" :initial-loading="usersInitialLoading" :card-skeleton-widths="['30%', '44%', '56%', '42%', '32%']" card-skeleton-class="min-h-[215px]" :page="userPage.page" :page-size="userPageSize" :total="userPage.total" :total-pages="userPage.totalPages" :has-next="userPage.hasNext" @page-change="loadUsers" @page-size-change="loadUsers(1, $event)">
          <template #table>
            <a-table class="min-w-[56rem]" :data="userPage.items" :loading="loading || usersLoading || usersInitialLoading" :pagination="false" row-key="name">
              <template #columns>
                <a-table-column title="用户名" data-index="name" />
                <a-table-column title="UID" data-index="uid" />
                <a-table-column title="家目录" data-index="home" />
                <a-table-column title="系统密码" :width="100">
                  <template #cell="{ record }">
                    <status-indicator :tone="credentialColor(record.passwordStatus)" :label="credentialLabel(record.passwordStatus)" />
                  </template>
                </a-table-column>
                <a-table-column title="SSH 公钥" :width="100">
                  <template #cell="{ record }">
                    <status-indicator :tone="credentialColor(record.publicKeyStatus)" :label="credentialLabel(record.publicKeyStatus)" />
                  </template>
                </a-table-column>
                <a-table-column title="启用 Sudo" :width="110">
                  <template #cell="{ record }">
                    <a-switch
                      size="small"
                      :model-value="record.uid === 0 || record.sudoEnabled === true"
                      :disabled="record.uid === 0 || !record.sudoEditable"
                      :aria-label="`设置 ${record.name} 的 Sudo 权限`"
                      @change="openSudo(record)"
                    />
                  </template>
                </a-table-column>
                <a-table-column title="操作" :width="240">
                  <template #cell="{ record }">
                    <div class="flex flex-wrap items-center gap-1">
                      <a-button type="secondary" size="mini" @click="editPassword(record.name)">
                        <template #icon>
                          <icon-lock />
                        </template>
                        设置密码
                      </a-button>
                      <a-button type="secondary" size="mini" @click="showKeys(record.name)">
                        <template #icon>
                          <icon-safe />
                        </template>
                        管理公钥
                      </a-button>
                      <a-button v-if="record.uid !== 0 && record.name !== 'root'" type="secondary" size="mini" status="danger" @click="openDelete(record)">
                        <template #icon>
                          <icon-delete />
                        </template>
                        删除
                      </a-button>
                    </div>
                  </template>
                </a-table-column>
              </template>
            </a-table>
          </template>
          <template #cards>
            <div class="grid gap-3 @min-[38rem]:grid-cols-2">
              <a-empty v-if="!loading && !usersLoading && !usersError && !userPage.items.length" class="col-span-full" description="暂无系统用户" />
              <article v-for="user in userPage.items" :key="user.name" class="min-w-0 rounded-md border border-solid border-divider bg-surface p-3">
                <header class="flex flex-wrap items-baseline justify-between gap-2">
                  <h2 class="m-0 min-w-0 text-base font-semibold [overflow-wrap:anywhere]">
                    {{ user.name }}
                  </h2>
                  <span class="text-sm text-[var(--color-text-2)]">UID {{ user.uid }}</span>
                </header>
                <p class="mt-2 mb-3 break-all font-mono text-sm text-[var(--color-text-2)]">
                  {{ user.home }}
                </p>
                <dl class="m-0 grid grid-cols-2 gap-3">
                  <div>
                    <dt class="mb-1 text-sm">
                      系统密码
                    </dt>
                    <dd class="m-0">
                      <status-indicator :tone="credentialColor(user.passwordStatus)" :label="credentialLabel(user.passwordStatus)" />
                    </dd>
                  </div>
                  <div>
                    <dt class="mb-1 text-sm">
                      SSH 公钥
                    </dt>
                    <dd class="m-0">
                      <status-indicator :tone="credentialColor(user.publicKeyStatus)" :label="credentialLabel(user.publicKeyStatus)" />
                    </dd>
                  </div>
                  <div class="col-span-2 flex items-center justify-between gap-2">
                    <dt class="text-sm">
                      启用 Sudo
                    </dt>
                    <dd class="m-0">
                      <a-switch
                        size="small"
                        :model-value="user.uid === 0 || user.sudoEnabled === true"
                        :disabled="user.uid === 0 || !user.sudoEditable"
                        :aria-label="`设置 ${user.name} 的 Sudo 权限`"
                        @change="openSudo(user)"
                      />
                    </dd>
                  </div>
                </dl>
                <div class="mt-3 flex flex-wrap items-center gap-1 border-0 border-t border-solid border-divider pt-2">
                  <a-button type="secondary" size="mini" @click="editPassword(user.name)">
                    <template #icon>
                      <icon-lock />
                    </template>
                    设置密码
                  </a-button>
                  <a-button type="secondary" size="mini" @click="showKeys(user.name)">
                    <template #icon>
                      <icon-safe />
                    </template>
                    管理公钥
                  </a-button>
                  <a-button v-if="user.uid !== 0 && user.name !== 'root'" type="secondary" size="mini" status="danger" @click="openDelete(user)">
                    <template #icon>
                      <icon-delete />
                    </template>
                    删除
                  </a-button>
                </div>
              </article>
            </div>
          </template>
        </responsive-management-list>
      </a-card>
    </template>
    <a-alert v-else-if="state" type="warning">
      当前主机未识别到 OpenSSH 服务端。
    </a-alert>
    <a-modal v-model:visible="keysDialog" width="min(520px, calc(100vw - 24px))" :title="`管理公钥 · ${account}`" :footer="false">
      <a-button :disabled="!!keysError || keysLoading" @click="openChange('add-key')">
        添加公钥
      </a-button>
      <a-alert v-if="keysError" class="mt-4" type="warning">
        {{ keysError }}
      </a-alert>
      <a-spin v-else-if="keysLoading" class="ml-3" />
      <a-empty v-else-if="!keys.length" description="该用户暂无授权公钥" />
      <div v-for="(key, index) in keys" :key="`${key.fingerprint}-${index}`" class="mt-3 flex flex-wrap items-center gap-3">
        <span class="min-w-0 flex-1 break-all font-mono text-sm">{{ key.fingerprint }}</span>
        <a-tag>{{ key.algorithm }}</a-tag>
        <a-button status="danger" type="text" @click="openChange('remove-key', key.fingerprint)">
          删除
        </a-button>
      </div>
    </a-modal>
    <a-modal v-model:visible="createDialog" width="min(520px, calc(100vw - 24px))" title="新增系统用户" ok-text="创建用户" :ok-loading="saving" @before-ok="saveCreate">
      <a-form :model="newAccount" layout="vertical">
        <a-form-item label="用户名">
          <a-input v-model="newAccount.name" :max-length="32" autocomplete="off" />
        </a-form-item>
      </a-form>
      <p class="mt-0">
        用户创建后，可从列表单独设置密码、公钥和 Sudo 权限。
      </p>
      <a-alert v-if="actionError" type="error">
        {{ actionError }}
      </a-alert>
    </a-modal>
    <a-modal v-model:visible="sudoDialog" width="min(520px, calc(100vw - 24px))" :title="sudoTarget?.sudoEnabled ? '关闭 Sudo' : '启用 Sudo'" :ok-loading="saving" @before-ok="saveSudo">
      <p v-if="sudoTarget" class="m-0">
        {{ sudoTarget.sudoEnabled
          ? `将 ${sudoTarget.name} 移出 sudo 组。其他来源的 Sudo 权限可能仍有效。`
          : `将 ${sudoTarget.name} 加入 sudo 组。系统默认规则允许该组以 root 权限运行命令。` }}
      </p>
      <a-alert v-if="actionError" type="error" class="mt-3">
        {{ actionError }}
      </a-alert>
    </a-modal>
    <a-modal v-model:visible="deleteDialog" width="min(520px, calc(100vw - 24px))" title="删除系统用户" ok-text="删除用户" :ok-button-props="{ status: 'danger', disabled: deletion.nameConfirmation !== deleteTarget?.name }" :ok-loading="saving" @before-ok="saveDelete">
      <template v-if="deleteTarget">
        <p class="mt-0">
          删除 {{ deleteTarget.name }}（UID {{ deleteTarget.uid }}）后，该用户将无法再登录主机。
        </p>
        <p class="break-all">
          家目录 <code>{{ deleteTarget.home }}</code>
        </p>
        <a-checkbox v-model="deletion.removeHome">
          同时删除家目录
        </a-checkbox>
        <a-alert v-if="deletion.removeHome" type="warning" class="my-3">
          将删除 {{ deleteTarget.home }} 及其中的文件。系统也可能清理该用户的本地邮件。
        </a-alert>
        <a-form :model="deletion" layout="vertical" class="mt-4">
          <a-form-item :label="`输入 ${deleteTarget.name} 确认删除`">
            <a-input v-model="deletion.nameConfirmation" autocomplete="off" />
          </a-form-item>
        </a-form>
        <a-alert v-if="actionError" type="error">
          {{ actionError }}
        </a-alert>
      </template>
    </a-modal>
    <a-modal v-model:visible="dialog" width="min(520px, calc(100vw - 24px))" :title="dialogTitle" :ok-loading="saving" :ok-text="action === 'add-key' ? (change.challenge ? '验证并添加' : '生成验证码') : undefined" @before-ok="save">
      <a-form :model="change" layout="vertical">
        <a-form-item v-if="action === 'password'" label="新系统密码">
          <a-input-password v-model="change.systemPassword" autocomplete="new-password" />
        </a-form-item>
        <div v-if="action === 'password'" class="mb-4 flex flex-wrap gap-2">
          <a-button @click="generatePassword">
            随机生成 32 位密码
          </a-button>
          <a-button :disabled="!change.systemPassword" @click="copyText(change.systemPassword, '密码')">
            复制密码
          </a-button>
        </div>
        <template v-if="action === 'add-key' && !change.challenge">
          <p class="mt-0">
            在你自己的电脑上生成密钥，然后粘贴 <code>{{ keyPath }}.pub</code> 的内容。
          </p>
          <div v-for="command in [keygenCommand, publicKeyCommand]" :key="command" class="flex flex-wrap items-center gap-2">
            <code class="min-w-0 flex-[1_1_16rem] break-all">{{ command }}</code>
            <a-button type="text" size="small" aria-label="复制命令" title="复制命令" @click="copyText(command, '命令')">
              <template #icon>
                <icon-copy />
              </template>
            </a-button>
          </div>
          <a-form-item label="OpenSSH 公钥" class="mt-4">
            <key-proof-textarea v-model="change.publicKey" :max-length="8192" />
          </a-form-item>
        </template>
        <template v-else-if="action === 'add-key'">
          <p>请用对应的私钥在本机执行下方命令，然后粘贴完整的签名。验证码有效期为 5 分钟。</p>
          <code class="block break-all">{{ signingCommand }}</code>
          <div class="mt-2 flex flex-wrap gap-2">
            <a-button @click="copyText(signingCommand, '签名命令')">
              复制命令
            </a-button>
            <a-button :disabled="saving" @click="resetKeyProof">
              返回编辑公钥
            </a-button>
          </div>
          <a-form-item label="SSH 签名" class="mt-4">
            <key-proof-textarea v-model="change.signature" :max-length="4096" />
          </a-form-item>
        </template>
        <p v-if="action === 'remove-key'" class="break-all">
          删除后，{{ account }} 将无法再通过此授权文件使用公钥 {{ change.fingerprint }} 登录。
        </p>
      </a-form>
      <a-alert v-if="actionError" type="error">
        {{ actionError }}
      </a-alert>
    </a-modal>
    <a-modal v-model:visible="policyDialog" width="min(520px, calc(100vw - 24px))" :title="policyTitle" :hide-cancel="!!policyBlocked" :ok-text="policyBlocked ? '关闭' : policyButtonLabels[policyAction]" :ok-loading="saving" @before-ok="savePolicy">
      <a-alert v-if="policyBlocked" type="info">
        {{ policyBlocked }}
      </a-alert>
      <p v-else-if="policyAction === 'confirm'" class="m-0">
        请用新配置建立一个新的 SSH 连接并登录。确认后将保留本次变更，停止自动回退。
      </p>
      <p v-else-if="policyAction === 'rollback'" class="m-0">
        确认后将立即恢复本次变更前的 SSH 配置。恢复过程中，已有 SSH 会话可能中断。
      </p>
      <a-form v-else :model="policyForm" layout="vertical">
        <template v-if="policyAction === 'apply'">
          <a-form-item v-if="setting === 'rootLogin'" label="root 直接登录策略">
            <a-select v-model="policyForm.rootLogin" placeholder="选择策略">
              <a-option value="no">
                禁止直接登录
              </a-option>
              <a-option value="prohibit-password">
                禁止密码与键盘交互认证
              </a-option>
              <a-option value="yes">
                允许直接登录，使用主机现有认证配置
              </a-option>
            </a-select>
          </a-form-item>
          <a-form-item v-if="setting === 'port'" label="新 SSH 端口">
            <a-input-number v-model="policyForm.port" :min="1" :max="65535" :precision="0" />
          </a-form-item>
          <a-form-item v-if="setting === 'passwordAuth' || setting === 'publicKeyAuth'" :label="settingLabels[setting]">
            <a-select v-model="policyForm.authentication">
              <a-option value="yes">
                启用
              </a-option>
              <a-option value="no">
                关闭
              </a-option>
            </a-select>
          </a-form-item>
          <p class="m-0 text-sm text-[var(--color-text-2)]">
            {{ policyForm.port ? `端口将立即切换：${state?.ssh?.ports?.join(', ')} → ${policyForm.port}。请先放行新端口；现有会话可能中断。试用变更后，请验证新连接并确认保留。超时会自动回退。` : '试用变更后，请验证新的 SSH 连接并确认保留。超时会自动回退。' }}
          </p>
        </template>
      </a-form>
      <a-alert v-if="actionError" type="error">
        {{ actionError }}
      </a-alert>
    </a-modal>
  </div>
</template>

<script setup lang="ts">
import type { ManagementPageSize } from '@/utils/managementPage'
import type { PublicKey, SSHStatus, SystemAccount } from '@/utils/ssh'
import { Message } from '@arco-design/web-vue'
import { IconCopy, IconDelete, IconLock, IconPlus, IconRefresh, IconSafe, IconSettings } from '@arco-design/web-vue/es/icon'
import { computed, onMounted, reactive, ref } from 'vue'
import { useManagementPage } from '@/utils/managementPage'
import { ssh } from '@/utils/ssh'
import '@arco-design/web-vue/es/message/style/css.js'

const state = ref<SSHStatus>()
type StatusColor = 'green' | 'orange' | 'blue' | 'red' | 'gray'
interface StatusValue { value: string, color: StatusColor }

function serviceStatus(value: string): StatusValue {
  if (value === 'active')
    return { value: '运行中', color: 'green' }
  if (value === 'failed')
    return { value: '失败', color: 'red' }
  if (value === 'inactive')
    return { value: '已停止', color: 'gray' }
  return { value: value || '未识别', color: 'gray' }
}

function authStatus(value: string): StatusValue {
  if (value === 'yes')
    return { value: '已启用', color: 'green' }
  if (value === 'no')
    return { value: '已关闭', color: 'gray' }
  return { value: value || '未知', color: 'gray' }
}

const settingLabels = {
  service: 'SSH 服务',
  socket: 'Socket 激活',
  port: '配置端口',
  rootLogin: 'root 登录策略',
  passwordAuth: '密码认证',
  publicKeyAuth: '公钥认证',
}
type Setting = Exclude<keyof typeof settingLabels, 'service' | 'socket'>
const statusItems = computed<{ key: keyof typeof settingLabels, label: string, value: string, color?: StatusColor, detail?: string }[]>(() => {
  const status = state.value?.ssh
  if (!status)
    return []
  const rootPolicy = {
    'no': { value: '禁止直接登录', color: 'gray' },
    'prohibit-password': { value: '禁用密码直接登录', color: 'blue' },
    'without-password': { value: '禁用密码直接登录', color: 'blue' },
    'forced-commands-only': { value: '仅限强制命令', color: 'blue' },
    'yes': { value: '允许直接登录', color: 'orange' },
  } satisfies Record<string, StatusValue>
  return [
    {
      key: 'service',
      label: settingLabels.service,
      detail: status.unit,
      ...(status.socketState === 'active' && status.serviceState === 'inactive'
        ? { value: '等待连接', color: 'blue' }
        : serviceStatus(status.serviceState)),
    },
    {
      key: 'socket',
      label: settingLabels.socket,
      ...(status.socketState
        ? serviceStatus(status.socketState)
        : { value: '未识别', color: 'gray' }),
    },
    { key: 'port', label: settingLabels.port, value: status.ports?.join(', ') || '未知' },
    {
      key: 'rootLogin',
      label: settingLabels.rootLogin,
      ...(rootPolicy[status.rootLogin as keyof typeof rootPolicy] ?? { value: '未知', color: 'gray' }),
    },
    {
      key: 'passwordAuth',
      label: settingLabels.passwordAuth,
      ...authStatus(status.passwordAuth),
    },
    {
      key: 'publicKeyAuth',
      label: settingLabels.publicKeyAuth,
      ...authStatus(status.publicKeyAuth),
    },
  ]
})
const account = ref('')
const keysDialog = ref(false)
const keysLoading = ref(false)
const createDialog = ref(false)
const deleteDialog = ref(false)
const deleteTarget = ref<SystemAccount>()
const newAccount = reactive({ name: '' })
const deletion = reactive({ nameConfirmation: '', removeHome: false })
const sudoDialog = ref(false)
const sudoTarget = ref<SystemAccount>()

function credentialLabel(status: string | undefined) {
  if (status === 'set')
    return '已设置'
  if (status === 'unset')
    return '未设置'
  if (status === 'locked')
    return '已锁定'
  return '未知'
}

function credentialColor(status: string | undefined): StatusColor {
  if (status === 'set')
    return 'green'
  if (status === 'unset')
    return 'red'
  if (status === 'locked')
    return 'orange'
  return 'gray'
}

const keys = ref<PublicKey[]>([])
const error = ref('')
const keysError = ref('')
const actionError = ref('')
const loading = ref(false)
const usersError = ref('')
const { result: userPage, pageSize: userPageSize, loading: usersLoading, initialLoading: usersInitialLoading, loadPage: loadUserPage } = useManagementPage(ssh.users)
const saving = ref(false)
const dialog = ref(false)
const policyDialog = ref(false)
const policyAction = ref<'apply' | 'confirm' | 'rollback'>('apply')
const policyButtonLabels = { apply: '试用变更', confirm: '确认保留', rollback: '立即回退' }
const policyTitles = {
  apply: '修改 SSH 登录策略和端口',
  confirm: '确认新 SSH 连接',
  rollback: '回退 SSH 配置',
}
const setting = ref<Setting>('rootLogin')
const policyBlocked = computed(() => {
  const status = state.value?.ssh
  if (policyAction.value === 'confirm' || policyAction.value === 'rollback')
    return ''
  if (state.value?.pendingUntil)
    return '请先确认或回退当前试用变更。'
  if (status?.socketState === 'active' && setting.value === 'port')
    return ''
  if (!status?.unit)
    return '未识别到可管理的 SSH 服务。'
  if (policyAction.value === 'apply' && status.serviceState !== 'active')
    return '请先在主机控制台启动 SSH 服务，再修改配置。'
  return ''
})
const policyTitle = computed(() => policyAction.value === 'apply'
  ? `设置${settingLabels[setting.value]}`
  : policyTitles[policyAction.value])
const policyForm = reactive({
  rootLogin: '',
  authentication: '',
  port: undefined as number | undefined,
})
const action = ref<'password' | 'add-key' | 'remove-key'>('password')
const change = reactive({
  systemPassword: '',
  publicKey: '',
  fingerprint: '',
  challenge: '',
  signature: '',
})
const keyPath = ref('')
const keygenCommand = computed(() => `ssh-keygen -t rsa -b 4096 -f ${keyPath.value}`)
const publicKeyCommand = computed(() => `cat ${keyPath.value}.pub`)
const signingCommand = computed(() => `printf '%s' '${change.challenge}' | ssh-keygen -Y sign -n easy-deploy -f ${keyPath.value}`)
const dialogTitle = computed(() => `${{
  'password': '设置系统密码',
  'add-key': '添加公钥',
  'remove-key': '删除公钥',
}[action.value]} · ${account.value}`)

function errorText(cause: unknown) {
  return cause instanceof Error
    ? cause.message
    : '操作失败，请重试。'
}

async function loadUsers(page?: number, size?: ManagementPageSize) {
  usersError.value = ''
  try {
    await loadUserPage(page, size)
  }
  catch (cause) {
    usersError.value = errorText(cause)
  }
}

async function load() {
  loading.value = true
  error.value = ''
  try {
    state.value = await ssh.status()
    if (state.value.ssh?.available)
      await loadUsers()
    if (keysDialog.value && account.value && userPage.value.items.some(user => user.name === account.value)) {
      await loadKeys()
    }
    else {
      keysDialog.value = false
      account.value = ''
      keys.value = []
      keysError.value = ''
    }
  }
  catch (cause) {
    error.value = errorText(cause)
  }
  finally {
    loading.value = false
  }
}

async function loadKeys() {
  const name = account.value
  keysError.value = ''
  keys.value = []
  if (!name)
    return
  keysLoading.value = true
  try {
    const result = await ssh.keys(name)
    if (account.value === name)
      keys.value = result
  }
  catch (cause) {
    if (account.value === name)
      keysError.value = errorText(cause)
  }
  finally {
    if (account.value === name)
      keysLoading.value = false
  }
}

function editPassword(name: string) {
  account.value = name
  openChange('password')
}

function showKeys(name: string) {
  account.value = name
  keysDialog.value = true
  void loadKeys()
}

function openCreate() {
  newAccount.name = ''
  actionError.value = ''
  createDialog.value = true
}

function openDelete(account: SystemAccount) {
  deleteTarget.value = account
  Object.assign(deletion, { nameConfirmation: '', removeHome: false })
  actionError.value = ''
  deleteDialog.value = true
}

function openSudo(account: SystemAccount) {
  if (account.uid === 0 || !account.sudoEditable)
    return
  sudoTarget.value = account
  actionError.value = ''
  sudoDialog.value = true
}

async function saveSudo() {
  const target = sudoTarget.value
  if (!target || target.uid === 0)
    return false
  saving.value = true
  actionError.value = ''
  try {
    await ssh.setSudo(target, !target.sudoEnabled)
    await load()
    Message.success('已更新 Sudo 组成员身份')
    return true
  }
  catch (cause) {
    actionError.value = errorText(cause)
    return false
  }
  finally {
    saving.value = false
  }
}

async function saveCreate() {
  actionError.value = ''
  saving.value = true
  try {
    await ssh.create({
      ...newAccount,
      name: newAccount.name.trim(),
    })
    await load()
    Message.success('已创建用户')
    return true
  }
  catch (cause) {
    actionError.value = errorText(cause)
    return false
  }
  finally {
    saving.value = false
  }
}

async function saveDelete() {
  const target = deleteTarget.value
  if (!target || deletion.nameConfirmation !== target.name)
    return false
  actionError.value = ''
  saving.value = true
  try {
    await ssh.remove(target, deletion)
    await load()
    Message.success('已删除用户')
    return true
  }
  catch (cause) {
    actionError.value = errorText(cause)
    return false
  }
  finally {
    saving.value = false
  }
}

function generatePassword() {
  const groups = [
    'abcdefghjkmnpqrstuvwxyz',
    'ABCDEFGHJKMNPQRSTUVWXYZ',
    '23456789',
    '!@#$%^&*+-=_?',
  ]
  const alphabet = groups.join('')
  const limit = 256 - (256 % alphabet.length)
  let password = ''
  do {
    password = ''
    while (password.length < 32) {
      for (const byte of crypto.getRandomValues(new Uint8Array(32))) {
        if (byte < limit)
          password += alphabet.charAt(byte % alphabet.length)
        if (password.length === 32)
          break
      }
    }
  } while (groups.some(group => ![...password].some(char => group.includes(char))))
  change.systemPassword = password
}

async function copyText(value: string, label: string) {
  try {
    await navigator.clipboard.writeText(value)
    Message.success(`已复制${label}`)
  }
  catch {
    Message.error('剪贴板不可用，请手动复制')
  }
}

function resetKeyProof() {
  change.challenge = ''
  change.signature = ''
  actionError.value = ''
}

function openChange(operation: typeof action.value, fingerprint = '') {
  action.value = operation
  resetKeyProof()
  if (operation === 'add-key') {
    const username = account.value.replace(/[^\w-]/g, '_')
    const suffix = Array.from(crypto.getRandomValues(new Uint8Array(2)), byte => byte.toString(16).padStart(2, '0')).join('')
    keyPath.value = `~/.ssh/id_rsa_${username}_${suffix}`
  }
  Object.assign(change, {
    systemPassword: '',
    publicKey: '',
    fingerprint,
  })
  dialog.value = true
}

function openSetting(key: Setting) {
  setting.value = key
  openPolicy('apply')
}

function openPolicy(operation: typeof policyAction.value) {
  policyAction.value = operation
  actionError.value = ''
  const current = state.value?.ssh?.rootLogin
  Object.assign(policyForm, {
    rootLogin: current === 'without-password'
      ? 'prohibit-password'
      : current === 'forced-commands-only'
        ? ''
        : current,
    port: undefined,
    authentication: setting.value === 'passwordAuth'
      ? state.value?.ssh?.passwordAuth
      : state.value?.ssh?.publicKeyAuth,
  })
  policyDialog.value = true
}

async function savePolicy() {
  if (policyBlocked.value)
    return true
  if (policyAction.value === 'apply' && setting.value === 'port' && !policyForm.port) {
    actionError.value = '请输入新端口。'
    return false
  }
  saving.value = true
  actionError.value = ''
  try {
    await ssh.policy(policyAction.value, {
      rootLogin: setting.value === 'rootLogin'
        ? policyForm.rootLogin || ''
        : '',
      port: setting.value === 'port'
        ? policyForm.port ?? 0
        : 0,
      passwordAuth: setting.value === 'passwordAuth'
        ? policyForm.authentication || ''
        : '',
      publicKeyAuth: setting.value === 'publicKeyAuth'
        ? policyForm.authentication || ''
        : '',
    })
    await load()
    Message.success('操作已完成')
    return true
  }
  catch (cause) {
    actionError.value = errorText(cause)
    return false
  }
  finally {
    saving.value = false
  }
}

async function save() {
  saving.value = true
  actionError.value = ''
  try {
    if (action.value === 'add-key' && !change.challenge) {
      if (!change.publicKey.trim()) {
        actionError.value = '请粘贴 OpenSSH 公钥'
        return false
      }
      const { challenge } = await ssh.keyChallenge(account.value)
      change.challenge = challenge
      return false
    }
    const result = await ssh.change(account.value, action.value, change)
    if (result)
      keys.value = result
    await load()
    Message.success('操作已完成')
    return true
  }
  catch (cause) {
    actionError.value = errorText(cause)
    return false
  }
  finally {
    change.systemPassword = ''
    saving.value = false
  }
}

onMounted(load)
</script>
