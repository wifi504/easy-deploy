import type { ManagementPage } from '@/utils/managementPage'
import { AuthResponseError } from '@/utils/auth'

export interface HostSettings {
  motd: string
  motdError?: string
  hostname: string
  canHostname: boolean
  dns: string[] | null
  dnsConfigured: string[] | null
  canDNS: boolean
  dnsProvider: string
  canProxy: boolean
  proxyConfigured: boolean
  noProxy: string
}

export interface ClockSettings {
  now: string
  available: boolean
  zone: string
  zoneAbbreviation?: string
  zones: string[] | null
  canSync: boolean
  sync: boolean
  synchronized: boolean
  canConfigureServers: boolean
  servers: string[] | null
  provider: string
}

export interface Repository {
  id: string
  name: string
  kind: string
  url: string
  editable: boolean
  deletable: boolean
}

export interface PackageSettings {
  engine: string
  canMirror: boolean
  canAddSource: boolean
  canClean: boolean
  canProxy: boolean
  proxyConfigured: boolean
  canUpdate: boolean
  autoUpdate: boolean
}

export interface Mount {
  'path': string
  'source': string
  'type': string
  'bytes': number
  'used': number
  'available'?: number
  'maj:min': string
  'options': string
  'canUnmount': boolean
  'pending'?: boolean
  'canCancelAutomatic'?: boolean
}

export interface Volume {
  id: string
  name: string
  group: string
  path: string
  device: string
  mount: string
  type: string
  bytes: number
  free: number
  groupBytes?: number
  layout?: string
  canGrow: boolean
  reason?: string
}

export interface StorageSettings {
  mounts: Mount[]
  volumes: Volume[]
  mountError?: string
  error?: string
}

export interface BlockDevice {
  'name': string
  'path': string
  'type': string
  'maj:min': string
  'size': number
  'start': number | null
  'fstype': string | null
  'uuid': string | null
  'ro': boolean
  'model'?: string
  'serial'?: string
  'tran'?: string
  'rota'?: boolean
  'pttype'?: string
  'label'?: string
  'partuuid'?: string
  'children'?: BlockDevice[]
}

export interface DiskInventory extends StorageSettings {
  devices: BlockDevice[] | null
  physicalVolumes: Record<string, string[]>
  physicalUsage?: Record<string, { bytes: number, free: number }>
  groups: Record<string, { bytes: number, free: number, extent?: number, raid?: Record<string, { limit: number, unit: number }> }>
  automatic: Record<string, boolean>
  automaticTargets?: Record<string, string[]>
  diskError?: string
  configError?: string
}

export interface MountChange {
  enableAutomatic?: boolean
  readOnly?: boolean
  cancelAutomatic?: boolean
  target: string
  device: string
  identity: string
  automatic: boolean
  unmount: boolean
}

export interface DiskAction {
  operation: string
  device: string
  identity: string
  group: string
  name: string
  sizeMiB: number
  layout?: string
  useAllFree?: boolean
  startBytes: number
  filesystem: string
}

export interface DiskPlan {
  token: string
  target: string
  before: number
  after: number
  destructive: boolean
  members?: string[]
}

export interface DiskSmart {
  passed?: boolean
  temperature?: number
  powerOnHours?: number
  powerCycles?: number
  wear?: number
  mediaErrors?: number
  diagnostic?: string
  output?: string[]
}

export interface MOTDEntry {
  id: string
  name: string
  script: boolean
  enabled: boolean
  managed: boolean
  toggleable: boolean
  editable: boolean
}

export interface MOTDState {
  dynamic: boolean
  items: MOTDEntry[]
}

export interface MOTDPreview {
  text: string
  stderr?: string
  failed?: boolean
  truncated?: boolean
}

export const labels = {
  'host-motd-static-add': '新增静态 MOTD',
  'host-motd-static-edit': '编辑静态 MOTD',
  'host-motd-static-delete': '删除静态 MOTD',
  'host-motd-static-convert': '静态 MOTD 转为 Shell',
  'host-motd-add': '新增 MOTD 脚本',
  'host-motd-edit': '编辑 MOTD 脚本',
  'host-motd-delete': '删除 MOTD 脚本',
  'host-motd-toggle': '切换 MOTD 脚本',
  'host-name': '修改主机名',
  'host-dns': '修改 DNS',
  'host-proxy': '修改系统代理',
  'time-zone': '修改时区',
  'time-sync': '切换自动同步',
  'time-servers': '修改 NTP 服务器',
  'time-clock': '手动校时',
  'package-source-add': '新增第三方软件源',
  'package-source-delete': '删除第三方软件源',
  'package-mirror': '切换软件源',
  'package-proxy': '修改包管理代理',
  'package-refresh': '刷新软件索引',
  'package-clean': '清理下载缓存',
  'package-updates': '修改自动安全更新',
} as const

export type Operation = keyof typeof labels

export class SettingsError extends AuthResponseError {
  constructor(status: number, message: string, readonly partial: boolean) {
    super(status, message)
  }
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const response = await fetch(`/api/v1/host-settings${path}`, init)
  const body = await response.json().catch(() => null)
  if (!response.ok)
    throw new SettingsError(response.status, body?.message || body?.error || '无法完成通用设置请求。', body?.partial === true)
  return body as T
}

export const hostSettings = {
  motd: () => request<MOTDState>('/motd'),
  motdContent: (id: string) => request<{ text: string }>(`/motd/content?${new URLSearchParams({ id })}`),
  runMOTD: (input: { regenerate?: boolean, script?: { id?: string, value?: string } }) =>
    request<MOTDPreview>('/motd/preview', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(input),
    }),
  host: () => request<HostSettings>('/host'),
  clock: () => request<ClockSettings>('/clock'),
  packages: (page: number, size: number) => request<ManagementPage<Repository> & { settings: PackageSettings }>(`/packages?${new URLSearchParams({
    page: String(page),
    pageSize: String(size),
  })}`),
  storage: () => request<StorageSettings>('/storage'),
  disks: () => request<DiskInventory>('/disks'),
  smart: (device: string, identity: string, signal: AbortSignal) => request<DiskSmart>(`/disks/smart?${new URLSearchParams({ device, identity })}`, { signal }),
  diskAction: (phase: 'preview' | 'apply', action: DiskAction & { token?: string }) => request<DiskPlan | null>(`/disks/actions/${phase}`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(action),
  }),
  mounts: (page: number, size: number) => request<ManagementPage<Mount>>(`/disks/mounts?${new URLSearchParams({
    page: String(page),
    pageSize: String(size),
  })}`),
  changeMount: (change: MountChange) => request<void>('/disks/mount', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(change),
  }),
  apply: (input: { operation: Operation, value?: string, id?: string, name?: string, enabled?: boolean, servers?: string[], proxyUsername?: string, proxyPassword?: string, source?: { name: string, suite: string, components: string, keyring: string } }) =>
    request<{ message?: string }>('/actions', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(input),
    }),
}
