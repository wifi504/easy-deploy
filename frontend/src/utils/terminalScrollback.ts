import type { CellData, TerminalCore, TerminalRowMetadata } from '@wterm/vue'
import { GhosttyCore } from '@wterm/ghostty'
import ghosttyWasm from '@wterm/ghostty/ghostty-vt.wasm?url'
import { normalizeTerminalReplay } from './terminalReplay'
import { terminalSgrWriter } from './terminalSgr'
import { terminalCommand } from './terminalSyntax'

interface HistoryRow {
  cells: CellData[]
  metadata: TerminalRowMetadata
}

interface TerminalHistoryAnchor {
  count: number
  discarded: number
  screenRows: number
  start: string[]
  end: string[]
}

const archiveRows = 24
const archiveScrollback = 8192
const archiveWriteChunk = 1024
const archiveOverlapRows = 4096
const blankCell: CellData = {
  char: 32,
  fg: 256,
  bg: 256,
  flags: 0,
  width: 1,
}

export async function createTerminalScrollback() {
  const [live, archive] = await Promise.all([
    GhosttyCore.load({ wasmPath: ghosttyWasm }),
    GhosttyCore.load({ wasmPath: ghosttyWasm, imageStorageLimit: 0 }),
  ])
  const liveSgr = terminalSgrWriter(live)
  const archiveSgr = terminalSgrWriter(archive)
  const pages: Uint8Array[] = []
  let history: HistoryRow[] = []
  let update: (() => void) | null = null
  let logicalLines: CellData[][] = []
  let overlap: HistoryRow[] = []
  let joinedAt = 0
  let historyWindow: HistoryRow[] | undefined
  let windowLines: CellData[][] | undefined
  let redrawWindow = false

  function captureLine(size: number, getCell: (col: number) => CellData, keepPadding = false) {
    const cells: CellData[] = []
    for (let col = 0; col < size; col++) {
      const cell = getCell(col)
      if (cell.width !== 0 && !cell.spacerHead)
        cells.push(cell)
    }
    if (keepPadding)
      return cells
    while (cells.length) {
      const last = cells[cells.length - 1]!
      if ((last.char !== 0 && last.char !== 32) || last.bg !== 256 || last.bgRgb !== undefined || last.flags !== 0)
        break
      cells.pop()
    }
    return cells
  }

  function textKey(cells: CellData[]) {
    return cells.map(cell => cell.chars ?? String.fromCodePoint(cell.char || 32)).join('')
  }

  function captureAnchor(): TerminalHistoryAnchor | undefined {
    const count = live.getScrollbackCount()
    if (count < 8)
      return undefined
    const liveKeys = (start: number) => Array.from({ length: 8 }, (_, index) => {
      const offset = count - 1 - start - index
      return textKey(captureLine(live.getScrollbackLineLen(offset), col => live.getScrollbackCell(offset, col)))
    })
    const cursor = live.getCursor()
    return {
      count,
      discarded: live.getScrollbackDiscardedCount(),
      screenRows: cursor.row + Number(cursor.col !== 0),
      start: liveKeys(0),
      end: liveKeys(count - 8),
    }
  }

  function liveBoundary(lines: CellData[][], unchanged: boolean, anchor: TerminalHistoryAnchor) {
    const text = lines.map(textKey)
    const matches = (start: number, expected: string[]) =>
      start >= 0 && expected.every((key, index) => key === text[start + index])
    if (unchanged) {
      // 从同一个输出位置向前计数，并复核实时缓冲的两端。
      const start = text.length - anchor.count - anchor.screenRows
      if (matches(start, anchor.start) && matches(start + anchor.count - 8, anchor.end))
        return start
    }
    let match = -1
    for (let index = 0; index <= text.length - anchor.start.length; index++) {
      if (!matches(index, anchor.start))
        continue
      if (match !== -1)
        return -1
      match = index
    }
    return match
  }

  function reflow(lines: CellData[][]) {
    const width = live.getCols()
    const result: HistoryRow[] = []
    for (const line of lines) {
      let cells: CellData[] = []
      let continuesPrevious = false
      for (const cell of line) {
        const columns = cell.width === 2
          ? 2
          : 1
        if (cells.length && cells.length + columns > width) {
          result.push({
            cells,
            metadata: { continuesPrevious, wrapsToNext: true },
          })
          cells = []
          continuesPrevious = true
        }
        cells.push(cell)
        if (columns === 2) {
          cells.push({
            ...cell,
            char: 0,
            chars: undefined,
            width: 0,
          })
        }
      }
      result.push({
        cells,
        metadata: { continuesPrevious, wrapsToNext: false },
      })
    }
    return result
  }

  function archiveRow(offset: number) {
    if (historyWindow)
      return historyWindow[windowScrollback() - 1 - offset]
    const archiveOffset = offset - live.getScrollbackCount()
    if (archiveOffset < 0)
      return undefined
    const retained = retainedOverlap()
    if (archiveOffset < retained)
      return overlap[retained - 1 - archiveOffset]
    return history[history.length - 1 - (archiveOffset - retained)]
  }

  function retainedOverlap() {
    return Math.min(overlap.length, Math.max(0, live.getScrollbackDiscardedCount() - joinedAt))
  }

  function windowScrollback() {
    return Math.max(0, (historyWindow?.length ?? 0) - live.getRows())
  }

  let core: TerminalCore

  function rowMetadata(row: number) {
    const offset = core.getScrollbackCount() - row - 1
    return offset >= 0
      ? core.getScrollbackRowMetadata?.(offset)
      : core.getRowMetadata?.(-offset - 1)
  }

  function rowCells(row: number, maxColumns = core.getCols()) {
    const offset = core.getScrollbackCount() - row - 1
    const size = offset >= 0
      ? core.getScrollbackLineLen(offset)
      : core.getCols()
    const cells: { col: number, text: string }[] = []
    for (let col = 0; col < Math.min(size, maxColumns); col++) {
      const cell = offset >= 0
        ? core.getScrollbackCell(offset, col)
        : core.getCell(-offset - 1, col)
      if (cell.width !== 0 && !cell.spacerHead)
        cells.push({ col, text: cell.chars ?? String.fromCodePoint(cell.char || 32) })
    }
    return cells
  }

  function rowText(row: number, maxColumns: number) {
    return rowCells(row, maxColumns).map(cell => cell.text).join('')
  }

  function findCommandRow(row: number, direction: -1 | 1) {
    const total = core.getScrollbackCount() + core.getRows()
    for (let index = row + direction; index >= 0 && index < total; index += direction) {
      if (!rowMetadata(index)?.continuesPrevious && terminalCommand(rowText(index, 256)))
        return index
    }
    return null
  }

  function commandSelection(row: number) {
    const limit = Math.min(core.getScrollbackCount() + core.getRows(), row + 1000)
    const cells = rowCells(row).map(cell => ({ ...cell, row }))
    for (let index = row + 1; index < limit && rowMetadata(index)?.continuesPrevious; index++)
      cells.push(...rowCells(index).map(cell => ({ ...cell, row: index })))
    const text = cells.map(cell => cell.text).join('')
    const command = terminalCommand(text)
    if (!command)
      return undefined
    const firstOffset = text.lastIndexOf(command)
    const lastOffset = firstOffset + command.length - 1
    let offset = 0
    let start: { row: number, col: number } | undefined
    for (const cell of cells) {
      offset += cell.text.length
      if (offset > firstOffset && !start)
        start = { row: cell.row, col: cell.col }
      if (start && offset > lastOffset) {
        return {
          command,
          start,
          end: { row: cell.row, col: cell.col },
        }
      }
    }
  }

  function commandBlock(
    row: number,
    total: number,
    read: (index: number) => string,
    metadata: typeof rowMetadata,
  ) {
    let start = Math.min(row, total - 1)
    while (start >= 0 && (metadata(start)?.continuesPrevious || !terminalCommand(read(start))))
      start--

    const lines: string[] = []
    let line = ''
    let end = Math.max(0, start)
    for (; end < total; end++) {
      const info = metadata(end)
      const text = read(end)
      if (end > start && end > row && !info?.continuesPrevious && terminalCommand(text) !== undefined)
        break
      line += text
      if (!info?.wrapsToNext) {
        lines.push(line.trimEnd())
        line = ''
      }
    }
    if (line)
      lines.push(line.trimEnd())
    return {
      text: lines.join('\n').trimEnd(),
      hasCommand: start >= 0,
      hasEnd: end < total,
    }
  }

  function commandAndOutputAt(row: number) {
    const total = historyWindow?.length ?? core.getScrollbackCount() + core.getRows()
    if (core.usingAltScreen() || row < 0 || row >= total)
      return
    return commandBlock(row, total, index => rowText(index, core.getCols()), rowMetadata)
  }

  function diskCommandBlock(frames: Uint8Array[], prefix: Uint8Array, anchorFrame: number, anchorRow: number) {
    const decoded = reflow(logicalRows(decodeRows(frames, prefix)))
    // 使用与历史视口相同的重排规则定位原先右键点中的行。
    const preceding = anchorFrame > 0
      ? reflow(logicalRows(decodeRows(frames.slice(0, anchorFrame), prefix))).length
      : 0
    return commandBlock(
      preceding + anchorRow,
      decoded.length,
      index => textKey(decoded[index]!.cells.filter(cell => cell.width !== 0 && !cell.spacerHead)),
      index => decoded[index]?.metadata,
    )
  }

  const overrides = {
    writeRaw: liveSgr.writeRaw,
    writeString: liveSgr.writeString,
    setThemeColors(...args: Parameters<GhosttyCore['setThemeColors']>) {
      live.setThemeColors(...args)
      archive.setThemeColors(...args)
    },
    resize(cols: number, rows: number) {
      const width = live.getCols()
      live.resize(cols, rows)
      if (live.getCols() !== width) {
        history = reflow(logicalLines)
        if (windowLines)
          historyWindow = reflow(windowLines)
      }
    },
    getScrollbackCount: () => historyWindow
      ? windowScrollback()
      : live.getScrollbackCount() + history.length + retainedOverlap(),
    getScrollbackDiscardedCount: () => historyWindow
      ? 0
      : live.getScrollbackDiscardedCount() - retainedOverlap(),
    getCell: (row: number, col: number) => historyWindow
      ? historyWindow[windowScrollback() + row]?.cells[col] ?? blankCell
      : live.getCell(row, col),
    getCursor: () => historyWindow
      ? { row: 0, col: 0, visible: false }
      : live.getCursor(),
    getRowMetadata: (row: number) => historyWindow
      ? historyWindow[windowScrollback() + row]?.metadata ?? null
      : live.getRowMetadata(row),
    isDirtyRow: (row: number) => redrawWindow || (!historyWindow && live.isDirtyRow(row)),
    clearDirty() {
      redrawWindow = false
      live.clearDirty()
    },
    usingAltScreen: () => !historyWindow && live.usingAltScreen(),
    mouseTracking: () => historyWindow
      ? 0
      : live.mouseTracking(),
    getScrollbackLineLen: (offset: number) => archiveRow(offset)?.cells.length ?? live.getScrollbackLineLen(offset),
    getScrollbackCell(offset: number, col: number) {
      const row = archiveRow(offset)
      if (row)
        return row.cells[col] ?? blankCell
      return live.getScrollbackCell(offset, col)
    },
    getScrollbackRowMetadata: (offset: number) => archiveRow(offset)?.metadata ?? live.getScrollbackRowMetadata(offset),
    setUpdateListener(listener: (() => void) | null) {
      update = listener
    },
  }
  core = new Proxy(live as TerminalCore, {
    get(target, key, receiver) {
      if (Object.hasOwn(overrides, key))
        return Reflect.get(overrides, key)
      const value = Reflect.get(target, key, receiver)
      return typeof value === 'function'
        ? value.bind(target)
        : value
    },
  })

  function decodeRows(chunks: Uint8Array[], prefix: Uint8Array) {
    // 光标定位和行编辑序列使用当前 PTY 的列宽解释。
    archive.init(live.getCols(), live.getRows() || archiveRows)
    archive.setScrollbackLines(archiveScrollback)
    archiveSgr.reset()
    if (prefix.length)
      archiveSgr.writeRaw(prefix)
    // 磁盘数据在独立解析器内转换为单元格，其应答不会写回 PTY。
    const decoder = new TextDecoder()
    const source = normalizeTerminalReplay(chunks.map(chunk => decoder.decode(chunk, { stream: true })).join('') + decoder.decode())
    const escape = String.fromCharCode(27)
    const clearHistory = `${escape}[3J`
    const parsed: CellData[][] = []
    const wraps: boolean[] = []
    // 分批取出已经离开屏幕的行，避免解析到较新的分页时覆盖较早的行。
    let nextRow = 0
    const encoder = new TextEncoder()
    function write(text: string) {
      const input = encoder.encode(text)
      for (let start = 0; start < input.length; start += archiveWriteChunk) {
        archiveSgr.writeRaw(input.subarray(start, start + archiveWriteChunk))
        const discarded = archive.getScrollbackDiscardedCount()
        const end = discarded + archive.getScrollbackCount()
        if (end < nextRow)
          nextRow = discarded
        for (let index = Math.max(nextRow, discarded); index < end; index++) {
          const offset = end - index - 1
          parsed.push(captureLine(archive.getScrollbackLineLen(offset), col => archive.getScrollbackCell(offset, col), archive.getScrollbackRowMetadata(offset)?.wrapsToNext))
          wraps.push(!!archive.getScrollbackRowMetadata(offset)?.continuesPrevious)
        }
        nextRow = end
      }
    }
    const clearPattern = `${escape}\\[H${escape}\\[2J`
    const historyPattern = `${escape}\\[3J`
    const clear = new RegExp(`${clearPattern}(?:${historyPattern})?|${historyPattern}(?:${clearPattern})?`, 'g')
    let start = 0
    for (const match of source.matchAll(clear)) {
      write(source.slice(start, match.index))
      if (match[0] !== clearHistory && archive.getCursor().col > 0)
        write('\r\n')
      start = match.index + match[0].length
    }
    write(source.slice(start))
    const cursor = archive.getCursor()
    const lastRow = cursor.col === 0
      ? cursor.row - 1
      : cursor.row
    for (let row = 0; row <= lastRow; row++) {
      wraps.push(!!archive.getRowMetadata(row)?.continuesPrevious)
      parsed.push(captureLine(row === cursor.row
        ? cursor.col
        : archive.getCols(), col => archive.getCell(row, col), archive.getRowMetadata(row)?.wrapsToNext))
    }
    return { parsed, wraps }
  }

  function logicalRows({ parsed, wraps }: ReturnType<typeof decodeRows>, end = parsed.length) {
    const lines: CellData[][] = []
    for (let index = 0; index < end; index++) {
      const row = parsed[index]!
      if (wraps[index] && lines.length)
        lines[lines.length - 1]!.push(...row)
      else
        lines.push([...row])
    }
    return lines
  }

  function prepend(page: Uint8Array, prefix: Uint8Array, joinLive = false, unchanged = false, snapshot?: TerminalHistoryAnchor) {
    if (!page.length)
      return 0
    const previous = history.length + retainedOverlap()
    pages.unshift(page)
    const decoded = decodeRows(pages, prefix)
    const { parsed } = decoded
    const anchor = joinLive
      ? snapshot ?? captureAnchor()
      : undefined
    const boundary = anchor
      ? liveBoundary(parsed, unchanged, anchor)
      : parsed.length
    if (boundary < 0 || (joinLive && !anchor))
      return undefined
    logicalLines = logicalRows(decoded, boundary)
    // 重叠区仍显示实时单元格，只有实时缓冲淘汰该行时才使用磁盘副本。
    overlap = joinLive
      ? parsed.slice(boundary, boundary + archiveOverlapRows).map(cells => ({
          cells: cells.flatMap(cell => cell.width === 2
            ? [
                cell,
                {
                  ...cell,
                  char: 0,
                  chars: undefined,
                  width: 0,
                },
              ]
            : [cell]),
          metadata: { continuesPrevious: false, wrapsToNext: false },
        }))
      : []
    joinedAt = anchor?.discarded ?? live.getScrollbackDiscardedCount()
    history = reflow(logicalLines)
    update?.()
    return history.length - previous
  }

  function showHistoryWindow(frames: Uint8Array[], frameOffset: number, prefix: Uint8Array) {
    windowLines = logicalRows(decodeRows(frames, prefix))
    historyWindow = reflow(windowLines)
    redrawWindow = true
    const offset = frameOffset > 0
      ? reflow(logicalRows(decodeRows(frames.slice(0, frameOffset), prefix))).length
      : 0
    update?.()
    return offset
  }

  function closeHistoryWindow() {
    redrawWindow ||= !!historyWindow
    windowLines = undefined
    historyWindow = undefined
    update?.()
  }

  function clear() {
    pages.length = 0
    logicalLines = []
    history = []
    overlap = []
    closeHistoryWindow()
  }

  return {
    core,
    commandAndOutputAt,
    diskCommandBlock,
    commandSelection,
    findCommandRow,
    atEmptyShellPrompt() {
      const { row, col, visible } = live.getCursor()
      if (!visible || live.usingAltScreen() || live.mouseTracking() || live.getRowMetadata(row)?.continuesPrevious)
        return false
      const text = textKey(captureLine(live.getCols(), index => live.getCell(row, index)))
      return col > 0 && terminalCommand(text) === ''
    },
    dispose() {
      live.dispose()
      archive.dispose()
    },
    clearScreenSequence() {
      const { row, col } = live.getCursor()
      let hasText = col > 0
      for (let index = 0; !hasText && index < live.getCols(); index++)
        hasText = live.getCell(row, index).char > 32
      const usedRows = row + Number(hasText)
      const escape = String.fromCharCode(27)
      const scroll = usedRows > 0
        ? `${escape}[${usedRows}S`
        : ''
      return `${scroll}${escape}[H${escape}[2J`
    },
    discardedRows: () => live.getScrollbackDiscardedCount(),
    captureAnchor,
    prepend,
    showHistoryWindow,
    closeHistoryWindow,
    clear,
  }
}
