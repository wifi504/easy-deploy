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
  path: string
  source: string
  type: string
  bytes: number
  used: number
}

export interface Volume {
  id: string
  name: string
  group: string
  path: string
  mount: string
  type: string
  bytes: number
  free: number
  groupBytes?: number
  canGrow: boolean
  reason?: string
}

export interface StorageSettings {
  mounts: Mount[]
  volumes: Volume[]
  error?: string
}

export interface Growth {
  id: string
  addMiB: number
  expectedBytes?: number
  expectedMount?: string
  expectedTarget?: number
}

export interface GrowthPreview {
  volume: Volume
  currentFS: number
  target: number
  remaining: number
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
  'storage-grow': '手动扩容',
  'storage-filesystem': '继续扩展文件系统',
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
  preview: (id: string, addMiB: number, filesystem: boolean) => request<GrowthPreview>(`/storage/preview?${new URLSearchParams({
    id,
    addMiB: String(addMiB),
    filesystem: String(filesystem),
  })}`),
  apply: (input: { operation: Operation, value?: string, id?: string, name?: string, enabled?: boolean, servers?: string[], grow?: Growth, proxyUsername?: string, proxyPassword?: string, source?: { name: string, suite: string, components: string, keyring: string } }) =>
    request<{ message?: string }>('/actions', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(input),
    }),
}
