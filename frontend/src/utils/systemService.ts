import type { ManagementPage } from '@/utils/managementPage'
import { AuthResponseError } from '@/utils/auth'

export interface SystemService {
  name: string
  description: string
  load: string
  active: string
  sub: string
  boot: string
  protected: boolean
  aliases?: string[]
  fragment?: string
  canStart?: boolean
  canStop?: boolean
}

export interface ServiceLog {
  cursor: string
  time: number
  priority?: string
  message: string
}

export type ServiceAction = 'start' | 'stop' | 'restart' | 'enable' | 'disable'

const base = '/api/v1/system-services'

async function request(path: string, init?: RequestInit) {
  const response = await fetch(path, init)
  if (!response.ok) {
    const problem = await response.json().catch(() => null)
    throw new AuthResponseError(response.status, problem?.error ?? '系统服务请求失败，请重试。')
  }
  return response
}

export const systemServices = {
  async list(page: number, pageSize: number, filters: { q: string, active: string, boot: string }): Promise<ManagementPage<SystemService>> {
    return (await request(`${base}?${new URLSearchParams({
      page: String(page),
      pageSize: String(pageSize),
      ...filters,
    })}`)).json()
  },
  async detail(name: string): Promise<SystemService> {
    return (await request(`${base}/${encodeURIComponent(name)}`)).json()
  },
  async unitFiles(name: string): Promise<{ content: string }> {
    return (await request(`${base}/${encodeURIComponent(name)}/unit-files`)).json()
  },
  async apply(name: string, action: ServiceAction) {
    await request(`${base}/${encodeURIComponent(name)}/actions`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ action }),
    })
  },
  async olderLogs(name: string, before: string, signal: AbortSignal): Promise<{ items: ServiceLog[], hasMore: boolean }> {
    const path = `${base}/${encodeURIComponent(name)}/logs/history?${new URLSearchParams({ before })}`
    return (await request(path, { signal })).json()
  },
  logs(name: string, cursor: string) {
    return new EventSource(`${base}/${encodeURIComponent(name)}/logs?${new URLSearchParams({ cursor })}`)
  },
}
