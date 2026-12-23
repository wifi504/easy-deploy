<template>
  <section class="mx-auto grid w-full max-w-5xl min-w-0 gap-5">
    <header class="flex flex-wrap items-center justify-between gap-3">
      <h1 class="m-0 text-2xl font-semibold">
        通用设置
      </h1>
      <a-button :loading="loading" @click="refresh()">
        <template #icon>
          <icon-refresh />
        </template>
        刷新
      </a-button>
    </header>

    <a-alert v-if="error" type="error">
      {{ error }}
    </a-alert>
    <a-card title="主机" class="@container min-w-0">
      <a-skeleton v-if="!host && loading" animation>
        <a-skeleton-line :rows="4" />
      </a-skeleton>
      <div v-if="host" class="grid gap-3 @min-[34rem]:grid-cols-2 @min-[50rem]:grid-cols-3">
        <section class="min-w-0 rounded-md border border-solid border-divider p-3">
          <header class="flex min-h-6 items-center justify-between gap-2">
            <h3 class="m-0 text-sm font-semibold">
              主机名
            </h3>
            <a-tooltip content="修改主机名">
              <a-button type="text" size="mini" aria-label="修改主机名" :disabled="!host.canHostname" @click="open('host-name', host.hostname)">
                <template #icon>
                  <icon-settings />
                </template>
              </a-button>
            </a-tooltip>
          </header>
          <p class="m-0 mt-2">
            {{ host.hostname || '未知' }}
          </p>
        </section>
        <section class="min-w-0 rounded-md border border-solid border-divider p-3">
          <header class="flex min-h-6 items-center justify-between gap-2">
            <h3 class="m-0 text-sm font-semibold">
              DNS
            </h3>
            <a-tooltip v-if="host.canDNS" content="修改全局 DNS">
              <a-button type="text" size="mini" aria-label="修改全局 DNS" @click="open('host-dns', host.dnsConfigured?.join('\n'))">
                <template #icon>
                  <icon-settings />
                </template>
              </a-button>
            </a-tooltip>
          </header>
          <dl class="m-0 mt-2 grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-2 text-sm [overflow-wrap:anywhere]">
            <dt>已配置的全局 DNS</dt>
            <dd class="m-0">
              {{ host.dnsConfigured?.join('、') || '未在面板中设置' }}
            </dd>
            <dt>系统报告的 DNS</dt>
            <dd class="m-0">
              {{ host.dns?.join('、') || '未检测到' }}
            </dd>
            <template v-if="host.dnsProvider">
              <dt>管理方式</dt>
              <dd class="m-0">
                {{ host.dnsProvider }}
              </dd>
            </template>
          </dl>
          <p v-if="!host.canDNS" class="text-[var(--color-text-2)]">
            当前 DNS 配置只读。
          </p>
        </section>
        <section class="min-w-0 rounded-md border border-solid border-divider p-3">
          <header class="flex min-h-6 items-center justify-between gap-2">
            <h3 class="m-0 text-sm font-semibold">
              系统代理
            </h3>
            <a-tooltip content="修改系统代理">
              <a-button type="text" size="mini" aria-label="修改系统代理" :disabled="!host.canProxy" @click="open('host-proxy', '', false, host.noProxy)">
                <template #icon>
                  <icon-settings />
                </template>
              </a-button>
            </a-tooltip>
          </header>
          <div class="mt-2 flex items-center">
            <status-indicator :label="host.proxyConfigured ? '已配置' : '未配置'" :tone="host.proxyConfigured ? 'green' : 'gray'" />
          </div>
          <p class="text-[var(--color-text-2)]">
            适用于读取系统环境的程序和新登录会话。
          </p>
        </section>
      </div>
    </a-card>
    <a-card title="时间与同步" class="min-w-0">
      <a-skeleton v-if="!clock && loading" animation>
        <a-skeleton-line :rows="4" />
      </a-skeleton>

      <div v-else-if="clock" class="grid gap-3 md:grid-cols-2">
        <section class="min-w-0 rounded-md border border-solid border-divider p-3">
          <h3 class="m-0 flex min-h-6 items-center text-sm font-semibold">
            服务器时间
          </h3>
          <dl class="m-0 mt-2 mb-3 grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-2">
            <dt>服务器时间</dt><dd class="m-0 tabular-nums">
              {{ serverTime }}
            </dd>
            <dt>时区</dt><dd class="m-0">
              {{ clock.zone || clock.zoneAbbreviation || 'UTC' }}
            </dd>
          </dl>
          <div class="flex flex-wrap gap-2">
            <a-button type="secondary" size="mini" :disabled="!clock.available || !clock.zones?.length" @click="open('time-zone', clock.zone)">
              <template #icon>
                <icon-edit />
              </template>
              修改时区
            </a-button>
            <a-button type="secondary" size="mini" :disabled="clock.sync || !clock.available || (!clock.zone && !clock.zoneAbbreviation)" @click="openClock">
              <template #icon>
                <icon-clock-circle />
              </template>
              手动校时
            </a-button>
          </div>
        </section>
        <section class="min-w-0 rounded-md border border-solid border-divider p-3">
          <h3 class="m-0 flex min-h-6 items-center text-sm font-semibold">
            自动同步
          </h3>
          <div class="mt-2 flex flex-wrap items-center gap-3">
            <a-switch aria-label="自动同步" :model-value="clock.sync" :disabled="!clock.canSync" :before-change="confirmTimeSync" />
            <status-indicator :label="!clock.available ? '同步状态未知' : clock.synchronized ? '时钟已同步' : '时钟未同步'" :tone="clock.synchronized ? 'green' : 'gray'" />
          </div>
          <div v-if="clock.canConfigureServers" class="mt-3">
            <a-button type="secondary" size="mini" @click="open('time-servers', clock.servers?.join('\n'))">
              <template #icon>
                <icon-edit />
              </template>
              配置 NTP 服务器
            </a-button>
          </div>
        </section>
      </div>
    </a-card>
    <a-card title="包管理器" class="min-w-0">
      <template v-if="pkg?.canAddSource" #extra>
        <a-button type="primary" size="small" @click="open('package-source-add')">
          <template #icon>
            <icon-plus />
          </template>
          新增软件源
        </a-button>
      </template>
      <a-empty v-if="pkg && !pkg.engine" description="未检测到支持的包管理器" />
      <div v-else class="grid gap-4">
        <div v-if="pkg?.engine" class="flex flex-wrap items-center justify-between gap-3">
          <strong>{{ pkg.engine }}</strong>
          <div class="flex flex-wrap gap-2">
            <a-button v-if="pkg.canMirror" type="secondary" size="mini" @click="open('package-refresh')">
              <template #icon>
                <icon-refresh />
              </template>刷新软件索引
            </a-button>
            <a-button v-if="pkg.canClean" type="secondary" size="mini" @click="open('package-clean')">
              <template #icon>
                <icon-delete />
              </template>清理下载缓存
            </a-button>
            <a-button v-if="pkg.canProxy" type="secondary" size="mini" @click="open('package-proxy')">
              <template #icon>
                <icon-edit />
              </template>{{ pkg.proxyConfigured ? '修改代理' : '设置代理' }}
            </a-button>
            <label v-if="pkg.canUpdate" class="flex items-center gap-2 text-sm">
              自动安全更新
              <a-switch aria-label="自动安全更新" :model-value="pkg.autoUpdate" :before-change="confirmUpdates" />
            </label>
          </div>
        </div>
        <responsive-management-list :loading="repoLoading" :initial-loading="repoInitialLoading" :page="repoResult.page" :page-size="pageSize" :total="repoResult.total" :total-pages="repoResult.totalPages" :has-next="repoResult.hasNext" @page-change="loadPackages" @page-size-change="loadPackages(1, $event)">
          <template #table>
            <a-table :data="repoResult.items" :loading="repoLoading" :pagination="false" row-key="id">
              <template #columns>
                <a-table-column title="软件源" data-index="name" />
                <a-table-column title="地址">
                  <template #cell="{ record }">
                    <code class="[overflow-wrap:anywhere]">{{ record.url }}</code>
                  </template>
                </a-table-column>
                <a-table-column title="操作" :width="168">
                  <template #cell="{ record }">
                    <div v-if="record.deletable || (pkg?.canMirror && record.editable)" class="flex items-center gap-2 whitespace-nowrap">
                      <a-button v-if="pkg?.canMirror && record.editable" type="secondary" size="mini" @click="editMirror(record)">
                        <template #icon>
                          <icon-edit />
                        </template>
                        编辑
                      </a-button>
                      <a-button v-if="record.deletable" type="secondary" size="mini" status="danger" @click="deleteSource(record)">
                        <template #icon>
                          <icon-delete />
                        </template>
                        删除
                      </a-button>
                    </div>
                    <span v-else>只读</span>
                  </template>
                </a-table-column>
              </template>
            </a-table>
          </template>
          <template #cards>
            <div class="grid gap-3 @min-[38rem]:grid-cols-2">
              <a-empty v-if="!repoResult.items.length && !repoLoading" class="col-span-full" description="暂无软件源" />
              <article v-for="row in repoResult.items" :key="row.id" class="min-w-0 rounded-md border border-solid border-divider bg-surface p-3">
                <strong>{{ row.name }}</strong>
                <p class="[overflow-wrap:anywhere]">
                  <code>{{ row.url }}</code>
                </p>
                <div v-if="row.deletable || (pkg?.canMirror && row.editable)" class="flex flex-wrap gap-1 border-0 border-t border-solid border-divider pt-2">
                  <a-button v-if="pkg?.canMirror && row.editable" type="secondary" size="mini" @click="editMirror(row)">
                    <template #icon>
                      <icon-edit />
                    </template>
                    编辑
                  </a-button>
                  <a-button v-if="row.deletable" type="secondary" size="mini" status="danger" @click="deleteSource(row)">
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
      </div>
    </a-card>
    <a-card title="存储与 LVM" class="min-w-0">
      <a-skeleton v-if="!storage && loading" animation>
        <a-skeleton-line :rows="4" />
      </a-skeleton>
      <div v-if="storage" class="grid gap-3 md:grid-cols-2">
        <section class="min-w-0 rounded-md border border-solid border-divider p-3">
          <h3 class="m-0 flex min-h-6 items-center text-sm font-semibold">
            文件系统
          </h3>
          <a-select v-if="storage.mounts.length" v-model="selectedMount" class="mt-2" aria-label="挂载点">
            <a-option v-for="item in storage.mounts" :key="item.path" :value="item.path">
              {{ item.path }} · {{ item.type }}
            </a-option>
          </a-select>
          <a-empty v-else description="暂无挂载点" />
          <dl v-if="mount" class="grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-2">
            <dt>设备</dt><dd class="m-0 [overflow-wrap:anywhere]">
              {{ mount.source }}
            </dd>
          </dl>
          <div v-if="mount && mountUsage !== undefined" class="mt-3">
            <div class="mb-1 flex flex-wrap items-baseline justify-between gap-x-2 gap-y-1 text-sm">
              <span>文件系统已用</span>
              <span class="tabular-nums">{{ formatBytes(mount.used) }} / {{ formatBytes(mount.bytes) }}</span>
            </div>
            <a-progress
              :percent="mountUsage"
              :status="mountUsage >= 0.95 ? 'danger' : (mountUsage >= 0.85 ? 'warning' : 'normal')"
              :stroke-width="8"
              aria-label="文件系统使用率"
            >
              <template #text>
                {{ (mountUsage * 100).toFixed(1) }}%
              </template>
            </a-progress>
          </div>
          <p v-else-if="mount" class="text-sm text-[var(--color-text-2)]">
            容量未知
          </p>
        </section>
        <section class="min-w-0 rounded-md border border-solid border-divider p-3">
          <h3 class="m-0 flex min-h-6 items-center text-sm font-semibold">
            LVM 逻辑卷
          </h3>
          <a-select v-if="storage.volumes.length" v-model="selectedVolume" class="mt-2" aria-label="目标逻辑卷">
            <a-option v-for="item in storage.volumes" :key="item.id" :value="item.id">
              {{ item.group }}/{{ item.name }}
            </a-option>
          </a-select>
          <a-empty v-else description="暂无可读取的逻辑卷" />
          <template v-if="volume">
            <dl class="m-0 mt-2 mb-3 grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-2">
              <dt>挂载点</dt><dd class="m-0 [overflow-wrap:anywhere]">
                {{ volume.mount || '—' }}
              </dd>
              <dt>卷容量</dt><dd class="m-0">
                {{ formatBytes(volume.bytes) }}
              </dd>
              <template v-if="groupUsage === undefined">
                <dt>卷组空闲</dt><dd class="m-0">
                  {{ formatBytes(volume.free) }}
                </dd>
              </template>
            </dl>
            <div v-if="groupUsage !== undefined && volume.groupBytes" class="mb-3">
              <div class="mb-1 flex flex-wrap items-baseline justify-between gap-x-2 gap-y-1 text-sm">
                <span>卷组已分配</span>
                <span class="tabular-nums">空闲 {{ formatBytes(volume.free) }} / 总计 {{ formatBytes(volume.groupBytes) }}</span>
              </div>
              <a-progress :percent="groupUsage" status="normal" :stroke-width="8" aria-label="卷组分配率">
                <template #text>
                  {{ (groupUsage * 100).toFixed(1) }}%
                </template>
              </a-progress>
            </div>
            <div v-if="volume.canGrow" class="flex flex-wrap gap-2">
              <a-button type="secondary" size="mini" status="warning" :disabled="volume.free === 0" @click="open('storage-grow')">
                <template #icon>
                  <icon-expand />
                </template>
                手动扩容
              </a-button>
              <a-button type="secondary" size="mini" @click="open('storage-filesystem')">
                <template #icon>
                  <icon-expand />
                </template>
                继续扩展文件系统
              </a-button>
            </div>
            <p v-else class="text-[var(--color-text-2)]">
              {{ volume.reason }}
            </p>
          </template>
          <p v-if="storage.error" class="text-[var(--color-text-2)]">
            {{ storage.error }}
          </p>
        </section>
      </div>
    </a-card>
    <motd-management-card :refresh-key="motdRefresh" />

    <app-modal v-model:visible="dialogOpen" :title="labels[operation]" :ok-text="isGrowth && !preview ? '预检' : '确认'" :mask-closable="false" :on-before-ok="apply" @cancel="form.proxyPassword = ''">
      <a-form :model="form" layout="vertical">
        <a-form-item v-if="operation === 'time-zone'" label="时区">
          <a-select v-model="form.value" allow-search>
            <a-option v-for="zone in clock?.zones ?? []" :key="zone" :value="zone">
              {{ zone }}
            </a-option>
          </a-select>
        </a-form-item>
        <template v-else-if="operation === 'time-clock'">
          <a-form-item :label="clock?.zone ? `服务器本地时间（${clock.zone}）` : '服务器本地时间'">
            <a-date-picker
              v-model="form.value"
              class="w-full"
              show-time
              :allow-clear="false"
              format="YYYY-MM-DD HH:mm:ss"
              value-format="YYYY-MM-DD[T]HH:mm:ss"
            />
          </a-form-item>
          <p>服务器时间 {{ serverTime }}，拟调整 {{ clockDifference }}。修改系统时间可能影响会话和定时任务。</p>
        </template>
        <a-form-item v-else-if="operation === 'time-servers' || operation === 'host-dns'" :label="operation === 'host-dns' ? 'DNS 服务器 IP' : 'NTP 服务器'">
          <a-scrollbar outer-class="w-full min-w-0" class="max-h-[min(15rem,40dvh)] overflow-auto" disable-horizontal>
            <a-textarea
              v-model="form.value"
              :auto-size="{ minRows: 4 }"
              :placeholder="operation === 'host-dns' ? '每行一个 IP，留空恢复系统默认配置' : '每行一个主机名或 IP'"
            />
          </a-scrollbar>
        </a-form-item>
        <a-form-item v-else-if="operation === 'host-name' || operation === 'package-mirror'" :label="operation === 'host-name' ? '静态主机名' : '镜像地址'">
          <a-input v-model="form.value" />
        </a-form-item>
        <template v-else-if="operation === 'package-source-add'">
          <a-form-item label="软件源名称" required>
            <a-input v-model="form.sourceName" placeholder="字母、数字、连字符或下划线" />
          </a-form-item>
          <a-form-item label="仓库地址" required>
            <a-input v-model="form.value" placeholder="https://packages.example.org/apt" />
          </a-form-item>
          <a-form-item label="发行套件" required>
            <a-input v-model="form.sourceSuite" placeholder="例如 stable 或 noble" />
          </a-form-item>
          <a-form-item label="组件">
            <a-input v-model="form.sourceComponents" placeholder="例如 main，多个组件用空格分隔" />
          </a-form-item>
          <a-form-item label="服务器上的签名公钥文件" required>
            <a-input v-model="form.sourceKeyring" placeholder="/etc/apt/keyrings/vendor.asc" />
          </a-form-item>
        </template>
        <p v-else-if="operation === 'package-source-delete'" class="m-0 [overflow-wrap:anywhere]">
          确认从 {{ form.sourceName }} 移除软件源 {{ form.value }}？已安装的软件包会保留。
        </p>
        <template v-else-if="operation === 'package-proxy'">
          <a-form-item label="代理地址">
            <a-input v-model="form.value" placeholder="HTTP 或 HTTPS 地址，留空关闭" />
          </a-form-item>
          <a-form-item label="用户名（可选）">
            <a-input v-model="form.proxyUsername" autocomplete="off" />
          </a-form-item>
          <a-form-item label="密码（可选）">
            <a-input v-model="form.proxyPassword" type="password" autocomplete="new-password" />
          </a-form-item>
          <p class="m-0 text-sm text-[var(--color-text-2)]">
            无需认证时将用户名和密码留空。使用认证时请填写两个字段。
          </p>
        </template>
        <template v-else-if="operation === 'host-proxy'">
          <a-form-item label="代理地址">
            <a-input-password v-model="form.value" placeholder="HTTP 或 HTTPS 地址，留空关闭" />
          </a-form-item>
          <a-form-item label="不走代理的地址">
            <a-input v-model="form.noProxy" placeholder="用逗号分隔" />
          </a-form-item>
        </template>
        <p v-else-if="operation === 'time-sync' || operation === 'package-updates'">
          确认{{ form.enabled ? '开启' : '关闭' }}{{ operation === 'time-sync' ? '自动同步' : '自动安全更新' }}？
        </p>
        <p v-else-if="operation === 'package-refresh'">
          确认刷新软件包索引？
        </p>
        <p v-else-if="operation === 'package-clean'">
          确认清理已下载的软件包缓存？
        </p>
        <template v-else-if="isGrowth">
          <p>目标 {{ volume?.group }}/{{ volume?.name }}，挂载点 {{ volume?.mount }}。</p>
          <a-form-item v-if="operation === 'storage-grow'" label="增加容量（MiB）">
            <a-input-number v-model="form.addMiB" :min="1" :precision="0" :disabled="Boolean(preview)" />
          </a-form-item>
          <p v-if="preview">
            当前文件系统 {{ formatBytes(preview.currentFS) }}，扩容目标 {{ formatBytes(preview.target) }}，卷组剩余 {{ formatBytes(preview.remaining) }}。扩容会写入磁盘，无法自动回退。
          </p>
        </template>
      </a-form>
      <a-alert v-if="dialogError" type="error">
        {{ dialogError }}
      </a-alert>
    </app-modal>
  </section>
</template>

<script setup lang="ts">
import type { ClockSettings, GrowthPreview, HostSettings, Operation, PackageSettings, Repository, StorageSettings } from '@/utils/hostSettings'
import type { ManagementPage, ManagementPageSize } from '@/utils/managementPage'
import { Message } from '@arco-design/web-vue'
import { IconClockCircle, IconDelete, IconEdit, IconExpand, IconPlus, IconRefresh, IconSettings } from '@arco-design/web-vue/es/icon'
import { computed, onBeforeUnmount, onMounted, reactive, ref, shallowRef } from 'vue'
import { AuthResponseError } from '@/utils/auth'
import { hostSettings, labels, SettingsError } from '@/utils/hostSettings'
import { useManagementPage } from '@/utils/managementPage'

const emit = defineEmits<{ sessionChanged: [] }>()
const host = shallowRef<HostSettings>()
const clock = shallowRef<ClockSettings>()
const pkg = shallowRef<PackageSettings>()
const storage = shallowRef<StorageSettings>()
const { result: repoResult, pageSize, loading: repoLoading, initialLoading: repoInitialLoading, loadPage } = useManagementPage<Repository, ManagementPage<Repository> & { settings: PackageSettings }>(hostSettings.packages)
const loading = ref(false)
const error = ref('')
const selectedVolume = ref('')
const selectedMount = ref('')
const volume = computed(() => storage.value?.volumes.find(item => item.id === selectedVolume.value))
const mount = computed(() => storage.value?.mounts.find(item => item.path === selectedMount.value))
const mountUsage = computed(() => {
  const item = mount.value
  if (item && item.bytes > 0)
    return Math.min(1, item.used / item.bytes)
  return undefined
})
const groupUsage = computed(() => {
  const item = volume.value
  if (item?.groupBytes && item.free <= item.groupBytes)
    return 1 - item.free / item.groupBytes
  return undefined
})
let requestID = 0
const motdRefresh = ref(0)

const elapsed = ref(0)
let clockReceivedAt = 0
let clockTimer: number | undefined

function updateClock(sample: ClockSettings) {
  clockReceivedAt = performance.now()
  elapsed.value = 0
  clock.value = sample
}

const serverTime = computed(() => {
  const sample = clock.value
  if (!sample)
    return ''
  if (sample.zone) {
    try {
      return new Intl.DateTimeFormat('sv-SE', {
        timeZone: sample.zone,
        dateStyle: 'short',
        timeStyle: 'medium',
      }).format(Date.parse(sample.now) + elapsed.value)
    }
    catch {
      // 浏览器不识别服务器的时区名称时，沿用样本中的本地时间和偏移。
    }
  }
  const wallTime = Date.parse(`${sample.now.slice(0, 19)}Z`)
  if (!Number.isFinite(wallTime))
    return '—'
  return new Date(wallTime + elapsed.value).toISOString().slice(0, 19).replace('T', ' ')
})

async function openClock() {
  try {
    const sample = await hostSettings.clock()
    updateClock(sample)
    if (!sample.available || sample.sync || (!sample.zone && !sample.zoneAbbreviation)) {
      error.value = '手动校时需要确认服务器时区并关闭自动同步。'
      return
    }
    open('time-clock', serverTime.value.replace(' ', 'T'))
  }
  catch (cause) {
    error.value = message(cause)
  }
}

const dialogOpen = ref(false)
const dialogError = ref('')
const operation = ref<Operation>('host-name')
const form = reactive({
  sourceName: '',
  sourceSuite: '',
  sourceComponents: '',
  sourceKeyring: '',
  proxyUsername: '',
  proxyPassword: '',
  value: '',
  id: '',
  enabled: false,
  noProxy: '',
  addMiB: 1024,
})
const preview = shallowRef<GrowthPreview>()
const isGrowth = computed(() => operation.value === 'storage-grow' || operation.value === 'storage-filesystem')
const clockDifference = computed(() => {
  const target = Date.parse(`${form.value}Z`)
  const current = Date.parse(`${serverTime.value.replace(' ', 'T')}Z`)
  const seconds = Math.round((target - current) / 1000)
  return Number.isFinite(seconds)
    ? `${(seconds >= 0
      ? '+'
      : '') + seconds} 秒`
    : '—'
})

function message(cause: unknown) {
  if (cause instanceof AuthResponseError && cause.status === 401)
    emit('sessionChanged')
  return cause instanceof AuthResponseError
    ? cause.message
    : '请求失败，请重试。'
}

function formatBytes(bytes: number) {
  if (!bytes)
    return '0 B'
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB', 'PiB']
  const index = Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1)
  return `${(bytes / 1024 ** index).toLocaleString(undefined, { maximumFractionDigits: 2 })} ${units[index]}`
}

async function loadPackages(page = repoResult.value.page, size?: ManagementPageSize) {
  try {
    const result = await loadPage(page, size)
    if (result)
      pkg.value = result.settings
  }
  catch (cause) {
    error.value = message(cause)
  }
}

async function refresh() {
  const id = ++requestID
  motdRefresh.value++
  loading.value = true
  error.value = ''
  await Promise.allSettled([
    hostSettings.host().then((result) => {
      if (id === requestID)
        host.value = result
    }),
    hostSettings.clock().then((result) => {
      if (id === requestID) {
        updateClock(result)
      }
    }),
    hostSettings.storage().then((result) => {
      if (id === requestID) {
        storage.value = result
        if (!volume.value)
          selectedVolume.value = result.volumes[0]?.id ?? ''
        if (!mount.value)
          selectedMount.value = result.mounts[0]?.path ?? ''
      }
    }),
    loadPackages(),
  ]).then((results) => {
    if (id !== requestID)
      return
    const firstError = results.find(result => result.status === 'rejected')
    if (firstError?.status === 'rejected')
      error.value = message(firstError.reason)
    loading.value = false
  })
}

function open(next: Operation, value = '', enabled = false, noProxy = '') {
  operation.value = next
  form.proxyUsername = ''
  form.proxyPassword = ''
  Object.assign(form, {
    value,
    id: '',
    sourceName: '',
    sourceSuite: '',
    sourceComponents: '',
    sourceKeyring: '',
    enabled,
    noProxy,
    addMiB: 1024,
  })
  preview.value = undefined
  dialogError.value = ''
  dialogOpen.value = true
}

function editMirror(row: Repository) {
  open('package-mirror', row.url)
  form.id = row.id
}

function deleteSource(row: Repository) {
  open('package-source-delete', row.url)
  form.id = row.id
  form.sourceName = row.name
}

function confirmTimeSync() {
  open('time-sync', '', !clock.value?.sync)
  return false
}

function confirmUpdates() {
  open('package-updates', '', !pkg.value?.autoUpdate)
  return false
}

async function apply() {
  dialogError.value = ''
  const current = operation.value
  const isFilesystem = current === 'storage-filesystem'
  try {
    if (isGrowth.value && !preview.value) {
      if (!volume.value)
        return false
      preview.value = await hostSettings.preview(volume.value.id, isFilesystem ? 0 : form.addMiB, isFilesystem)
      return false
    }
    const plan = preview.value
    const value = form.value.trim()
    const result = await hostSettings.apply({
      operation: current,
      value: current === 'time-clock' && value.length === 16
        ? `${value}:00`
        : value,
      id: current === 'host-proxy'
        ? form.noProxy.trim()
        : form.id,
      enabled: form.enabled,
      source: current === 'package-source-add'
        ? {
            name: form.sourceName.trim(),
            suite: form.sourceSuite.trim(),
            components: form.sourceComponents.trim(),
            keyring: form.sourceKeyring.trim(),
          }
        : undefined,
      proxyUsername: current === 'package-proxy'
        ? form.proxyUsername
        : undefined,
      proxyPassword: current === 'package-proxy'
        ? form.proxyPassword
        : undefined,
      servers: current === 'time-servers' || current === 'host-dns'
        ? value.split(/\r\n?|\n/).map(line => line.trim()).filter(Boolean)
        : undefined,
      grow: plan
        ? {
            id: plan.volume.id,
            addMiB: form.addMiB,
            expectedBytes: plan.volume.bytes,
            expectedMount: plan.volume.mount,
            expectedTarget: plan.target,
          }
        : undefined,
    })
    form.proxyPassword = ''
    Message.success(result.message || `${labels[current]}已完成`)
    await refresh()
    if (current === 'package-source-delete' && repoResult.value.page > repoResult.value.totalPages)
      await loadPackages(Math.max(1, repoResult.value.totalPages))
    return true
  }
  catch (cause) {
    dialogError.value = message(cause)
    if (cause instanceof SettingsError && cause.partial) {
      await refresh()
      preview.value = undefined
      operation.value = 'storage-filesystem'
    }
    return false
  }
}

onMounted(() => {
  void refresh()
  clockTimer = window.setInterval(() => {
    elapsed.value = performance.now() - clockReceivedAt
  }, 1000)
})
onBeforeUnmount(() => window.clearInterval(clockTimer))
</script>
