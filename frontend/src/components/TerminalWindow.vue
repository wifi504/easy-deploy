<template>
  <section
    ref="windowFrame"
    class="terminal-floating-window fixed flex min-h-0 flex-col border border-solid border-divider bg-surface shadow-lg"
    :style="{ left: `${position.x}px`, top: `${position.y}px`, width: minimized ? 'max-content' : `${box.width}px`, maxWidth: minimized ? `${Math.min(box.width, 360)}px` : undefined, height: minimized ? undefined : `${box.height}px`, zIndex: layer }"
    :data-terminal-session="session.id"
    role="dialog"
    :aria-label="session.name"
    @pointerdown="terminal.focus(session.id)"
  >
    <header
      class="flex shrink-0 flex-wrap items-center gap-2 px-2 py-1"
      :class="minimized ? 'cursor-move touch-none' : 'border-0 border-b border-solid border-divider'"
      @pointerdown="startTitleDrag"
    >
      <button
        type="button"
        class="flex min-w-0 flex-1 cursor-move touch-none items-center gap-1 border-0 bg-transparent p-1 text-left font-semibold text-inherit"
        :aria-label="`移动 ${session.name}`"
        @keydown="adjust($event, false)"
      >
        <svg aria-hidden="true" class="size-4 shrink-0" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
          <rect x="3" y="4" width="18" height="16" rx="2" />
          <path d="m7 9 3 3-3 3m6 0h4" />
        </svg>
        <span class="min-w-0 truncate">{{ session.name }}</span>
      </button>
      <a-tooltip v-if="minimized" content="打开">
        <a-button class="shrink-0" size="mini" type="secondary" shape="square" aria-label="打开" @click="terminal.open(session)">
          <template #icon>
            <icon-expand />
          </template>
        </a-button>
      </a-tooltip>
      <div v-else class="flex shrink-0 items-center gap-1" role="group" aria-label="终端窗口操作">
        <a-tooltip content="最小化">
          <a-button size="mini" type="secondary" shape="square" aria-label="最小化" @click="terminal.minimize(session.id)">
            <template #icon>
              <icon-minus />
            </template>
          </a-button>
        </a-tooltip>
        <a-tooltip content="关闭窗口">
          <a-button size="mini" type="secondary" shape="square" aria-label="关闭窗口" @click="terminal.close(session.id)">
            <template #icon>
              <icon-close />
            </template>
          </a-button>
        </a-tooltip>
        <div v-if="session.running" class="ml-0.5 border-0 border-l border-solid border-divider pl-1.5">
          <a-tooltip content="结束会话">
            <a-button size="mini" type="secondary" shape="square" status="danger" aria-label="结束会话" @click="emit('end')">
              <template #icon>
                <icon-stop />
              </template>
            </a-button>
          </a-tooltip>
        </div>
      </div>
    </header>
    <a-alert v-if="occupied && !minimized" type="warning">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <span>终端已在另一个页面接入</span>
        <a-button size="mini" type="secondary" @click="connect(true)">
          <template #icon>
            <icon-swap />
          </template>
          接管
        </a-button>
      </div>
    </a-alert>
    <a-alert v-else-if="error && !minimized" type="error">
      {{ error }}
    </a-alert>
    <div v-show="!minimized" class="panel-terminal-scroll flex min-h-0 flex-1 flex-col overflow-hidden bg-[var(--color-bg-2)]" @wheel.capture="loadOnWheel" @pointerup="restoreFocusAfterSelection" @wterm-paste="handleNativePaste">
      <a-alert v-if="historyGap" type="warning">
        部分输出未能写入历史。
      </a-alert>
      <a-alert v-if="lineSend" :type="lineSend.status === 'complete' ? 'success' : 'info'">
        <div class="flex w-full flex-wrap items-center gap-x-3 gap-y-1">
          <span role="status">逐行发送 · {{ lineSendLabels[lineSend.status] }} · {{ lineSend.sent }} / {{ lineSend.lines.length }} 行</span>
          <div class="ml-auto flex flex-wrap items-center justify-end gap-2">
            <label class="flex shrink-0 items-center gap-1 whitespace-nowrap">
              间隔
              <span class="w-20">
                <a-input-number v-model="lineSendInterval" size="mini" :min="0" :max="60000" :step="100" :precision="0" @change="scheduleLineSend" />
              </span>
              毫秒
            </label>
            <div class="flex shrink-0 items-center gap-2">
              <a-button v-if="lineSend.status !== 'complete'" size="mini" type="primary" :disabled="!linkReady" @click="toggleLineSend">
                {{ lineSend.status === 'running' ? '暂停' : lineSend.status === 'paused' ? '继续' : '开始' }}
              </a-button>
              <a-button size="mini" @click="stopLineSend">
                {{ lineSend.status === 'complete' ? '关闭' : '结束' }}
              </a-button>
            </div>
          </div>
        </div>
      </a-alert>
      <a-dropdown v-model:popup-visible="menuVisible" trigger="contextMenu" position="bl" align-point :popup-max-height="288" @select="chooseTerminalAction">
        <div ref="terminalViewport" class="relative min-h-0 flex-1 overflow-hidden" @contextmenu.capture="prepareTerminalMenu">
          <wterm-terminal
            v-if="scrollback && entered && hasExpanded"
            class="panel-terminal"
            :core="scrollback.core"
            :style="[frozenSize ?? { height: viewportHeight }, { '--panel-terminal-bottom-inset': `${terminalBottomInset}px` }]"
            :theme="theme.dark ? undefined : 'light'"
            :scrollback-lines="32768"
            :rendering-paused="minimized"
            auto-resize
            @ready="onTerminalReady"
            @data="sendText"
            @binary="send"
            @resize="resize"
            @error="error = '无法加载终端'"
          />
          <a-scrollbar
            ref="scrollbar"
            outer-class="panel-terminal-scrollbar"
            class="h-full overflow-hidden"
            type="track"
            :outer-style="{ height: frozenSize?.height ?? viewportHeight }"
            disable-horizontal
            @scroll="scrollFromThumb"
          >
            <div :style="{ height: `${scrollHeight}px` }" />
          </a-scrollbar>
        </div>
        <template #content>
          <a-doption v-for="item in terminalActions" :key="item.id" :value="item.id" :disabled="actionDisabled(item.id)">
            <template #icon>
              <component :is="item.icon" />
            </template>
            <span class="grid grid-cols-[8rem_7rem] items-center gap-3 whitespace-nowrap">
              <span>{{ item.label }}</span>
              <kbd v-if="item.shortcut" class="text-right font-mono text-xs leading-none text-[var(--color-text-3)]">{{ item.shortcut }}</kbd>
            </span>
          </a-doption>
        </template>
      </a-dropdown>
    </div>
    <button
      v-if="!minimized"
      type="button"
      class="absolute right-0 bottom-0 z-10 grid size-6 cursor-nwse-resize touch-none place-items-center border-0 bg-transparent p-0 text-[var(--color-text-3)] hover:text-[var(--color-text-1)]"
      aria-label="调整终端窗口大小"
      @pointerdown="startPointer($event, true)"
      @keydown="adjust($event, true)"
    >
      <svg aria-hidden="true" class="size-3.5" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round">
        <path d="M13 4v7a2 2 0 0 1-2 2H4" />
      </svg>
    </button>
    <app-modal
      :visible="pasteVisible"
      title="确认粘贴多行文本"
      :mask-closable="false"
      @cancel="pasteVisible = false"
      @close="finishTerminalPaste"
    >
      <p class="mb-2 mt-0 text-sm text-[var(--color-text-2)]">
        {{ pasteDetails.lines }} 行，{{ pasteDetails.characters }} 个字符。粘贴后可能立即执行命令。
      </p>
      <monaco-editor v-if="pendingPaste" v-model="pasteDraft" language="shell" label="待粘贴命令" />
      <template #footer>
        <app-modal-footer>
          <a-button @click="pasteVisible = false">
            取消
          </a-button>
          <a-button :disabled="!linkReady || !pasteDraft || !!lineSend && lineSend.status !== 'complete'" @click="prepareLineSend">
            逐行发送
          </a-button>
          <a-button type="primary" :disabled="!linkReady || !pasteDraft" @click="confirmTerminalPaste">
            粘贴
          </a-button>
        </app-modal-footer>
      </template>
    </app-modal>
    <teleport to="#app-terminal-layer">
      <div ref="transitionOutline" aria-hidden="true" class="pointer-events-none invisible fixed box-border overflow-hidden border border-solid border-divider bg-surface shadow-lg" :style="{ zIndex: layer }" />
    </teleport>
  </section>
</template>

<script setup lang="ts">
import type { WTerm } from '@wterm/vue'
import type { TerminalSession, WindowLayout } from '@/stores/terminal'
import { Message } from '@arco-design/web-vue'
import { IconArrowLeft, IconArrowRight, IconClose, IconCode, IconCopy, IconEraser, IconExpand, IconMinus, IconPaste, IconStop, IconSwap } from '@arco-design/web-vue/es/icon'
import { Terminal as WtermTerminal } from '@wterm/vue'
import { computed, nextTick, onBeforeUnmount, onMounted, onUnmounted, ref, shallowRef, watch } from 'vue'
import { useTerminalStore } from '@/stores/terminal'
import { useThemeStore } from '@/stores/theme'
import { attachTerminalHighlights } from '@/utils/terminalHighlights'
import { normalizeTerminalReplayChunks, terminalHistoryClear, terminalScreenClears } from '@/utils/terminalReplay'
import { createTerminalScrollback } from '@/utils/terminalScrollback'
import '@wterm/vue/css'

const props = defineProps<{ session: TerminalSession, layout: WindowLayout, minimized: boolean, layer: number, entered: boolean }>()
const emit = defineEmits<{ end: [] }>()
const terminal = useTerminalStore()
const theme = useThemeStore()
const minWindowWidth = 300
const box = props.layout.box
const position = computed(() => props.minimized
  ? props.layout.collapsed ?? box
  : box)
const hasExpanded = ref(!props.minimized)
const error = ref('')
const occupied = ref(false)
const menuVisible = ref(false)
const menuSelection = ref('')
const menuCommand = shallowRef<{
  row: number
  block: NonNullable<ReturnType<Awaited<ReturnType<typeof createTerminalScrollback>>['commandAndOutputAt']>>
  window: DiskHistoryWindow | undefined
  before: number | undefined
  position: HistoryPosition | undefined
}>()
const pasteVisible = ref(false)
const pendingPaste = shallowRef<WebSocket>()
const pasteDraft = ref('')
const lineSendInterval = ref<number | undefined>(500)
const lineSendLabels = {
  ready: '待开始',
  running: '发送中',
  paused: '已暂停',
  complete: '已完成',
}
const lineSend = ref<{ lines: string[], sent: number, status: keyof typeof lineSendLabels }>()
let lineSendTimer: ReturnType<typeof setTimeout> | undefined
const pasteLineBreak = /\r\n|[\r\n\u2028\u2029]/

const terminalActions = [
  {
    id: 'copy',
    label: '复制',
    shortcut: 'Shift+Del',
    icon: IconCopy,
  },
  {
    id: 'copy-command',
    label: '复制命令与输出',
    shortcut: '',
    icon: IconCode,
  },
  {
    id: 'paste',
    label: '粘贴',
    shortcut: 'Shift+Ins',
    icon: IconPaste,
  },
  {
    id: 'paste-selection',
    label: '粘贴选定的文本',
    shortcut: 'Ctrl+Shift+X',
    icon: IconPaste,
  },
  {
    id: 'clear',
    label: '清屏',
    shortcut: 'Ctrl+Shift+L',
    icon: IconEraser,
  },
  {
    id: 'previous',
    label: '转到上一个命令',
    shortcut: 'Ctrl+Shift+←',
    icon: IconArrowLeft,
  },
  {
    id: 'next',
    label: '转到下一个命令',
    shortcut: 'Ctrl+Shift+→',
    icon: IconArrowRight,
  },
] as const
type TerminalAction = typeof terminalActions[number]['id']
const terminalCloseOccupied = 4009
const loadingHistory = ref(false)
const before = ref<number>()
const historyGap = ref(false)
const scrollback = shallowRef<Awaited<ReturnType<typeof createTerminalScrollback>>>()
const windowFrame = ref<HTMLElement>()
const transitionOutline = ref<HTMLElement>()
const frozenSize = ref<{ width: string, height: string }>()
const scrollbar = ref<{ scrollTop: (top: number) => void }>()
const terminalViewport = ref<HTMLElement>()
const viewportHeight = ref<string>()
const terminalVerticalInset = 8
const terminalBottomInset = 1
const scrollHeight = ref(0)
const encoder = new TextEncoder()
const escape = String.fromCharCode(27)
const pasteDetails = computed(() => {
  const text = pasteDraft.value
  const lines = text.split(pasteLineBreak)
  return {
    lines: lines.length,
    characters: [...text].length,
  }
})
let socket: WebSocket | undefined
const linkReady = ref(false)
let tty: WTerm | undefined
let retry: ReturnType<typeof setTimeout> | undefined
let cols = 80
let rows = 24
let dropPointer: (() => void) | undefined
let outlineAnimation: Animation | undefined
let outlinePositionAnimation: Animation | undefined
let contentAnimation: Animation | undefined
let disposed = false
let archiveBytes = 0
const recentHistoryBytes = 2 * 1024 * 1024
const historyWindowFrames = 12
const historyWindowStep = 8
interface DiskHistoryWindow {
  first: number
  last: number
  oldest: number
  recent: number
  frames: Uint8Array[]
  prefix: Uint8Array
}
let historyWindow: DiskHistoryWindow | undefined
let joiningLiveHistory = false
let outputRevision = 0
let navigatingCommands = false
let commandAnchor: { row: number, revision: number, history: number } | undefined
let joinRevision = 0
interface HistoryPosition { frame: number, offset: number }
let outputPosition: HistoryPosition | undefined
let joinPosition: HistoryPosition | undefined
let joinAnchor: ReturnType<Awaited<ReturnType<typeof createTerminalScrollback>>['captureAnchor']>
let resizeObserver: ResizeObserver | undefined
let detachHighlights: (() => void) | undefined
let scrollbarFrame = 0
let mirroredTop: number | undefined
let wheelRemainder = 0
let clearPending = new Uint8Array()
const clearHistorySequence = encoder.encode(terminalHistoryClear)
const clearSequences = [
  ...terminalScreenClears.map(sequence => encoder.encode(sequence)),
  clearHistorySequence,
]

function readPosition(value: unknown): HistoryPosition | undefined {
  if (typeof value !== 'object' || value === null)
    return
  const { frame, offset } = value as HistoryPosition
  if (Number.isSafeInteger(frame) && frame >= 1 && Number.isSafeInteger(offset) && offset >= 0)
    return { frame, offset }
}

function terminalRowHeight(element: HTMLElement) {
  return Number.parseFloat(getComputedStyle(element).getPropertyValue('--term-row-height')) || 17
}

function fitTerminalViewport() {
  if (!terminalViewport.value || !tty || props.minimized || frozenSize.value)
    return
  const available = Math.max(0, terminalViewport.value.clientHeight - 2 * terminalVerticalInset - terminalBottomInset)
  const rowHeight = terminalRowHeight(tty.element)
  viewportHeight.value = `${Math.floor(available / rowHeight) * rowHeight + terminalBottomInset}px`
  syncScrollbar()
}

function setTerminalScroll(element: HTMLElement, top: number) {
  const rowHeight = terminalRowHeight(element)
  const maxRows = Math.round((element.scrollHeight - element.clientHeight) / rowHeight)
  const aligned = Math.min(maxRows, Math.max(0, Math.round(top / rowHeight))) * rowHeight
  element.scrollTop = aligned
  // 浏览器缩放时，原生滚动位置可能被取整到设备像素。
  const rounding = element.scrollTop - aligned
  element.style.setProperty('--panel-terminal-scroll-rounding', Math.abs(rounding) <= 1
    ? `${rounding}px`
    : '0px')
}

function syncScrollbar() {
  cancelAnimationFrame(scrollbarFrame)
  scrollbarFrame = requestAnimationFrame(async () => {
    const element = tty?.element
    if (!element || disposed)
      return
    setTerminalScroll(element, element.scrollTop)
    scrollHeight.value = element.scrollHeight
    await nextTick()
    if (!terminalViewport.value?.querySelector('.arco-scrollbar-thumb-dragging')) {
      mirroredTop = element.scrollTop
      scrollbar.value?.scrollTop(mirroredTop)
    }
  })
}

function scrollFromThumb(event: Event) {
  const viewport = event.target as HTMLElement
  if (tty && !navigatingCommands && Math.abs((mirroredTop ?? -10) - viewport.scrollTop) > 1) {
    commandAnchor = undefined
    setTerminalScroll(tty.element, viewport.scrollTop)
  }
}

function prepareTerminalMenu(event: MouseEvent) {
  menuSelection.value = tty?.getSelectionText() ?? ''
  menuCommand.value = undefined
  const emulator = tty
  const archive = scrollback.value
  if (!emulator || !archive || !(event.target instanceof Element))
    return
  const row = event.target.closest('.term-row')
  const firstScreenRow = emulator.element.querySelector('.term-row:not(.term-scrollback-row)')
  if (!row || !firstScreenRow)
    return
  const offset = Math.round((row.getBoundingClientRect().top - firstScreenRow.getBoundingClientRect().top) / terminalRowHeight(emulator.element))
  const index = archive.core.getScrollbackCount() + offset
  const block = archive.commandAndOutputAt(index)
  if (block && (block.hasCommand || historyWindow || before.value)) {
    menuCommand.value = {
      row: index,
      block,
      window: historyWindow,
      before: before.value,
      position: outputPosition,
    }
  }
}

function actionDisabled(action: TerminalAction) {
  if (action === 'copy')
    return !menuSelection.value
  if (action === 'copy-command')
    return !menuCommand.value
  if (action === 'paste-selection')
    return !linkReady.value || !menuSelection.value
  if (action === 'paste' || action === 'clear')
    return !linkReady.value
  return !tty || !!scrollback.value?.core.usingAltScreen()
}

function requestTerminalPaste(text: string, connection = socket) {
  if (!text || !connection || connection !== socket || !linkReady.value || pasteVisible.value || props.minimized)
    return
  if (!pasteLineBreak.test(text)) {
    pasteTerminalText(text)
    return
  }
  pendingPaste.value = connection
  pasteDraft.value = text
  pasteVisible.value = true
}

function handleNativePaste(event: Event) {
  if (!(event instanceof CustomEvent) || typeof event.detail !== 'string')
    return
  event.preventDefault()
  requestTerminalPaste(event.detail)
}

function confirmTerminalPaste() {
  pasteVisible.value = false
  if (pendingPaste.value === socket && !props.minimized)
    pasteTerminalText(pasteDraft.value)
}

function prepareLineSend() {
  if (pendingPaste.value !== socket || !linkReady.value || !pasteDraft.value || (lineSend.value && lineSend.value.status !== 'complete'))
    return
  const lines = pasteDraft.value.split(pasteLineBreak)
  if (lines.at(-1) === '')
    lines.pop()
  lineSend.value = { lines, sent: 0, status: 'ready' }
  pasteVisible.value = false
}

function toggleLineSend() {
  const job = lineSend.value
  if (!job || !linkReady.value)
    return
  if (job.status === 'running') {
    job.status = 'paused'
    clearTimeout(lineSendTimer)
    return
  }
  job.status = 'running'
  sendNextLine()
}

function scheduleLineSend() {
  clearTimeout(lineSendTimer)
  if (lineSend.value?.status === 'running')
    lineSendTimer = setTimeout(sendNextLine, lineSendInterval.value ?? 500)
}

function sendNextLine() {
  const job = lineSend.value
  if (!job || job.status !== 'running')
    return
  const line = job.lines[job.sent]!
  const bracketed = line && scrollback.value?.core.bracketedPaste()
  const payload = bracketed
    ? `\x1B[200~${line.replaceAll(escape, '')}\x1B[201~\r`
    : `${line}\r`
  if (!sendText(payload)) {
    job.status = 'paused'
    return
  }
  job.sent++
  if (job.sent === job.lines.length)
    job.status = 'complete'
  else
    scheduleLineSend()
}

function stopLineSend() {
  clearTimeout(lineSendTimer)
  lineSend.value = undefined
}

function finishTerminalPaste() {
  if (pasteVisible.value)
    return
  pendingPaste.value = undefined
  pasteDraft.value = ''
  if (!props.minimized)
    tty?.focus()
}

function pasteTerminalText(text: string) {
  if (!linkReady.value || !text)
    return
  tty?.clearSelection()
  if (scrollback.value?.core.bracketedPaste()) {
    sendText(`\x1B[200~${text.replaceAll(escape, '')}\x1B[201~`)
  }
  else {
    sendText(text.replace(/\r\n|\n/g, '\r'))
  }
}

async function moveToTerminalCommand(direction: -1 | 1) {
  const emulator = tty
  const archive = scrollback.value
  if (!emulator || !archive || loadingHistory.value || navigatingCommands)
    return

  const { element } = emulator
  const height = terminalRowHeight(element)
  const history = archive.core.getScrollbackCount()
  const anchor = commandAnchor
  const atBottom = element.scrollHeight - element.clientHeight - element.scrollTop <= 2
  let row = anchor?.history === history && (historyWindow || anchor.revision === outputRevision)
    ? anchor.row
    : direction < 0 && atBottom
      ? history + archive.core.getRows()
      : Math.round(element.scrollTop / height)

  navigatingCommands = true
  try {
    for (;;) {
      if (disposed || tty !== emulator || scrollback.value !== archive)
        return
      const target = archive.findCommandRow(row, direction)
      if (target !== null) {
        setTerminalScroll(element, target * height)
        // 先让 wterm 挂载目标历史行，避免选区触发的同步渲染沿用贴底状态。
        await new Promise<void>(resolve => requestAnimationFrame(() => resolve()))
        if (disposed || tty !== emulator || scrollback.value !== archive)
          return
        const selection = archive.commandSelection(target)
        if (selection)
          emulator.selectRange(selection.start, selection.end)
        setTerminalScroll(element, target * height)
        commandAnchor = {
          row: target,
          revision: outputRevision,
          history: archive.core.getScrollbackCount(),
        }
        syncScrollbar()
        return
      }

      const previousWindow = historyWindow
      if (previousWindow || (direction < 0 && before.value && archiveBytes >= recentHistoryBytes)) {
        if (direction < 0 && previousWindow && previousWindow.first <= previousWindow.oldest)
          return
        const offset = await moveHistoryWindow(direction > 0, 0, true)
        if (offset === undefined || (historyWindow?.first === previousWindow?.first && historyWindow?.last === previousWindow?.last))
          return
        row = direction < 0
          ? offset
          : offset - 1
      }
      else if (direction < 0 && before.value) {
        const previousCursor = before.value
        const inserted = await readHistory(previousCursor, 0, true)
        if (inserted === undefined && before.value === previousCursor)
          return
        row = inserted ?? 0
      }
      else {
        return
      }
    }
  }
  finally {
    navigatingCommands = false
  }
}

const incompleteCommandHistory = '无法读取完整的命令历史'

function decodeHistoryBytes(data: string) {
  return Uint8Array.from(atob(data), char => char.charCodeAt(0))
}

async function readCommandBlock(source: NonNullable<typeof menuCommand.value>) {
  const archive = scrollback.value
  const { window, block, row } = source
  if (block.hasCommand && (!window || block.hasEnd))
    return block.text
  if (!archive)
    throw new Error(incompleteCommandHistory)

  const frames = window
    ? [...window.frames]
    : []
  const anchorFrame = window?.first ?? source.before ?? 0
  let first = anchorFrame
  let oldest = window?.oldest ?? 1
  let end = window
    ? window.last + 1
    : first
  let prefix = window?.prefix ?? new Uint8Array()
  let result = block
  const checkActive = () => {
    if (disposed || archive !== scrollback.value)
      throw new Error(incompleteCommandHistory)
  }

  const readBlock = () => archive.diskCommandBlock(frames, prefix, anchorFrame - first, row)
  const lastFrame = source.position
    ? source.position.frame - Number(source.position.offset === 0)
    : undefined

  async function loadForward() {
    if (lastFrame !== undefined && end > lastFrame)
      return false
    const limit = lastFrame === undefined
      ? 16
      : Math.min(16, lastFrame - end + 1)
    const page = await terminal.historyFrames(props.session.id, end, limit)
    checkActive()
    if (page.gaps || page.first !== end)
      throw new Error(incompleteCommandHistory)
    if (!frames.length)
      prefix = decodeHistoryBytes(page.prefix ?? '')
    frames.push(...page.frames.map(decodeHistoryBytes))
    end += page.frames.length
    if (lastFrame !== undefined && end >= lastFrame) {
      if (source.position?.offset) {
        const tail = await terminal.history(props.session.id, undefined, source.position)
        checkActive()
        if (tail.gaps || !tail.data)
          throw new Error(incompleteCommandHistory)
        if (!frames.length)
          prefix = decodeHistoryBytes(tail.prefix ?? '')
        frames.splice(lastFrame - first, 1, decodeHistoryBytes(tail.data))
        end = lastFrame + 1
      }
      return end <= lastFrame
    }
    if (end < page.next)
      return true
    const tail = await terminal.history(props.session.id)
    checkActive()
    if (tail.gaps)
      throw new Error(incompleteCommandHistory)
    if (tail.data && tail.before === end - 1)
      frames.splice(frames.length - 1, 1, decodeHistoryBytes(tail.data))
    else if (tail.before >= end)
      return true
    else if (tail.data)
      throw new Error(incompleteCommandHistory)
    return false
  }

  let more = true
  if (!window) {
    // 实时缓冲只保留最近一段。重新读取原始帧，避免在磁盘帧切开的半行上拼接文本。
    while (more)
      more = await loadForward()
    result = readBlock()
  }

  while (!result.hasCommand && first > oldest) {
    const start = Math.max(oldest, first - 16)
    const page = await terminal.historyFrames(props.session.id, start, first - start)
    checkActive()
    if (page.gaps || page.first + page.frames.length !== first)
      throw new Error(incompleteCommandHistory)
    first = page.first
    oldest = page.oldest
    prefix = decodeHistoryBytes(page.prefix ?? '')
    frames.unshift(...page.frames.map(decodeHistoryBytes))
    result = readBlock()
  }
  if (!result.hasCommand)
    throw new Error(incompleteCommandHistory)
  while (!result.hasEnd && more) {
    more = await loadForward()
    result = readBlock()
  }
  return result.text
}

async function runTerminalAction(action: TerminalAction) {
  if (actionDisabled(action))
    return
  if (action !== 'copy-command')
    tty?.focus()
  try {
    switch (action) {
      case 'copy':
        await navigator.clipboard.writeText(menuSelection.value)
        break
      case 'copy-command': {
        const source = menuCommand.value
        if (source) {
          if (source.block.hasCommand && (!source.window || source.block.hasEnd)) {
            await navigator.clipboard.writeText(source.block.text)
          }
          else {
            await navigator.clipboard.write([
              new ClipboardItem({
                'text/plain': readCommandBlock(source).then(text => new Blob([text], { type: 'text/plain' })),
              }),
            ])
          }
          Message.success('已复制命令与输出')
        }
        break
      }
      case 'paste': {
        const connection = socket
        const text = await navigator.clipboard.readText()
        if (connection)
          requestTerminalPaste(text, connection)
        break
      }
      case 'paste-selection':
        requestTerminalPaste(menuSelection.value)
        break
      case 'clear':
        sendText('\x0C')
        break
      case 'previous':
      case 'next':
        await moveToTerminalCommand(action === 'previous'
          ? -1
          : 1)
        break
    }
  }
  catch (cause) {
    Message.error(cause instanceof Error && cause.message === incompleteCommandHistory
      ? cause.message
      : '无法访问剪贴板')
  }
}

function chooseTerminalAction(value: unknown) {
  const item = terminalActions.find(action => action.id === value)
  if (item)
    void runTerminalAction(item.id)
}

function restoreFocusAfterSelection(event: PointerEvent) {
  const emulator = tty
  const target = event.target
  if (!emulator || event.pointerType !== 'mouse' || event.button !== 0
    || !(target instanceof Node) || !emulator.element.contains(target)) {
    return
  }
  requestAnimationFrame(() => {
    if (disposed || tty !== emulator || props.minimized || menuVisible.value || pasteVisible.value)
      return
    const { element } = emulator
    const doc = element.ownerDocument
    const selection = doc.getSelection()
    if (!selection || selection.isCollapsed || element.contains(doc.activeElement))
      return
    const { anchorNode, anchorOffset, focusNode, focusOffset } = selection
    if (!anchorNode || !focusNode || !element.contains(anchorNode) || !element.contains(focusNode))
      return
    emulator.focus()
    // 聚焦隐藏输入框后保留原选区，让用户仍可复制或继续输入。
    if (selection.anchorNode !== anchorNode || selection.anchorOffset !== anchorOffset
      || selection.focusNode !== focusNode || selection.focusOffset !== focusOffset) {
      selection.setBaseAndExtent(anchorNode, anchorOffset, focusNode, focusOffset)
    }
  })
}

function handleTerminalKey(event: KeyboardEvent) {
  const emulator = tty
  const target = event.target
  if (!emulator || props.minimized || pasteVisible.value || event.defaultPrevented
    || !(target instanceof Node) || event.isComposing || event.altKey || event.metaKey) {
    return
  }

  const { element } = emulator
  const inputFocused = element.contains(target)
  if (!inputFocused) {
    // 拖选终端文字后，浏览器可能把键盘焦点交回页面。
    if (!event.shiftKey || (target !== document.body && target !== document.documentElement && !menuVisible.value))
      return
    const selection = element.ownerDocument.getSelection()
    if (!selection || selection.isCollapsed || !element.contains(selection.anchorNode) || !element.contains(selection.focusNode))
      return
  }

  if (!event.shiftKey) {
    if (event.ctrlKey && event.code === 'KeyC') {
      emulator.clearSelection()
      if (lineSend.value?.status === 'running')
        toggleLineSend()
    }
    return
  }

  const action = event.ctrlKey
    ? ({
        KeyL: 'clear',
        KeyX: 'paste-selection',
        ArrowLeft: 'previous',
        ArrowRight: 'next',
      } as const)[event.code as 'KeyL' | 'KeyX' | 'ArrowLeft' | 'ArrowRight']
    : ({ Delete: 'copy', Insert: 'paste' } as const)[event.key as 'Delete' | 'Insert']
  if (!action)
    return
  event.preventDefault()
  event.stopPropagation()
  menuSelection.value = emulator.getSelectionText() ?? ''
  menuVisible.value = false
  void runTerminalAction(action)
}

function writeOutput(chunk: Uint8Array) {
  outputRevision++
  const data = new Uint8Array(clearPending.length + chunk.length)
  data.set(clearPending)
  data.set(chunk, clearPending.length)
  let start = 0
  for (let i = 0; i < data.length; i++) {
    if (data[i] !== clearHistorySequence[0])
      continue
    const match = clearSequences.find(sequence =>
      sequence.subarray(0, data.length - i).every((byte, offset) => byte === data[i + offset]),
    )
    if (!match)
      continue
    if (i > start)
      tty?.write(data.subarray(start, i))
    if (data.length - i < match.length) {
      clearPending = data.slice(i)
      return
    }
    // 只把已经使用的行送进历史，屏幕底部的留白不参与滚动。
    const sequence = match !== clearHistorySequence
      ? scrollback.value?.clearScreenSequence()
      : undefined
    if (sequence)
      tty?.write(sequence)
    start = i + match.length
    i = start - 1
  }
  clearPending = new Uint8Array()
  if (start < data.length)
    tty?.write(data.subarray(start))
  syncScrollbar()
  tryFileCommand()
}

function fit() {
  box.width = Math.min(window.innerWidth, Math.max(minWindowWidth, box.width))
  box.height = Math.min(window.innerHeight, Math.max(220, box.height))
  const visibleWidth = props.minimized
    ? windowFrame.value?.offsetWidth ?? box.width
    : box.width
  const visibleHeight = props.minimized
    ? windowFrame.value?.offsetHeight ?? box.height
    : box.height
  const activePosition = position.value
  activePosition.x = Math.max(0, Math.min(activePosition.x, window.innerWidth - visibleWidth))
  activePosition.y = Math.max(0, Math.min(activePosition.y, window.innerHeight - visibleHeight))
}

function adjustBox(initial: typeof box, dx: number, dy: number, resizeBox: boolean) {
  if (resizeBox) {
    box.width = Math.min(window.innerWidth - box.x, initial.width + dx)
    box.height = Math.min(window.innerHeight - box.y, initial.height + dy)
  }
  else {
    cancelWindowTransition()
    position.value.x = initial.x + dx
    position.value.y = initial.y + dy
  }
  fit()
}

function adjust(event: KeyboardEvent, resizeBox: boolean) {
  if (![
    'ArrowLeft',
    'ArrowRight',
    'ArrowUp',
    'ArrowDown',
  ].includes(event.key)) {
    return
  }
  event.preventDefault()
  const dx = event.key === 'ArrowRight'
    ? 20
    : event.key === 'ArrowLeft'
      ? -20
      : 0
  const dy = event.key === 'ArrowDown'
    ? 20
    : event.key === 'ArrowUp'
      ? -20
      : 0
  adjustBox({
    ...box,
    ...position.value,
  }, dx, dy, resizeBox)
}

function startPointer(event: PointerEvent, resizeBox: boolean) {
  if (event.button !== 0)
    return
  dropPointer?.()
  event.preventDefault()
  if (resizeBox && tty) {
    const rect = tty.element.getBoundingClientRect()
    frozenSize.value = { width: `${rect.width}px`, height: `${rect.height}px` }
  }
  const initial = {
    ...box,
    ...position.value,
  }
  const move = (next: PointerEvent) => {
    if (next.pointerId === event.pointerId)
      adjustBox(initial, next.clientX - event.clientX, next.clientY - event.clientY, resizeBox)
  }
  const stop = (next?: PointerEvent | FocusEvent) => {
    if (next instanceof PointerEvent && next.pointerId !== event.pointerId)
      return
    window.removeEventListener('pointermove', move)
    window.removeEventListener('pointerup', stop)
    window.removeEventListener('pointercancel', stop)
    window.removeEventListener('blur', stop)
    frozenSize.value = undefined
    fitTerminalViewport()
    dropPointer = undefined
  }
  window.addEventListener('pointermove', move)
  window.addEventListener('pointerup', stop)
  window.addEventListener('pointercancel', stop)
  window.addEventListener('blur', stop)
  dropPointer = stop
}

function startTitleDrag(event: PointerEvent) {
  const button = (event.target as Element).closest('button')
  if (!button || button.classList.contains('cursor-move'))
    startPointer(event, false)
}

function resize(columns: number, lines: number) {
  if (props.minimized || frozenSize.value)
    return
  cols = Math.max(2, Math.min(1000, columns))
  rows = Math.max(2, Math.min(500, lines))
  if (linkReady.value && socket?.readyState === WebSocket.OPEN)
    socket.send(JSON.stringify({ cols, rows }))
}

function send(data: Uint8Array) {
  if (!linkReady.value || socket?.readyState !== WebSocket.OPEN)
    return false
  if (socket.bufferedAmount + data.byteLength > 1024 * 1024) {
    error.value = '发送缓冲区已满，本次输入未发送'
    return false
  }
  for (let offset = 0; offset < data.byteLength; offset += 32 * 1024)
    socket.send(data.slice(offset, offset + 32 * 1024))
  return true
}

function sendText(data: string) {
  return send(encoder.encode(data))
}

function tryFileCommand() {
  const command = terminal.pendingCommands.get(props.session.id)
  if (!command || props.minimized)
    return
  if (occupied.value) {
    command.finish('终端已被另一个页面接入，命令未发送')
    return
  }
  if (!linkReady.value || !scrollback.value?.atEmptyShellPrompt())
    return
  if (lineSend.value && lineSend.value.status !== 'complete') {
    command.finish('终端有逐行发送任务，命令未发送')
    return
  }
  if (historyWindow) {
    historyWindow = undefined
    scrollback.value.closeHistoryWindow()
  }
  tty?.focus()
  if (tty) {
    setTerminalScroll(tty.element, tty.element.scrollHeight)
    syncScrollbar()
  }
  command.finish(sendText(`${command.text}\r`)
    ? undefined
    : '无法发送终端命令')
}

watch(() => [
  terminal.pendingCommands.get(props.session.id),
  linkReady.value,
  occupied.value,
  props.minimized,
], tryFileCommand, { flush: 'post' })

function connect(takeover = false) {
  stopLineSend()
  clearTimeout(retry)
  occupied.value = false
  error.value = ''
  linkReady.value = false
  before.value = undefined
  archiveBytes = 0
  historyWindow = undefined
  commandAnchor = undefined
  joiningLiveHistory = false
  outputPosition = undefined
  joinPosition = undefined
  joinAnchor = undefined
  clearPending = new Uint8Array()
  scrollback.value?.clear()
  const url = new URL('/api/v1/terminal/socket', window.location.href)
  url.protocol = url.protocol === 'https:'
    ? 'wss:'
    : 'ws:'
  url.searchParams.set('id', props.session.id)
  if (takeover)
    url.searchParams.set('takeover', '1')
  const connection = new WebSocket(url)
  socket = connection
  connection.binaryType = 'arraybuffer'
  let replay: ArrayBuffer | undefined
  let nextPosition: HistoryPosition | undefined
  let handshakeError = ''
  let restoring: Promise<void> | undefined
  async function restore() {
    const cursor = before.value ?? 0
    let chunks = replay
      ? [
          new Uint8Array(replay),
        ]
      : []
    if (replay && cursor > 1) {
      try {
        const start = Math.max(1, cursor - 32)
        const requests = [
          terminal.historyFrames(props.session.id, cursor, 1),
        ]
        for (let frame = start; frame < cursor; frame += 16)
          requests.push(terminal.historyFrames(props.session.id, frame, Math.min(16, cursor - frame)))
        const [current, ...older] = await Promise.all(requests)
        const first = older[0]!
        let next = first.first
        for (const page of older) {
          if (page.first !== next || !Array.isArray(page.frames))
            break
          next += page.frames.length
        }
        if (current?.first === cursor && current.frames?.length === 1 && next === cursor && first.first < cursor) {
          const decode = (value: string) => Uint8Array.from(atob(value), char => char.charCodeAt(0))
          // 去掉重叠帧的样式前缀，把分块处的字节接回原始顺序。
          chunks = [
            decode(first.prefix ?? ''),
            ...older.flatMap(page => page.frames!.map(decode)),
            new Uint8Array(replay).subarray(decode(current.prefix ?? '').length),
          ]
          before.value = first.first > first.oldest
            ? first.first
            : 0
          historyGap.value ||= older.some(page => page.gaps)
        }
      }
      catch {
        // 历史读取失败时仍可连接实时终端，并保留原分页游标。
      }
    }
    if (socket !== connection)
      return
    tty?.fit()
    tty?.write(`${escape}c`)
    for (const chunk of normalizeTerminalReplayChunks(chunks))
      writeOutput(chunk)
    replay = undefined
    linkReady.value = true
    error.value = ''
    resize(cols, rows)
    if (!props.minimized)
      tty?.focus()
  }

  function receive(data: unknown) {
    if (socket !== connection)
      return
    if (typeof data === 'string') {
      try {
        const message = JSON.parse(data)
        if (linkReady.value && message?.type === 'output-position') {
          nextPosition = readPosition(message.end)
          return
        }
        if (message?.type !== 'ready' || !Number.isSafeInteger(message.historyBefore)
          || message.historyBefore < 0 || typeof message.historyGaps !== 'boolean') {
          throw new Error('终端握手消息无效')
        }
        before.value = message.historyBefore
        historyGap.value = message.historyGaps
        outputPosition = readPosition(message.historyEnd)
      }
      catch {
        handshakeError = '终端协议不匹配，请确认后端已更新。'
        connection.close(4002, '终端握手消息无效')
        return
      }
      restoring = restore()
    }
    else if (data instanceof ArrayBuffer) {
      if (!linkReady.value) {
        replay = data
        return
      }
      writeOutput(new Uint8Array(data))
      outputPosition = nextPosition
      nextPosition = undefined
    }
  }
  connection.onmessage = ({ data }) => {
    if (restoring)
      void restoring.then(() => receive(data))
    else
      receive(data)
  }
  connection.onclose = (event) => {
    if (socket !== connection)
      return
    socket = undefined
    linkReady.value = false
    terminal.pendingCommands.get(props.session.id)?.finish('终端连接已断开，命令未发送')
    pasteVisible.value = false
    stopLineSend()
    if (event.code === terminalCloseOccupied || event.reason === '终端已在另一个页面接入') {
      occupied.value = true
      return
    }
    if (handshakeError || event.code === 1000 || event.code === 4002 || event.code === 4004) {
      error.value = handshakeError || event.reason || '终端已断开，当前仅能查看已有输出。'
      void terminal.refresh().catch(() => {})
      return
    }
    error.value = '终端断开，正在重连'
    retry = setTimeout(connect, 2000)
  }
}

async function readHistory(cursor = 0, wheelDelta = 0, commandJump = false) {
  if (loadingHistory.value || !scrollback.value || !tty || archiveBytes >= recentHistoryBytes)
    return
  loadingHistory.value = true
  const emulator = tty
  const element = emulator.element
  const top = element.scrollTop
  try {
    const archive = scrollback.value
    let addedRows: number | undefined
    let pageCursor = cursor
    do {
      let data: Uint8Array
      let earlier: number
      let gaps: boolean
      let prefix: string | undefined
      const batchStart = Math.max(1, pageCursor - 16)
      const batch = joiningLiveHistory && addedRows === undefined && pageCursor > batchStart
        ? await terminal.historyFrames(props.session.id, batchStart, pageCursor - batchStart)
        : undefined
      if (batch && Array.isArray(batch.frames) && batch.frames.length > 0 && batch.frames.length === pageCursor - batch.first) {
        data = Uint8Array.from(batch.frames.map(frame => atob(frame)).join(''), char => char.charCodeAt(0))
        earlier = batch.first > batch.oldest
          ? batch.first
          : 0
        gaps = batch.gaps
        prefix = batch.prefix
      }
      else {
        const page = await terminal.history(props.session.id, pageCursor, joinPosition)
        data = Uint8Array.from(atob(page.data ?? ''), char => char.charCodeAt(0))
        earlier = page.before
        gaps = page.gaps
        prefix = page.prefix
      }
      if (disposed || tty !== emulator)
        return
      const style = Uint8Array.from(atob(prefix ?? ''), char => char.charCodeAt(0))
      addedRows = archive.prepend(data, style, joiningLiveHistory, !!joinPosition || joinRevision === outputRevision, joinAnchor)
      archiveBytes += data.byteLength
      before.value = earlier
      pageCursor = earlier
      historyGap.value ||= gaps
    } while (addedRows === undefined && pageCursor && archiveBytes < recentHistoryBytes)
    if (addedRows === undefined)
      return
    const inserted = addedRows
    if (commandJump)
      return inserted
    requestAnimationFrame(() => {
      if (tty !== emulator || disposed)
        return
      const rowHeight = terminalRowHeight(element)
      setTerminalScroll(element, cursor
        ? Math.max(0, top + inserted * rowHeight - wheelDelta)
        : joiningLiveHistory
          ? Math.max(0, top + inserted * rowHeight - wheelDelta)
          : element.scrollHeight - element.clientHeight - wheelDelta)
      syncScrollbar()
    })
    return inserted
  }
  catch (cause) {
    error.value = cause instanceof Error
      ? cause.message
      : '无法读取输出历史'
  }
  finally {
    loadingHistory.value = false
  }
}

async function moveHistoryWindow(forward: boolean, wheelDelta: number, commandJump = false) {
  const archive = scrollback.value
  const emulator = tty
  const recent = historyWindow?.recent ?? before.value
  if (!archive || !emulator || !recent || loadingHistory.value)
    return
  const current = historyWindow
  const element = emulator.element
  const rowHeight = terminalRowHeight(element)
  if (forward && current && current.last >= recent) {
    historyWindow = undefined
    archive.closeHistoryWindow()
    if (commandJump)
      return 0
    requestAnimationFrame(() => {
      setTerminalScroll(element, wheelDelta)
      syncScrollbar()
    })
    return 0
  }
  const start = forward && current
    ? current.last - (historyWindowFrames - historyWindowStep) + 1
    : Math.max(current?.oldest ?? 1, (current?.first ?? recent) - historyWindowStep)
  const count = Math.min(historyWindowFrames, recent - start + 1)
  loadingHistory.value = true
  try {
    const page = await terminal.historyFrames(props.session.id, start, count)
    if (disposed || tty !== emulator || scrollback.value !== archive)
      return
    if (!Array.isArray(page.frames))
      throw new Error('当前终端进程不支持按帧加载历史')
    if (!page.frames.length)
      return
    const frames = page.frames.map(data => Uint8Array.from(atob(data), char => char.charCodeAt(0)))
    const sharedFrame = forward
      ? commandJump && current
        ? current.last + 1
        : page.first
      : current?.first ?? recent
    const style = Uint8Array.from(atob(page.prefix ?? ''), char => char.charCodeAt(0))
    const offset = archive.showHistoryWindow(frames, Math.max(0, sharedFrame - page.first), style)
    historyWindow = {
      first: page.first,
      last: page.first + frames.length - 1,
      oldest: page.oldest,
      recent,
      frames,
      prefix: style,
    }
    historyGap.value ||= page.gaps
    if (commandJump)
      return offset
    requestAnimationFrame(() => {
      if (disposed || tty !== emulator)
        return
      setTerminalScroll(element, forward
        ? wheelDelta
        : Math.max(0, offset * rowHeight - wheelDelta))
      syncScrollbar()
    })
  }
  catch (cause) {
    error.value = cause instanceof Error
      ? cause.message
      : '无法读取磁盘历史'
  }
  finally {
    loadingHistory.value = false
  }
}

function loadOnWheel(event: WheelEvent) {
  if (event.defaultPrevented || event.ctrlKey || event.shiftKey || event.deltaY === 0
    || Math.abs(event.deltaX) > Math.abs(event.deltaY) || loadingHistory.value
    || navigatingCommands || !tty) {
    return
  }
  if (scrollback.value?.core.usingAltScreen() || scrollback.value?.core.mouseTracking?.())
    return
  event.preventDefault()
  const element = tty.element
  const rowHeight = terminalRowHeight(element)
  const distance = event.deltaY * (event.deltaMode === 1
    ? rowHeight
    : event.deltaMode === 2
      ? element.clientHeight
      : 1)
  if (Math.sign(wheelRemainder) !== Math.sign(distance))
    wheelRemainder = 0
  wheelRemainder += distance
  const steps = Math.trunc(wheelRemainder / rowHeight)
  if (!steps)
    return
  commandAnchor = undefined
  const movement = steps * rowHeight
  wheelRemainder -= movement
  const delta = Math.abs(movement)
  if (historyWindow) {
    const forward = event.deltaY > 0
    const atEdge = forward
      ? element.scrollHeight - element.clientHeight - element.scrollTop <= 2
      : element.scrollTop <= 1 && historyWindow.first > historyWindow.oldest
    if (atEdge) {
      void moveHistoryWindow(forward, delta)
    }
    else {
      setTerminalScroll(element, element.scrollTop + movement)
    }
    return
  }
  if (event.deltaY > 0 || element.scrollTop > 1) {
    setTerminalScroll(element, element.scrollTop + movement)
    return
  }
  const discarded = scrollback.value?.discardedRows() ?? 0
  const rejoin = linkReady.value && discarded > 0 && !joiningLiveHistory
  if (rejoin) {
    // 从最新的磁盘帧向前寻找仍留在实时终端中的连续行。
    scrollback.value?.clear()
    archiveBytes = 0
    joiningLiveHistory = true
    joinRevision = outputRevision
    joinPosition = outputPosition
    joinAnchor = outputPosition
      ? scrollback.value?.captureAnchor()
      : undefined
  }
  else if (!before.value) {
    return
  }
  else if (archiveBytes >= recentHistoryBytes) {
    void moveHistoryWindow(false, delta)
    return
  }
  void readHistory(rejoin ? 0 : before.value, delta)
}

function onTerminalReady(instance: WTerm) {
  tty = instance
  detachHighlights?.()
  if (scrollback.value)
    detachHighlights = attachTerminalHighlights(instance.element, scrollback.value.core)
  tty.element.addEventListener('scroll', syncScrollbar, { passive: true })
  resizeObserver = new ResizeObserver(fitTerminalViewport)
  resizeObserver.observe(tty.element)
  if (terminalViewport.value)
    resizeObserver.observe(terminalViewport.value)
  fitTerminalViewport()
  if (props.session.running)
    connect()
  else
    void readHistory()
}

function cancelWindowTransition() {
  outlineAnimation?.cancel()
  outlinePositionAnimation?.cancel()
  contentAnimation?.cancel()
  transitionOutline.value?.replaceChildren()
}

watch(() => props.minimized, async (minimized, _, onCleanup) => {
  const frame = windowFrame.value
  const outline = transitionOutline.value
  const previous = (outlineAnimation?.playState === 'running'
    ? outline
    : frame)?.getBoundingClientRect()
  cancelWindowTransition()
  const reducedMotion = window.matchMedia('(prefers-reduced-motion: reduce)').matches
  const previousScrollTop = tty?.element.scrollTop ?? 0
  // 最小化时保留展开窗口的画面，恢复时从展开后的画面裁切。
  let snapshot = minimized && !reducedMotion
    ? frame?.cloneNode(true) as HTMLElement | undefined
    : undefined
  if (!minimized)
    hasExpanded.value = true

  let cancelled = false
  onCleanup(() => {
    cancelled = true
  })
  await nextTick()
  if (cancelled || disposed)
    return
  fit()
  await nextTick()
  if (cancelled || disposed || !frame || !outline || !previous || reducedMotion)
    return
  const current = frame.getBoundingClientRect()
  snapshot ??= frame.cloneNode(true) as HTMLElement
  const fullSize = minimized ? previous : current
  snapshot.inert = true
  Object.assign(snapshot.style, {
    position: 'absolute',
    inset: '-1px auto auto -1px',
    width: `${fullSize.width}px`,
    height: `${fullSize.height}px`,
    borderColor: 'transparent',
    boxShadow: 'none',
  })
  outline.style.left = `${current.left}px`
  outline.style.top = `${current.top}px`
  outline.style.minWidth = `${Math.min(previous.width, current.width)}px`
  outline.style.minHeight = `${Math.min(previous.height, current.height)}px`
  outline.replaceChildren(snapshot)
  const snapshotTerminal = snapshot.querySelector<HTMLElement>('.panel-terminal')
  if (snapshotTerminal) {
    snapshotTerminal.scrollTop = minimized
      ? previousScrollTop
      : tty?.element.scrollTop ?? 0
  }

  // 只改变裁切区域的尺寸，终端始终按目标尺寸测量字符网格。
  const bounds = (rect: DOMRect) => ({
    width: `${rect.width}px`,
    height: `${rect.height}px`,
    visibility: 'visible',
  })
  const duration = 500
  const easing = 'cubic-bezier(0.3, 1.3, 0.3, 1)'
  outlineAnimation = outline.animate([
    {
      ...bounds(previous),
      easing: 'cubic-bezier(0.4, 0.8, 0.74, 1)',
    },
    {
      ...bounds(current),
      offset: 0.55,
    },
    bounds(current),
  ], duration)
  const dx = previous.left - current.left
  const dy = previous.top - current.top
  outlinePositionAnimation = outline.animate(dx || dy
    ? [
        { translate: `${dx}px ${dy}px` },
        { translate: '0 0' },
      ]
    : [
        { translate: '0 0', offset: 0.55 },
        { translate: `0 ${minimized
          ? -5
          : 5}px`, offset: 0.76 },
        { translate: '0 0' },
      ], {
    duration,
    easing: dx || dy
      ? easing
      : 'ease-in-out',
  })
  outlineAnimation.onfinish = () => {
    outline.replaceChildren()
  }
  contentAnimation = frame.animate([
    { visibility: 'hidden' },
    { visibility: 'hidden' },
  ], duration)
})
onMounted(async () => {
  fit()
  window.addEventListener('resize', fit)
  window.addEventListener('pointerup', syncScrollbar)
  window.addEventListener('keydown', handleTerminalKey, true)
  try {
    const core = await createTerminalScrollback()
    if (!disposed) {
      scrollback.value = core
    }
    else {
      core.dispose()
    }
  }
  catch {
    error.value = '无法加载终端核心'
  }
})
onBeforeUnmount(() => {
  disposed = true
  stopLineSend()
  cancelWindowTransition()
  dropPointer?.()
  window.removeEventListener('resize', fit)
  window.removeEventListener('pointerup', syncScrollbar)
  window.removeEventListener('keydown', handleTerminalKey, true)
  clearTimeout(retry)
  cancelAnimationFrame(scrollbarFrame)
  resizeObserver?.disconnect()
  detachHighlights?.()
  tty?.element.removeEventListener('scroll', syncScrollbar)
  const connection = socket
  socket = undefined
  connection?.close()
})
onUnmounted(() => scrollback.value?.dispose())
</script>
