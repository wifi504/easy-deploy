/* eslint-disable no-control-regex -- 终端回放需要匹配原始控制字符。 */
const escape = String.fromCharCode(27)
export const terminalScreenClears = ['[2J', '[J', '[0J'].map(erase => `${escape}[H${escape}${erase}`)
export const terminalHistoryClear = `${escape}[3J`

// Bash 的 Readline 在提交折行的粘贴内容时，可能用光标上移重画提示符的后半段。
// 回放宽度和录制宽度不同时，使用回显里最后确认的命令，避免把重画写到上一条输出上。
export function normalizeTerminalReplay(text: string) {
  const readlineInput = /\x1B\[\?2004h([^\n]*)\r\n(?=\x1B\[\?2004l)/g
  return text.replace(readlineInput, (original, input: string) => {
    const prompt = /^(?:\x1B\]0;[^\x07\x1B]*\x07)?([^\s@#$>]+@[^\s#$>]+[$#] )/.exec(input)
    const redraw = input.lastIndexOf('\x1B[A')
    if (!prompt || redraw < prompt[0].length)
      return original
    const editing = input.slice(prompt[0].length, redraw)
    if (!editing.includes('\r') || !editing.includes('\x1B[7m') || !editing.includes('\x1B[27m'))
      return original
    const suffix = prompt[1]!.slice(prompt[1]!.indexOf('@') + 1)
    const final = input.slice(redraw + '\x1B[A'.length)
    if (!final.startsWith(suffix))
      return original
    const command = final.slice(suffix.length)
    if (!command.trim() || /[\x00-\x1F\x7F]/.test(command))
      return original
    return `\x1B[?2004h${prompt[0]}${command}\r\n`
  })
}

export function normalizeTerminalReplayChunks(chunks: Uint8Array[]) {
  const decoder = new TextDecoder('utf-8', { fatal: true })
  let original: string
  try {
    original = chunks.map(chunk => decoder.decode(chunk, { stream: true })).join('') + decoder.decode()
  }
  catch {
    return chunks
  }
  const restored = normalizeTerminalReplay(original)
  if (restored === original)
    return chunks
  const encoded = new TextEncoder().encode(restored)
  return [encoded]
}
