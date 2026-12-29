import type { TerminalCore } from '@wterm/vue'

const encoder = new TextEncoder()
const escape = String.fromCharCode(27)

// wterm 的单元格 ABI 尚未导出上划线，使用保留的下划线色值传递该标记。
const overlineOn = '58:2::1:2:3'
const overlineOff = '59'
const esc = 0x1B

export function terminalSgrWriter(core: Pick<TerminalCore, 'writeRaw'>) {
  let state: 'text' | 'escape' | 'csi' | 'string' | 'string-end' = 'text'
  let parameters: number[] = []
  let osc = false
  let overline = false
  let underlineColor = overlineOff

  function resetStyle() {
    overline = false
    underlineColor = overlineOff
  }

  function sgr(parameters: number[]) {
    const parts = String.fromCharCode(...parameters).split(';')
    const output: string[] = []
    for (let index = 0; index < parts.length; index++) {
      let part = parts[index]!
      const code = Number(part.split(':', 1)[0])
      if ((code === 38 || code === 48 || code === 58) && !part.includes(':')) {
        const mode = parts[index + 1]
        const size = mode === '2'
          ? 4
          : mode === '5'
            ? 2
            : 0
        part = parts.slice(index, index + size + 1).join(';')
        index += size
      }
      switch (code) {
        case 0:
          resetStyle()
          output.push(part)
          break
        case 53:
          overline = true
          output.push(overlineOn)
          break
        case 55:
          if (overline)
            output.push(underlineColor)
          overline = false
          break
        case 58:
        case 59:
          underlineColor = part
          if (!overline)
            output.push(part)
          break
        default:
          output.push(part)
      }
    }
    return output.length
      ? encoder.encode(`${escape}[${output.join(';')}m`)
      : new Uint8Array()
  }

  function writeRaw(data: Uint8Array, afterChunk?: () => void) {
    let start = 0
    function forward(end: number) {
      if (end > start)
        core.writeRaw(data.subarray(start, end), afterChunk)
      start = end
    }
    for (let index = 0; index < data.length; index++) {
      const byte = data[index]!
      switch (state) {
        case 'text':
          if (byte === esc) {
            forward(index)
            start = index + 1
            state = 'escape'
          }
          break
        case 'escape':
          if (byte === 0x5B) {
            parameters = []
            state = 'csi'
            start = index + 1
          }
          else {
            core.writeRaw(Uint8Array.of(esc), afterChunk)
            if (byte === 0x63)
              resetStyle()
            osc = byte === 0x5D
            state = [0x5D, 0x50, 0x5E, 0x5F, 0x58].includes(byte)
              ? 'string'
              : 'text'
          }
          break
        case 'csi':
          start = index + 1
          if (((byte >= 0x30 && byte <= 0x39) || byte === 0x3A || byte === 0x3B) && parameters.length < 128) {
            parameters.push(byte)
          }
          else {
            const payload = byte === 0x6D
              ? sgr(parameters)
              : Uint8Array.of(esc, 0x5B, ...parameters, byte)
            core.writeRaw(payload, afterChunk)
            state = 'text'
          }
          break
        case 'string':
          if (byte === esc)
            state = 'string-end'
          else if (osc && byte === 7)
            state = 'text'
          break
        case 'string-end':
          state = byte === 0x5C
            ? 'text'
            : 'string'
          break
      }
    }
    forward(data.length)
  }

  return {
    reset() {
      parameters = []
      state = 'text'
      resetStyle()
    },
    writeRaw,
    writeString: (data: string, afterChunk?: () => void) => writeRaw(encoder.encode(data), afterChunk),
  }
}
