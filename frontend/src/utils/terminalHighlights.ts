import type { TerminalCore } from '@wterm/vue'
import type { TerminalHighlightKind } from './terminalSyntax'
import { classifyTerminalLine, terminalHighlightKinds } from './terminalSyntax'

export function attachTerminalHighlights(element: HTMLElement, core: TerminalCore) {
  if (!CSS.highlights || typeof Highlight === 'undefined')
    return

  const entries = terminalHighlightKinds.map(kind => [kind, `panel-terminal-${kind}`] as const)
  const ranges = new Map<TerminalHighlightKind, Range[]>()
  let frame = 0

  function clear() {
    for (const [kind, name] of entries) {
      const highlight = CSS.highlights.get(name)
      for (const range of ranges.get(kind) ?? [])
        highlight?.delete(range)
    }
    ranges.clear()
  }

  function paint() {
    clear()
    const rows = Array.from(element.querySelectorAll<HTMLElement>('.term-row'))
    const screenTop = rows.find(row => !row.classList.contains('term-scrollback-row'))?.getBoundingClientRect().top
    const rowHeight = Number.parseFloat(getComputedStyle(element).getPropertyValue('--term-row-height'))
    const segments: { node: Text, start: number, end: number, explicitStyle: boolean }[] = []
    let line = ''
    let previousRow: number | undefined
    let previousWrap = false

    function paintLine() {
      for (const token of classifyTerminalLine(line)) {
        for (const segment of segments) {
          const start = Math.max(token.start, segment.start)
          const end = Math.min(token.end, segment.end)
          const kind = segment.explicitStyle
            ? (token.kind === 'address'
                ? 'address-decoration'
                : undefined)
            : token.kind
          if (!kind || start >= end)
            continue
          const range = element.ownerDocument.createRange()
          range.setStart(segment.node, start - segment.start)
          range.setEnd(segment.node, end - segment.start)
          const list = ranges.get(kind) ?? []
          list.push(range)
          ranges.set(kind, list)
        }
      }
    }
    for (const row of rows) {
      const index = screenTop !== undefined && rowHeight > 0
        ? Math.round((row.getBoundingClientRect().top - screenTop) / rowHeight)
        : undefined
      const metadata = index === undefined
        ? undefined
        : index < 0
          ? core.getScrollbackRowMetadata?.(-index - 1)
          : core.getRowMetadata?.(index)
      if (!metadata?.continuesPrevious || !previousWrap || index !== (previousRow ?? Infinity) + 1) {
        paintLine()
        line = ''
        segments.length = 0
      }
      previousRow = index
      previousWrap = metadata?.wrapsToNext ?? false
      const walker = element.ownerDocument.createTreeWalker(row, NodeFilter.SHOW_TEXT)
      for (let node = walker.nextNode(); node instanceof Text; node = walker.nextNode()) {
        const parent = node.parentElement
        if (parent?.closest('.term-cursor'))
          continue
        const start = line.length
        line += node.data
        if (parent?.closest('a'))
          continue
        const explicitStyle = !!parent?.closest('[style*="color:"], [style*="background:"], [style*="font-style:italic"]')
        segments.push({
          node,
          start,
          end: line.length,
          explicitStyle,
        })
      }
    }
    paintLine()
    for (const [kind, name] of entries) {
      let highlight = CSS.highlights.get(name)
      if (!highlight) {
        highlight = new Highlight()
        CSS.highlights.set(name, highlight)
      }
      for (const range of ranges.get(kind) ?? [])
        highlight.add(range)
    }
  }

  // 只装饰 wterm 当前挂载的文本，不改动终端数据或选区。
  const observer = new MutationObserver(() => {
    cancelAnimationFrame(frame)
    frame = requestAnimationFrame(paint)
  })
  observer.observe(element, { childList: true, characterData: true, subtree: true })
  frame = requestAnimationFrame(paint)
  return () => {
    observer.disconnect()
    cancelAnimationFrame(frame)
    clear()
  }
}
