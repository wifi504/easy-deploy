<template>
  <app-modal :visible="visible" :title="containerId ? '编辑容器' : '创建容器'" width="760px" :closable="!busy" :mask-closable="false" :esc-to-close="!busy" @cancel="emit('close')">
    <a-alert v-if="loadError || error" type="error" class="mb-3">
      {{ loadError || error }}
    </a-alert>
    <card-skeleton v-if="loading" :widths="['35%', '85%', '48%', '75%']" />
    <a-form v-else-if="!loadError" layout="vertical" :model="form">
      <p v-if="containerId && hotUpdate" class="mt-0 mb-4 text-xs text-[var(--color-text-2)]">
        保存后会原地修改容器名称、资源限制或重启策略。
      </p>
      <a-alert v-if="rebuilding" type="warning" class="mb-4">
        {{ rebuildBlocked || '重建时运行中的容器会短暂中断。原容器及其可写层保留在停止的备份容器中，新容器使用表单中的挂载。' }}
      </a-alert>
      <div class="grid gap-x-4 sm:grid-cols-2">
        <a-form-item label="名称" required>
          <a-input v-model="form.name" />
        </a-form-item>
        <a-form-item v-if="fullConfig" label="镜像" required>
          <a-select v-model="form.image" :options="images" :loading="imagesLoading" allow-create allow-search placeholder="选择本地镜像或输入镜像引用">
            <template #empty>
              <div class="p-2 text-center text-xs">
                {{ imageListError || (images.length ? '没有匹配的镜像，可手动输入' : '暂无本地镜像，可手动输入') }}
              </div>
            </template>
          </a-select>
        </a-form-item>
      </div>
      <template v-if="fullConfig">
        <div class="mb-4 flex flex-wrap gap-4">
          <a-checkbox v-model="form.pull">
            强制拉取镜像
          </a-checkbox>
          <a-checkbox v-model="form.autoRemove">
            退出后自动删除
          </a-checkbox>
          <a-checkbox v-model="form.publishAll" :disabled="!canPublishPorts">
            发布镜像声明的所有端口
          </a-checkbox>
        </div>
        <a-form-item label="端口映射">
          <template #label>
            <span>端口映射</span>
            <a-popover trigger="click" position="bottom">
              <span class="inline-flex">
                <a-tooltip content="查看端口映射格式">
                  <a-button type="text" size="mini" aria-label="查看端口映射格式">
                    <template #icon>
                      <icon-question-circle />
                    </template>
                  </a-button>
                </a-tooltip>
              </span>
              <template #content>
                <div class="max-w-72 text-xs leading-relaxed">
                  <p class="mt-0 mb-2">
                    每行一项，默认使用 TCP。省略绑定地址时发布到宿主机的所有接口。
                  </p>
                  <ul class="m-0 list-none space-y-1 p-0">
                    <li><code>8080:80</code> · 指定宿主机端口</li>
                    <li><code>80</code> · 自动分配宿主机端口</li>
                    <li><code>5353:53/udp</code> · 指定协议，可用 TCP、UDP、SCTP</li>
                    <li><code>127.0.0.1:8080:80</code> · 绑定 IPv4</li>
                    <li><code>[::1]:8080:80</code> · 绑定 IPv6</li>
                    <li><code>127.0.0.1::80</code> · 绑定地址并自动分配端口</li>
                    <li><code>8000-8002:80-82</code> · 按顺序映射等长端口段</li>
                  </ul>
                </div>
              </template>
            </a-popover>
          </template>
          <a-textarea v-model="form.ports" :disabled="!canPublishPorts" placeholder="每行一项" />
          <template v-if="!canPublishPorts" #extra>
            当前网络模式不支持端口发布。
          </template>
        </a-form-item>
      </template>
      <a-collapse :default-active-key="containerId ? ['resources'] : []" :bordered="false">
        <a-collapse-item v-if="fullConfig" key="network" header="网络">
          <div class="grid gap-x-4 sm:grid-cols-2">
            <a-form-item label="网络">
              <a-select v-model="form.network" :options="networks" allow-create allow-search allow-clear placeholder="默认由 Docker 分配" />
            </a-form-item>
            <a-form-item label="主机名">
              <a-input v-model="form.hostname" />
            </a-form-item>
            <a-form-item label="域名">
              <a-input v-model="form.domain" />
            </a-form-item>
            <a-form-item label="MAC 地址">
              <a-input v-model="form.mac" :disabled="!canPublishPorts" />
              <template v-if="!canPublishPorts" #extra>
                当前网络模式没有可配置的独立网卡。
              </template>
            </a-form-item>
            <a-form-item label="静态 IPv4">
              <a-input v-model="form.ipv4" :disabled="!networkSubnets.ipv4" />
              <template #extra>
                {{ staticIPHint(networkSubnets.ipv4, 'IPv4') }}
              </template>
            </a-form-item>
            <a-form-item label="静态 IPv6">
              <a-input v-model="form.ipv6" :disabled="!networkSubnets.ipv6" />
              <template #extra>
                {{ staticIPHint(networkSubnets.ipv6, 'IPv6') }}
              </template>
            </a-form-item>
            <a-form-item label="DNS 服务器">
              <a-textarea v-model="form.dns" placeholder="每行一个 IP" />
            </a-form-item>
            <a-form-item label="主机映射">
              <a-textarea v-model="form.hosts" placeholder="每行一项，例如 app.local:192.168.1.5" />
            </a-form-item>
          </div>
        </a-collapse-item>
        <a-collapse-item v-if="fullConfig" key="mounts" header="挂载">
          <a-form-item label="卷与目录">
            <template #label>
              <span>卷与目录</span>
              <a-popover trigger="click" position="bottom">
                <span class="inline-flex">
                  <a-tooltip content="查看挂载格式">
                    <a-button type="text" size="mini" aria-label="查看挂载格式">
                      <template #icon>
                        <icon-question-circle />
                      </template>
                    </a-button>
                  </a-tooltip>
                </span>
                <template #content>
                  <div class="max-w-80 text-xs leading-relaxed">
                    <p class="mt-0 mb-2">
                      每行一项，使用 Docker <code>-v</code> 格式。容器路径须为绝对路径。
                    </p>
                    <ul class="m-0 list-none space-y-1 p-0">
                      <li><code>/data</code> · 在容器中挂载匿名卷</li>
                      <li><code>app-data:/data</code> · 挂载命名卷</li>
                      <li><code>/srv/app:/app</code> · 挂载宿主机目录</li>
                      <li><code>/srv/app.conf:/app/config:ro</code> · 只读挂载宿主机文件</li>
                      <li><code>app-data:/data:ro,nocopy</code> · 只读挂载卷，跳过初始化复制</li>
                      <li><code>/srv/app:/app:ro,rslave</code> · 用逗号组合选项</li>
                    </ul>
                    <p class="mt-2 mb-0">
                      <code>rw</code> 为默认读写，<code>ro</code> 为只读。宿主机绑定可用 <code>private</code>、<code>rprivate</code>、<code>shared</code>、<code>rshared</code>、<code>slave</code>、<code>rslave</code> 设置挂载传播，SELinux 环境可用 <code>z</code> 或 <code>Z</code>。
                    </p>
                  </div>
                </template>
              </a-popover>
            </template>
            <a-textarea v-model="form.mounts" placeholder="每行一项" />
          </a-form-item>
        </a-collapse-item>
        <a-collapse-item v-if="fullConfig" key="command" header="启动命令">
          <div class="grid gap-x-4 sm:grid-cols-2">
            <a-form-item label="Entrypoint">
              <a-input v-model="form.entrypoint" placeholder="例如 /bin/sh" />
            </a-form-item>
            <a-form-item label="工作目录">
              <a-input v-model="form.workdir" placeholder="例如 /app" />
            </a-form-item>
            <a-form-item label="用户">
              <a-input v-model="form.user" placeholder="例如 1000:1000" />
            </a-form-item>
          </div>
          <a-form-item label="命令参数">
            <a-textarea v-model="form.command" placeholder="每行一个参数，按顺序传给容器" />
          </a-form-item>
          <div class="mb-4 flex flex-wrap gap-4">
            <a-checkbox v-model="form.tty">
              分配伪终端
            </a-checkbox>
            <a-checkbox v-model="form.interactive">
              保持标准输入打开
            </a-checkbox>
          </div>
        </a-collapse-item>
        <a-collapse-item key="resources" header="资源限制与重启策略">
          <div class="grid gap-x-4 sm:grid-cols-2">
            <a-form-item label="CPU 核数">
              <a-input-number v-model="form.cpus" :disabled="Boolean(form.cpuPeriod || form.cpuQuota)" :min="0.01" :max="hostCapacity?.cpus" :step="0.1" :placeholder="hostCapacity ? `未限额 (${hostCapacity.cpus} 核)` : '未限额'" />
              <template v-if="form.cpuPeriod || form.cpuQuota" #extra>
                当前使用 CFS 周期或配额，请在高级资源设置中修改。
              </template>
            </a-form-item>
            <a-form-item label="内存限制（MiB）">
              <a-input-number v-model="form.memory" :min="6" :max="hostMemoryMiB" :placeholder="hostCapacity ? `未限额 (${formatDockerMemory(hostCapacity.memory)})` : '未限额'" />
            </a-form-item>
            <a-form-item label="重启策略">
              <a-select v-model="form.restart" :disabled="form.autoRemove">
                <a-option value="no">
                  不自动重启
                </a-option>
                <a-option value="on-failure">
                  失败时重启
                </a-option>
                <a-option value="always">
                  总是重启
                </a-option>
                <a-option value="unless-stopped">
                  除非手动停止
                </a-option>
              </a-select>
            </a-form-item>
            <a-form-item v-if="form.restart === 'on-failure' && !form.autoRemove" label="最多重试次数">
              <a-input-number v-model="form.retries" :min="0" :precision="0" placeholder="0 表示不限次数" />
            </a-form-item>
          </div>
          <a-collapse v-model:active-key="advancedResourceSections" :bordered="false">
            <a-collapse-item key="advanced" header="高级资源设置">
              <div class="grid gap-x-4 sm:grid-cols-2">
                <a-form-item label="CPU 权重">
                  <a-input-number v-model="form.cpuShares" :min="2" :max="262144" placeholder="留空使用默认权重" />
                </a-form-item>
                <a-form-item v-for="field in resourceFields" :key="field.key" :label="field.label">
                  <a-input-number v-model="form[field.key]" :disabled="'cfs' in field && !!form.cpus" :min="field.min" :precision="field.precision" />
                </a-form-item>
                <a-form-item label="绑定 CPU 核心">
                  <a-input v-model="form.cpuSet" placeholder="例如 0-2,4" />
                </a-form-item>
                <a-form-item label="NUMA 内存节点">
                  <a-input v-model="form.numaSet" placeholder="例如 0,1" />
                </a-form-item>
              </div>
            </a-collapse-item>
          </a-collapse>
        </a-collapse-item>
        <a-collapse-item v-if="fullConfig" key="metadata" header="环境变量与标签">
          <a-form-item label="环境变量">
            <monaco-editor v-if="visible" v-model="form.env" language="shell" label="环境变量" height="10rem" />
            <template #extra>
              每行一项，例如 TZ=Asia/Shanghai。
            </template>
          </a-form-item>
          <a-form-item label="标签">
            <monaco-editor v-if="visible" v-model="form.labels" language="ini" label="标签" height="10rem" />
            <template #extra>
              每行一项，例如 app=nginx。
            </template>
          </a-form-item>
        </a-collapse-item>
      </a-collapse>
    </a-form>
    <template #footer>
      <app-modal-footer>
        <template v-if="containerId" #leading>
          <label class="flex items-center gap-2">
            <a-switch v-model="hotUpdate" :disabled="busy" aria-label="热更新" />
            热更新
          </label>
        </template>
        <a-button :disabled="busy" @click="emit('close')">
          取消
        </a-button>
        <a-button type="primary" :status="rebuilding ? 'warning' : undefined" :loading="busy" :disabled="loading || !!loadError || (rebuilding && !!rebuildBlocked)" @click="submit">
          {{ rebuilding ? '重建容器' : containerId ? '保存' : '创建' }}
        </a-button>
      </app-modal-footer>
    </template>
  </app-modal>
</template>

<script setup lang="ts">
import type { DockerHostCapacity } from '@/utils/docker'
import { IconQuestionCircle } from '@arco-design/web-vue/es/icon'
import { computed, ref, watch } from 'vue'
import { formatDockerMemory } from '@/utils/docker'

const props = defineProps<{ visible: boolean, containerId?: string, hostCapacity?: DockerHostCapacity }>()
const emit = defineEmits<{ close: [] }>()
const hostMemoryMiB = computed(() => props.hostCapacity
  ? props.hostCapacity.memory / 1024 ** 2
  : undefined)

function defaults() {
  return {
    name: '',
    image: '',
    pull: false,
    autoRemove: false,
    publishAll: false,
    ports: '',
    network: '',
    hostname: '',
    domain: '',
    mac: '',
    ipv4: '',
    ipv6: '',
    dns: '',
    hosts: '',
    mounts: '',
    entrypoint: '',
    workdir: '',
    user: '',
    command: '',
    tty: false,
    interactive: false,
    env: '',
    labels: '',
    cpus: undefined as number | undefined,
    cpuShares: undefined as number | undefined,
    memory: undefined as number | undefined,
    cpuPeriod: undefined as number | undefined,
    cpuQuota: undefined as number | undefined,
    cpuRTPeriod: undefined as number | undefined,
    cpuRTRuntime: undefined as number | undefined,
    blockIO: undefined as number | undefined,
    memoryReservation: undefined as number | undefined,
    memorySwap: undefined as number | undefined,
    pids: undefined as number | undefined,
    cpuSet: '',
    numaSet: '',
    restart: 'no',
    retries: 0,
  }
}

const form = ref(defaults())
const hotUpdate = ref(true)
const advancedResourceSections = ref<(string | number)[]>([])
const rebuilding = computed(() => !!props.containerId && !hotUpdate.value)
const fullConfig = computed(() => !props.containerId || rebuilding.value)
const rebuildBlocked = ref('')
const resourceFields = [
  {
    key: 'cpuPeriod',
    label: 'CPU CFS 周期（µs）',
    min: 1000,
    precision: 0,
    cfs: true,
  },
  {
    key: 'cpuQuota',
    label: 'CPU CFS 配额（µs）',
    min: -1,
    precision: 0,
    cfs: true,
  },
  {
    key: 'cpuRTPeriod',
    label: 'CPU 实时周期（µs）',
    min: 0,
    precision: 0,
  },
  {
    key: 'cpuRTRuntime',
    label: 'CPU 实时运行时间（µs）',
    min: 0,
    precision: 0,
  },
  {
    key: 'blockIO',
    label: '块设备 I/O 权重',
    min: 0,
    precision: 0,
  },
  {
    key: 'memoryReservation',
    label: '内存预留（MiB）',
    min: 0,
    precision: 2,
  },
  {
    key: 'memorySwap',
    label: '内存与交换空间总限额（MiB，-1 为不限）',
    min: -1,
    precision: 2,
  },
  {
    key: 'pids',
    label: '进程数量上限（-1 为不限）',
    min: -1,
    precision: 0,
  },
] as const
let baseline = defaults()
const images = ref<string[]>([])
const imagesLoading = ref(false)
const imageListError = ref('')
const networks = ref<string[]>([])
const loading = ref(false)
const busy = ref(false)
const error = ref('')
const loadError = ref('')
const networkSubnets = ref<{ ipv4?: string, ipv6?: string }>({})
const networkLoading = ref(false)
const networkReadError = ref(false)
const canPublishPorts = computed(() => form.value.network !== 'host' && form.value.network !== 'none')
const customNetwork = computed(() => Boolean(form.value.network && form.value.network !== 'bridge' && canPublishPorts.value))

watch(() => [props.visible, form.value.network] as const, async ([visible, network], _, onCleanup) => {
  networkSubnets.value = {}
  networkReadError.value = false
  networkLoading.value = false
  if (!visible || !customNetwork.value)
    return
  const controller = new AbortController()
  onCleanup(() => controller.abort())
  networkLoading.value = true
  try {
    const response = await fetch(`/api/v1/docker/resources/networks/detail/${encodeURIComponent(network)}`, { signal: controller.signal })
    if (!response.ok)
      throw new Error('无法读取网络配置')
    const result: { IPAM?: { Config?: { Subnet?: string }[] } } = await response.json()
    if (!controller.signal.aborted) {
      const subnets = result.IPAM?.Config ?? []
      networkSubnets.value = {
        ipv4: subnets.flatMap(({ Subnet }) => Subnet && !Subnet.includes(':')
          ? [Subnet]
          : []).join('、'),
        ipv6: subnets.flatMap(({ Subnet }) => Subnet?.includes(':')
          ? [Subnet]
          : []).join('、'),
      }
    }
  }
  catch {
    if (!controller.signal.aborted)
      networkReadError.value = true
  }
  finally {
    if (!controller.signal.aborted)
      networkLoading.value = false
  }
})

function staticIPHint(subnet: string | undefined, family: string) {
  if (subnet)
    return `留空由 Docker 分配。可用网段 ${subnet}。`
  if (!customNetwork.value)
    return '选择配置了网段的自定义网络后可填写。'
  if (networkLoading.value)
    return '正在读取网络配置。'
  if (networkReadError.value)
    return '无法读取网络配置，暂不能填写静态地址。'
  return `当前网络没有配置 ${family} 网段。`
}

watch(() => [props.visible, props.containerId] as const, async ([visible, id], _, onCleanup) => {
  if (!visible)
    return
  const controller = new AbortController()
  onCleanup(() => controller.abort())
  error.value = ''
  loadError.value = ''
  hotUpdate.value = true
  advancedResourceSections.value = []
  rebuildBlocked.value = ''
  loading.value = !!id
  form.value = defaults()
  const signal = controller.signal
  imagesLoading.value = true
  imageListError.value = ''
  void Promise.allSettled([
    fetch('/api/v1/docker/resources/images', { signal }).then(async (response) => {
      if (!response.ok)
        throw new Error('无法读取本地镜像')
      const rows: { Repository: string, Tag: string }[] = await response.json()
      if (!signal.aborted) {
        images.value = [
          ...new Set(rows.filter(row => row.Repository && row.Tag && row.Repository !== '<none>' && row.Tag !== '<none>').map(row => `${row.Repository}:${row.Tag}`)),
        ].sort()
      }
    }).catch(() => {
      if (!signal.aborted)
        imageListError.value = '无法读取本地镜像，可手动输入'
    }).finally(() => {
      if (!signal.aborted)
        imagesLoading.value = false
    }),
    fetch('/api/v1/docker/resources/networks', { signal }).then(async (response) => {
      if (response.ok && !signal.aborted) {
        const rows: { Name: string }[] = await response.json()
        if (!signal.aborted)
          networks.value = rows.map(row => row.Name).sort()
      }
    }),
  ])
  if (!id)
    return
  try {
    const response = await fetch(`/api/v1/docker/containers/${encodeURIComponent(id)}/editable-config`, { signal })
    if (!response.ok)
      throw new Error('无法读取容器配置')
    const { rebuildBlocked: reason, ...config } = await response.json()
    if (!signal.aborted) {
      rebuildBlocked.value = reason ?? ''
      form.value = {
        ...defaults(),
        ...config,
      }
      baseline = { ...form.value }
    }
  }
  catch {
    if (!signal.aborted)
      loadError.value = '无法读取容器配置，请关闭后重试'
  }
  finally {
    if (!signal.aborted)
      loading.value = false
  }
})

function lines(value: string) {
  return value.split(/\r?\n/).filter(line => line.trim() !== '')
}

async function submit() {
  if (busy.value || loading.value || loadError.value || (rebuilding.value && rebuildBlocked.value))
    return false
  const value = form.value
  error.value = ''
  if (!value.name.trim() || (fullConfig.value && !value.image.trim())) {
    error.value = fullConfig.value ? '请输入名称和镜像' : '请输入容器名称'
    return false
  }
  if (props.hostCapacity && value.cpus !== undefined && value.cpus > props.hostCapacity.cpus) {
    error.value = `CPU 核数不能超过宿主机的 ${props.hostCapacity.cpus} 核`
    return false
  }
  if (hostMemoryMiB.value !== undefined && value.memory !== undefined && value.memory > hostMemoryMiB.value) {
    error.value = '内存限制不能超过宿主机总内存'
    return false
  }
  const hotEditing = !!props.containerId && hotUpdate.value
  if (hotEditing && ([
    'cpus',
    'cpuShares',
    'memory',
    ...resourceFields.map(field => field.key),
  ] as const).some(key => baseline[key] !== undefined && value[key] == null)) {
    error.value = '已有的资源限制需要填写新值'
    return false
  }
  if (fullConfig.value && customNetwork.value && (value.ipv4 || value.ipv6) && (networkLoading.value || networkReadError.value)) {
    error.value = '请先确认所选网络的静态地址配置'
    return false
  }
  busy.value = true
  try {
    const restart = value.autoRemove
      ? 'no'
      : value.restart === 'on-failure' && value.retries > 0
        ? `on-failure:${value.retries}`
        : value.restart
    const keys = [
      'cpus',
      'cpuShares',
      'memory',
      'cpuSet',
      'numaSet',
      ...resourceFields.map(field => field.key),
    ] as const
    const resources = Object.fromEntries(keys.flatMap((key) => {
      const setting = value[key]
      if (setting == null || (hotEditing
        ? setting === baseline[key]
        : setting === '')) {
        return []
      }
      return [
        [key, setting],
      ]
    }))
    if (!hotEditing || value.restart !== baseline.restart || value.retries !== baseline.retries)
      resources.restart = restart
    const name = value.name.trim()
    const renamed = name !== baseline.name
    const body = hotEditing
      ? {
          action: 'update',
          target: props.containerId,
          name: renamed ? name : '',
          config: resources,
        }
      : {
          action: rebuilding.value ? 'rebuild' : 'create',
          target: props.containerId || name,
          name,
          image: value.image.trim(),
          ports: canPublishPorts.value
            ? lines(value.ports).map(port => port.trim())
            : [],
          config: {
            ...resources,
            pull: value.pull,
            autoRemove: value.autoRemove,
            publishAll: canPublishPorts.value && value.publishAll,
            network: value.network?.trim(),
            hostname: value.hostname.trim(),
            domain: value.domain.trim(),
            mac: canPublishPorts.value
              ? value.mac.trim()
              : '',
            ipv4: networkSubnets.value.ipv4
              ? value.ipv4.trim()
              : '',
            ipv6: networkSubnets.value.ipv6
              ? value.ipv6.trim()
              : '',
            dns: lines(value.dns).map(item => item.trim()),
            hosts: lines(value.hosts).map(item => item.trim()),
            mounts: lines(value.mounts).map(item => item.trim()),
            entrypoint: value.entrypoint.trim(),
            workdir: value.workdir.trim(),
            user: value.user.trim(),
            command: lines(value.command),
            tty: value.tty,
            interactive: value.interactive,
            env: lines(value.env),
            labels: lines(value.labels),
          },
        }
    if (hotEditing && !renamed && !Object.keys(resources).length) {
      emit('close')
      return true
    }
    const response = await fetch('/api/v1/docker/resources/containers/actions', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    })
    if (!response.ok)
      throw new Error((await response.json().catch(() => null))?.error ?? '保存容器失败')
    const task: { id: string } = await response.json()
    emit('close')
    window.dispatchEvent(new CustomEvent('easy-deploy:open-task', { detail: task.id }))
    return true
  }
  catch (cause) {
    error.value = cause instanceof Error
      ? cause.message
      : '保存容器失败'
    return false
  }
  finally {
    busy.value = false
  }
}
</script>
