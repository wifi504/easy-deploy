import type { ManagementPage, ManagementPageSize } from '@/utils/managementPage'
import { AuthResponseError } from '@/utils/auth'

export type NativeEngine = 'nftables' | 'iptables-nft' | 'iptables-legacy'
export type FirewallEngine = 'UFW' | 'firewalld' | NativeEngine

export type FirewallDirection = 'in' | 'out'

export interface FirewallBackend {
  name: string
  runtime: string
  boot: string
}

export interface FirewallRule {
  id: number
  source: FirewallEngine | 'nf_tables'
  scope: string
  action: string
  protocol: string
  port: string
  peer: string
  description: string
  editable?: FirewallRuleInput
}

interface FirewallPage extends ManagementPage<FirewallRule> {
  backends: FirewallBackend[]
  warnings?: string[]
  canManageUFW?: boolean
  canManageFirewalld?: boolean
  initialPorts?: number[]
  trial?: FirewallTrial
  native?: NativeFirewall
}

export async function readFirewallRules(direction: FirewallDirection, page: number, pageSize: ManagementPageSize): Promise<FirewallPage> {
  const response = await fetch(`/api/v1/firewall/rules?direction=${direction}&page=${page}&pageSize=${pageSize}`)
  if (!response.ok) {
    const problem = await response.json().catch(() => null)
    const message = response.status === 404
      ? '此版本的后端不支持防火墙管理。'
      : '无法读取防火墙状态和规则'
    throw new AuthResponseError(response.status, problem?.error ?? message)
  }
  return response.json()
}

export type FirewallAction = 'allow' | 'deny' | 'reject'
export type FirewallOperation = 'add' | 'edit' | 'delete' | 'enable' | 'disable' | 'policy' | 'initialize'

export interface NativeFirewall {
  engine: NativeEngine | ''
  enabled: boolean
  incoming: FirewallAction
  outgoing: FirewallAction
  available?: NativeEngine[]
}

export interface FirewallTrial {
  id: string
  deadline: string
}

export interface FirewallRuleInput {
  action: FirewallAction
  direction: FirewallDirection
  protocol: 'tcp' | 'udp'
  port: string
  peer: string
  remark?: string
  local?: string
}

export interface FirewallChange {
  operation: FirewallOperation
  backend?: FirewallEngine
  rule?: FirewallRuleInput
  previous?: FirewallRuleInput
  direction?: 'incoming' | 'outgoing'
  policy?: FirewallAction
  ports?: number[]
}

async function changeFirewall(path: string, body: FirewallChange | Record<string, never>) {
  const response = await fetch(`/api/v1/firewall/trial${path}`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })
  if (!response.ok) {
    const problem = await response.json().catch(() => null)
    throw new AuthResponseError(response.status, problem?.error ?? '防火墙变更失败')
  }
  return response
}

export async function startFirewallTrial(change: FirewallChange): Promise<FirewallTrial> {
  const response = await changeFirewall('', change)
  return response.json()
}

export async function finishFirewallTrial(trial: FirewallTrial, resolution: 'confirm' | 'rollback') {
  await changeFirewall(`/${encodeURIComponent(trial.id)}/${resolution}`, {})
}
