export const dockerPages = [
  { key: 'containers', label: '容器' },
  { key: 'compose', label: '编排' },
  { key: 'images', label: '镜像' },
  { key: 'networks', label: '网络' },
  { key: 'volumes', label: '存储卷' },
  { key: 'repositories', label: '仓库' },
  { key: 'settings', label: 'Docker 设置' },
] as const

export type DockerPage = typeof dockerPages[number]['key']

export interface DockerHostCapacity {
  cpus: number
  memory: number
}

export function formatDockerMemory(bytes: number) {
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB', 'PiB']
  const index = Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1)
  return `${(bytes / 1024 ** index).toLocaleString(undefined, { maximumFractionDigits: 2 })} ${units[index]}`
}

const durationUnits: Record<string, string> = {
  second: '秒',
  minute: '分钟',
  hour: '小时',
  day: '天',
  week: '周',
  month: '个月',
  year: '年',
}

function formatDockerDuration(value: string) {
  const match = /^(?:(about|less than|over) )?(\d+|an?|a few) (second|minute|hour|day|week|month|year)s?$/i.exec(value)
  if (!match)
    return
  const [, qualifier, amount, unit] = match
  const prefix = { 'about': '约', 'less than': '不到', 'over': '超过' }[qualifier?.toLowerCase() ?? ''] ?? ''
  const quantity = /^an?$/i.test(amount!)
    ? '1'
    : amount!.toLowerCase() === 'a few'
      ? '几'
      : amount
  const label = durationUnits[unit!.toLowerCase()]
  return quantity === '几'
    ? `${prefix}几${label}`
    : [prefix, quantity, label].filter(Boolean).join(' ')
}

const healthLabels: Record<string, string> = {
  'healthy': '健康',
  'unhealthy': '不健康',
  'health: starting': '健康检查启动中',
  'paused': '已暂停',
}

export function formatDockerContainerStatus(raw?: string | number) {
  const status = String(raw ?? '').trim()
  if (!status)
    return '—'
  const fixed: Record<string, string> = { 'created': '已创建', 'dead': '已失效', 'removal in progress': '删除中' }
  const statusKey = status.toLowerCase()
  if (Object.hasOwn(fixed, statusKey))
    return fixed[statusKey]
  const up = /^Up (.+?)(?: \(([^)]+)\))?$/i.exec(status)
  if (up) {
    const duration = formatDockerDuration(up[1]!)
    const healthKey = up[2]?.toLowerCase() ?? ''
    const health = Object.hasOwn(healthLabels, healthKey)
      ? healthLabels[healthKey]
      : undefined
    if (duration && (!up[2] || health)) {
      return `已运行 ${duration}${health
        ? ` · ${health}`
        : ''}`
    }
    return status
  }
  const stopped = /^(Exited|Restarting) \((-?\d+)\) (.+) ago$/i.exec(status)
  if (stopped) {
    const duration = formatDockerDuration(stopped[3]!)
    if (duration) {
      return stopped[1]!.toLowerCase() === 'exited'
        ? `${duration}前退出 · 退出码 ${stopped[2]}`
        : `重启中 · ${duration}前退出 · 退出码 ${stopped[2]}`
    }
  }
  return status
}
