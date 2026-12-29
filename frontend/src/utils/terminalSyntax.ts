export const terminalHighlightKinds = [
  'address',
  'address-decoration',
  'network',
  'command',
  'url',
  'time',
  'number',
  'notice',
  'error',
  'warning',
  'info',
  'success',
  'option',
  'operator',
  'string',
  'escape',
] as const

export type TerminalHighlightKind = typeof terminalHighlightKinds[number]

interface Token {
  start: number
  end: number
  kind: TerminalHighlightKind
}

interface Rule {
  pattern: RegExp
  kind: TerminalHighlightKind
  accept?: (value: string) => boolean
}

function isAddress(value: string) {
  if (value.includes('.'))
    return value.split('.').every(part => Number(part) <= 255)
  const halves = value.split('::')
  const groups = halves.flatMap(half => half
    ? half.split(':')
    : [])
  return groups.every(group => /^[\da-f]{1,4}$/i.test(group))
    && (halves.length === 1
      ? groups.length === 8
      : halves.length === 2 && groups.length < 8)
}

const keywords: Rule[] = [
  { kind: 'error', pattern: /\b(?:cannot(?: \w+)?|(?:do|does|can|will|could|should|would) not(?: \w+)?|(?:do|does|ca|wo|could|should|would)n't(?: (?:be )?\w+)?|no(?: \w+)?|bad|denied|deprecated|disabled|errors?|fail(?:ed|ure)?|false|important|incorrect|invalid|none|refused|unknown|unsupported|warn(?:ing)?|wrong)\b/gi },
  { kind: 'success', pattern: /\b(?:can(?: \w+)?|correct(?:ly)?|known|ok|pass(?:ed)?|success(?:ful(?:ly)?)?|supported|true|yes|valid)\b/gi },
  { kind: 'warning', pattern: /\b(?:closed|exited|debug|disconnected|skipped|stopped|sudo|terminated)\b/gi },
  { kind: 'info', pattern: /\b(?:access|any|authentication|connection|disconnection|info|login|operation|password|permission)\b/gi },
]

const option: Rule = { kind: 'option', pattern: /(?<![^\s|[])(?:-{1,2}[a-z_]\w*(?:-[\w-]+)?(?:=[\w-]+)?|--(?=\s|$))/g }
const address: Rule = {
  kind: 'address',
  pattern: /(?<![\w.:])(?:(?:\d{1,3}\.){3}\d{1,3}\b|[\dA-F]*:[\d:A-F]*(?![\w.:]))/gi,
  accept: isAddress,
}
const number: Rule = {
  kind: 'number',
  pattern: /(?<![\w.])(?:0x[\da-f]+|[\da-f]{8}|[\da-f]{4}|[+-]?\d+(?:\.\d+)*(?:e[+-]?\d+)?%?)(?![\w.])/gi,
}
const string: Rule = { kind: 'string', pattern: /"(?:\\.|[^"\\])*"?|'(?:\\.|[^'\\])*'?/g }
const operator: Rule = { kind: 'operator', pattern: /-{2,}|[=:;|?*$<>&+()[\]{}]/g }
const url: Rule = { kind: 'url', pattern: /https?:\/\/[^\s'"<>]+/g }
const permissions: Rule = { kind: 'notice', pattern: /(?<!\S)[bcdlmnps?-](?:[r-][w-][xst\-]){3}[.+]?(?!\S)/gi }
const prompt = /^\s*(?:(?:\([^)]{1,64}\)\s*)?(?:[^\s#$>][^\s#$>@]*@[^\s#$>]+|[~/.][^\s$#>]*|[\w.-]+:[^\s$#>]*)[$#>%]|[$#%])(?=\s|$)/
export function terminalCommand(line: string) {
  const prefix = prompt.exec(line)
  return prefix
    ? line.slice(prefix[0].length).trim()
    : undefined
}

const outputRules: Rule[] = [
  ...keywords,
  permissions,
  option,
  url,
  string,
  { kind: 'network', pattern: /\b(?:[\da-f]{2}:){5}[\da-f]{2}\b|\b(?:[\da-f]{2}-){5}[\da-f]{2}\b/gi },
  { kind: 'network', pattern: /(?<![\w:])(?:[\da-f]{2}:){2,}[\da-f]{2}(?=:[^\da-f\s])/gi },
  address,
  { kind: 'address', pattern: /(?<=[g-z])::[\da-f]{1,4}(?::[\da-f]{1,4})*(?![\w:])/gi, accept: isAddress },
  { kind: 'time', pattern: /\b(?:\d{4}[-/]\d{1,2}[-/]\d{1,2}(?:[ T]\d{1,2}:\d{2}(?::\d{2})?(?:\.\d+)?Z?)?|\d{1,2}[-/]\d{1,2}[-/]\d{2,4}|\d{8}T\d{6}Z?|\d{1,2}:\d{2}(?::\d{2})?(?:\.\d+)?|Mon|Tues?|Wed|Thur?s?|Fri|Sat|Sun|Jan|Feb|Mar|Apr|May|Jun|Jul|Aug|Sept?|Oct|Nov|Dec)\b/gi },
  { kind: 'info', pattern: /\b(?:AM|PM)\b/g },
  { kind: 'warning', pattern: /\bGMT\b/g },
  number,
  operator,
]
const stringDetail = /\\(?:x[\da-fA-F]{0,2}|u[\da-fA-F]{0,4}|U[\da-fA-F]{0,8}|[0-7]{1,3}|.)|%(?:\d+\$)?[#0+ '\-]*(?:[1-9]\d*)?(?:\.\d+)?(?:hh|ll|[hljztL])?[diouxXfFeEgGaAcspn%]/g

export function classifyTerminalLine(line: string): Token[] {
  const prefix = prompt.exec(line)
  const offset = prefix?.[0].length ?? 0
  const body = line.slice(offset)
  const matches: Token[] = []
  if (prefix) {
    matches.push({ start: offset - 1, end: offset, kind: 'operator' })
    const command = /^\s*([\w./~-]+)/.exec(body)
    if (command) {
      const end = offset + command[0].length
      matches.push({ start: end - command[1]!.length, end, kind: 'command' })
    }
  }
  for (const { pattern, kind, accept } of outputRules) {
    for (const match of body.matchAll(pattern)) {
      if (!accept || accept(match[0])) {
        const start = offset + match.index
        matches.push({ start, end: start + match[0].length, kind })
      }
    }
  }
  matches.sort((left, right) => left.start - right.start)
  const tokens: Token[] = []
  let consumed = 0
  for (const token of matches) {
    if (token.start < consumed)
      continue
    consumed = token.end
    const value = line.slice(token.start, token.end)
    if (token.kind === 'notice') {
      const permissionKinds: Partial<Record<string, TerminalHighlightKind>> = {
        'r': 'info',
        'w': 'warning',
        'x': 'error',
        's': 'error',
        't': 'success',
        '-': 'operator',
      }
      for (let index = 0; index < value.length; index++) {
        const start = token.start + index
        tokens.push({
          start,
          end: start + 1,
          kind: permissionKinds[value.charAt(index).toLowerCase()] ?? 'notice',
        })
      }
      continue
    }
    if (token.kind === 'option' && value.includes('=')) {
      const separator = token.start + value.indexOf('=')
      tokens.push({ ...token, end: separator })
      tokens.push({ start: separator, end: separator + 1, kind: 'operator' })
      tokens.push({ start: separator + 1, end: token.end, kind: 'info' })
      continue
    }
    if (token.kind !== 'string') {
      tokens.push(token.kind === 'number' && value.startsWith('-') && prefix === null
        ? { ...token, kind: 'option' }
        : token)
      continue
    }
    const link = [
      ...value.matchAll(url.pattern),
    ]
    if (link.length) {
      let start = token.start
      for (const match of link) {
        const linkStart = token.start + match.index
        if (linkStart > start)
          tokens.push({ start, end: linkStart, kind: 'string' })
        start = linkStart + match[0].length
        tokens.push({ start: linkStart, end: start, kind: 'url' })
      }
      if (start < token.end)
        tokens.push({ start, end: token.end, kind: 'string' })
      continue
    }
    let start = token.start
    for (const match of value.matchAll(stringDetail)) {
      const detail = token.start + match.index
      if (detail > start)
        tokens.push({ start, end: detail, kind: 'string' })
      start = detail + match[0].length
      tokens.push({
        start: detail,
        end: start,
        kind: match[0].startsWith('\\') && !/^\\[abefnrtvuxU0-7\\'"?]/.test(match[0])
          ? 'error'
          : 'escape',
      })
    }
    if (start < token.end)
      tokens.push({ start, end: token.end, kind: 'string' })
  }
  return tokens
}
