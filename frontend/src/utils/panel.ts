import type { User } from '@/utils/auth'
import type { ManagementPage, ManagementPageSize } from '@/utils/managementPage'
import { AuthResponseError } from '@/utils/auth'

export interface PanelUser extends User {
  enabled: boolean
  createdAt: string
}

export interface AuditEvent {
  id: number
  domain: string
  actorUsername: string
  actorId: number
  targetUsername: string
  targetId: number
  action: string
  detail: string
  createdAt: string
}

async function request<T>(path: string, method = 'GET', payload?: object): Promise<T> {
  const response = await fetch(`/api/v1/panel/${path}`, {
    method,
    headers: payload
      ? { 'Content-Type': 'application/json' }
      : undefined,
    body: payload
      ? JSON.stringify(payload)
      : undefined,
  })
  if (!response.ok) {
    const problem = await response.json().catch(() => null)
    throw new AuthResponseError(response.status, problem?.error ?? '面板管理请求失败')
  }
  return method === 'GET'
    ? response.json()
    : undefined as T
}

export const panel = {
  users: (page: number, pageSize: ManagementPageSize) => request<ManagementPage<PanelUser>>(`users?page=${page}&pageSize=${pageSize}`),
  create: (username: string, password: string) => request<void>('users', 'POST', { username, password }),
  update: (id: number, change: { username?: string, password?: string, enabled?: boolean }) =>
    request<void>(`users/${id}`, 'PATCH', change),
  remove: (id: number) => request<void>(`users/${id}`, 'DELETE'),
  audit: (page: number, pageSize: ManagementPageSize) => request<ManagementPage<AuditEvent>>(`audit?page=${page}&pageSize=${pageSize}`),
}

export function panelTime(value: string) {
  return new Date(`${value.replace(' ', 'T')}Z`).toLocaleString()
}
