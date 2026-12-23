import type { ManagementPage, ManagementPageSize } from '@/utils/managementPage'

export interface SystemAccount {
  name: string
  uid: number
  home: string
  passwordStatus?: string
  publicKeyStatus?: string
  sudoEnabled?: boolean
  sudoEditable?: boolean
}

export interface SSHStatus {
  pendingUntil?: string | null
  ssh?: {
    available: boolean
    unit: string
    serviceState: string
    socketState: string
    ports: string[] | null
    rootLogin: string
    passwordAuth: string
    publicKeyAuth: string
    configError: string
    configNotice?: string
  }
}

export interface PublicKey {
  fingerprint: string
  algorithm: string
  comment: string
  managed: boolean
}

async function request<T>(path: string, payload?: Record<string, string | number | boolean>): Promise<T> {
  const response = await fetch(`/api/v1/ssh/${path}`, payload
    ? {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(payload),
      }
    : undefined)
  if (!response.ok) {
    const body = await response.json().catch(() => null)
    throw new Error(body?.error || 'SSH 管理请求失败')
  }
  return response.status === 204
    ? undefined as T
    : response.json()
}

export const ssh = {
  status: () => request<SSHStatus>('status'),
  users: (page: number, pageSize: ManagementPageSize) => request<ManagementPage<SystemAccount>>(`users?page=${page}&pageSize=${pageSize}`),
  create: (input: { name: string }) =>
    request<SystemAccount>('users', input),
  remove: (target: SystemAccount, confirmation: { nameConfirmation: string, removeHome: boolean }) =>
    request<void>(`users/${encodeURIComponent(target.name)}/delete`, { ...confirmation, uid: target.uid, home: target.home }),
  setSudo: (target: SystemAccount, enabled: boolean) =>
    request<void>(`users/${encodeURIComponent(target.name)}/sudo`, { uid: target.uid, enabled }),
  keys: (name: string) => request<PublicKey[]>(`users/${encodeURIComponent(name)}/keys`),
  keyChallenge: (name: string) =>
    request<{ challenge: string }>(`users/${encodeURIComponent(name)}/key-challenge`, {}),
  change: (name: string, operation: string, payload: Record<string, string>) =>
    request<PublicKey[] | undefined>(`users/${encodeURIComponent(name)}/${operation}`, payload),
  queuePolicy: (payload: Record<string, string | number | boolean>) =>
    request<{ id: string }>('policy/apply?background=true', payload),
}
