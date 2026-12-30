import { defineStore } from 'pinia'
import { computed, ref, shallowReactive, watch } from 'vue'

export interface TerminalSession {
  id: string
  name: string
  running: boolean
  createdAt: string
}

interface Position {
  x: number
  y: number
}

export interface WindowLayout {
  box: Position & { width: number, height: number }
  collapsed?: Position
  minimized: boolean
}

interface WindowState {
  layouts: Record<string, WindowLayout>
  open: string[]
  lastCommandSession?: string
}

function emptyWindowState(): WindowState {
  return { layouts: {}, open: [] }
}

function validPosition(value: unknown): value is Position {
  return !!value && typeof value === 'object'
    && 'x' in value && Number.isFinite(value.x)
    && 'y' in value && Number.isFinite(value.y)
}

function validLayout(value: unknown): value is WindowLayout {
  return !!value && typeof value === 'object'
    && 'box' in value && validPosition(value.box)
    && 'width' in value.box && Number.isFinite(value.box.width)
    && 'height' in value.box && Number.isFinite(value.box.height)
    && 'minimized' in value && typeof value.minimized === 'boolean'
    && (!('collapsed' in value) || validPosition(value.collapsed))
}

function readWindowState(key: string): WindowState {
  try {
    const saved = JSON.parse(localStorage.getItem(key) ?? 'null')
    if (saved?.layouts && typeof saved.layouts === 'object' && Array.isArray(saved.open)) {
      const layouts = Object.fromEntries(Object.entries(saved.layouts).filter(
        (entry): entry is [string, WindowLayout] => validLayout(entry[1]),
      ))
      const open = [
        ...new Set<string>(saved.open.filter((id: unknown) => typeof id === 'string' && Object.hasOwn(layouts, id))),
      ]
      const lastCommandSession = typeof saved.lastCommandSession === 'string'
        ? saved.lastCommandSession
        : undefined
      return { layouts, open, lastCommandSession }
    }
  }
  catch {
    // 本地状态不可读时，仍然可以正常使用终端。
  }
  return emptyWindowState()
}

const base = '/api/v1/terminal/sessions'

async function terminalRequest(path = '', init?: RequestInit) {
  const response = await fetch(base + path, init)
  if (!response.ok) {
    const body = await response.json().catch(() => null)
    throw new Error(body?.error ?? '终端请求失败')
  }
  return response
}

export const useTerminalStore = defineStore('terminal', () => {
  const sessions = ref<TerminalSession[]>([])
  const state = ref<WindowState>(emptyWindowState())
  const pendingCommands = shallowReactive(new Map<string, { text: string, finish: (error?: string) => void }>())
  let storageKey: string | undefined
  let accountEpoch = 0
  let sessionRevision = 0
  const lastCommandSession = computed(() => state.value.lastCommandSession)

  const windows = computed(() => state.value.open.flatMap((id) => {
    const layout = state.value.layouts[id]
    const session = sessions.value.find(item => item.id === id)
    return session && layout
      ? [
          { session, layout },
        ]
      : []
  }))

  watch(state, (value) => {
    if (!storageKey)
      return
    try {
      localStorage.setItem(storageKey, JSON.stringify(value))
    }
    catch {
      // 存储被禁用或已满时继续使用本次页面中的布局。
    }
  }, { deep: true, flush: 'sync' })

  function initialize(userId: number) {
    reset()
    const key = `easy-deploy-terminal-windows:${userId}`
    state.value = readWindowState(key)
    storageKey = key
    return refresh()
  }

  function readCommandChoice(key: string) {
    if (!storageKey)
      return undefined
    try {
      return localStorage.getItem(`${storageKey}:command-choice:${key}`) ?? undefined
    }
    catch {
      return undefined
    }
  }

  function rememberCommandChoice(key: string, value: string) {
    if (!storageKey)
      return
    try {
      localStorage.setItem(`${storageKey}:command-choice:${key}`, value)
    }
    catch {
      // 本地存储不可用时继续执行命令。
    }
  }

  async function refresh() {
    const epoch = accountEpoch
    const revision = sessionRevision
    const response = await terminalRequest()
    const items: TerminalSession[] = await response.json()
    if (epoch !== accountEpoch || revision !== sessionRevision)
      return
    sessions.value = items
    const active = new Set(items.map(item => item.id))
    state.value.open = state.value.open.filter(id => active.has(id))
    for (const id of Object.keys(state.value.layouts)) {
      if (!active.has(id))
        delete state.value.layouts[id]
    }
  }

  function open(session: TerminalSession) {
    const { id } = session
    if (!Object.hasOwn(state.value.layouts, id)) {
      state.value.layouts[id] = {
        box: {
          x: Math.max(0, window.innerWidth - 820),
          y: Math.min(100, Math.max(0, window.innerHeight - 430)),
          width: Math.min(800, window.innerWidth),
          height: Math.min(530, window.innerHeight),
        },
        minimized: false,
      }
    }
    state.value.layouts[id]!.minimized = false
    if (!state.value.open.includes(id))
      state.value.open.push(id)
    else
      focus(id)
  }

  function focus(id: string) {
    const index = state.value.open.indexOf(id)
    if (index >= 0 && index < state.value.open.length - 1) {
      state.value.open = [
        ...state.value.open.filter(openId => openId !== id),
        id,
      ]
    }
  }

  function minimize(id: string) {
    const layout = state.value.layouts[id]
    if (layout && state.value.open.includes(id)) {
      layout.collapsed ??= { x: layout.box.x, y: layout.box.y }
      layout.minimized = true
    }
  }

  function close(id: string) {
    pendingCommands.get(id)?.finish('终端窗口已关闭，命令未发送')
    state.value.open = state.value.open.filter(openId => openId !== id)
  }

  async function create() {
    const epoch = accountEpoch
    const response = await terminalRequest('', { method: 'POST' })
    const session: TerminalSession = await response.json()
    if (epoch !== accountEpoch)
      throw new Error('面板登录已变更')
    sessionRevision++
    sessions.value.push(session)
    open(session)
    return session
  }

  async function runCommand(id: string | undefined, text: string) {
    const epoch = accountEpoch
    const session = id
      ? sessions.value.find(item => item.id === id && item.running)
      : await create()
    if (!session)
      throw new Error('这个终端会话已结束')
    const targetId = session.id
    if (pendingCommands.has(targetId))
      throw new Error('该终端还有待发送的命令')
    open(session)
    await new Promise<void>((resolve, reject) => {
      const timer = setTimeout(finish, 8000, '未等到空闲的 Shell 提示符，命令未发送')
      function finish(error?: string) {
        clearTimeout(timer)
        pendingCommands.delete(targetId)
        if (error)
          reject(new Error(error))
        else
          resolve()
      }
      pendingCommands.set(targetId, { text, finish })
    })
    if (epoch === accountEpoch)
      state.value.lastCommandSession = targetId
  }

  async function rename(id: string, name: string) {
    const response = await terminalRequest(`/${id}`, {
      method: 'PATCH',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ name }),
    })
    const session: TerminalSession = await response.json()
    sessionRevision++
    sessions.value = sessions.value.map(item => item.id === id
      ? session
      : item)
  }

  async function end(id: string) {
    await terminalRequest(`/${id}`, { method: 'DELETE' })
    sessionRevision++
    close(id)
    delete state.value.layouts[id]
    sessions.value = sessions.value.filter(item => item.id !== id)
  }

  async function history(id: string, before?: number, end?: { frame: number, offset: number }): Promise<{ data: string | null, before: number, gaps: boolean, prefix?: string }> {
    const query = new URLSearchParams()
    if (before) {
      query.set('before', String(before))
    }
    else if (end) {
      query.set('endFrame', String(end.frame))
      query.set('endOffset', String(end.offset))
    }
    const response = await terminalRequest(`/${id}/history?${query}`)
    return response.json()
  }

  async function historyFrames(id: string, start: number, count: number): Promise<{
    first: number
    oldest: number
    next: number
    frames: string[]
    gaps: boolean
    prefix?: string
  }> {
    const query = new URLSearchParams({
      startFrame: String(start),
      frames: String(count),
    })
    const response = await terminalRequest(`/${id}/history?${query}`)
    return response.json()
  }

  function reset() {
    for (const command of pendingCommands.values())
      command.finish('面板登录已变更，命令未发送')
    accountEpoch++
    storageKey = undefined
    state.value = emptyWindowState()
    sessions.value = []
  }

  return {
    sessions,
    windows,
    initialize,
    refresh,
    open,
    focus,
    minimize,
    close,
    create,
    pendingCommands,
    lastCommandSession,
    readCommandChoice,
    rememberCommandChoice,
    runCommand,
    rename,
    end,
    history,
    historyFrames,
    reset,
  }
})
