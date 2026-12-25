import { sourceLanguages } from '@/utils/sourceLanguages'

const extensions = new Map<string, string[]>()
const filenames = new Map<string, string[]>()
const interpreters = new Map<string, string[]>()

function addAssociation(index: Map<string, string[]>, name: string, id: string) {
  const key = name.toLowerCase()
  const existing = index.get(key)
  if (!existing)
    index.set(key, [id])
  else if (!existing.includes(id))
    existing.push(id)
}

for (const language of sourceLanguages) {
  const { id } = language
  for (const extension of language.extensions ?? [])
    addAssociation(extensions, extension, id)
  for (const filename of language.filenames ?? [])
    addAssociation(filenames, filename, id)
  for (const interpreter of language.interpreters ?? [])
    addAssociation(interpreters, interpreter, id)
}

const preferredExtensions: Record<string, string> = {
  '.h': 'c',
  '.m': 'objective-c',
  '.md': 'markdown',
  '.pl': 'perl',
  '.pm': 'perl',
  '.ts': 'typescript',
  '.txt': 'plaintext',
  '.conf': 'ini',
  '.cfg': 'ini',
  '.env': 'shell',
  '.service': 'ini',
  '.mount': 'ini',
  '.timer': 'ini',
  '.socket': 'ini',
}
for (const [extension, id] of Object.entries(preferredExtensions)) {
  extensions.set(extension, [
    id,
    ...(extensions.get(extension) ?? []).filter(candidate => candidate !== id),
  ])
}
addAssociation(extensions, '.cfg', 'shell')
addAssociation(extensions, '.conf', 'shell')

const detectionAliases: Record<string, string> = {
  'shell': 'bash',
  'html': 'xml',
  'vue': 'xml',
  'objective-c': 'objectivec',
  'objective-cpp': 'objectivec',
  'tsx': 'typescript',
  'jsx': 'javascript',
  'toml': 'ini',
}

export async function fileLanguage(path: string, text: string) {
  const filename = (path.split(/[\\/]/).at(-1) ?? '').toLowerCase()
  const extension = filename.match(/\..+$/)?.[0]
  let candidates: string[] | undefined
  if (extension) {
    for (let offset = 0; offset >= 0; offset = extension.indexOf('.', offset + 1)) {
      candidates = extensions.get(extension.slice(offset))
      if (candidates)
        break
    }
  }
  if (!candidates) {
    candidates = filenames.get(filename)
    if (filename.startsWith('dockerfile.'))
      candidates = ['dockerfile']
    else if (filename.startsWith('.env.'))
      candidates = ['shell']
  }
  if (candidates?.length === 1)
    return candidates[0]!

  const sample = text.slice(0, 8192).trimStart()
  const shebang = sample.match(/^#![^\n]*/)?.[0] ?? ''
  const command = shebang
    .replace(/^#!\s*(?:\S*\/)?env\s+(?:-S\s+)?|^#!\s*/, '')
    .split(/\s+/, 1)[0]
    ?.split('/')
    .at(-1) ?? ''
  const interpreterCandidates = interpreters.get(command)
    ?? interpreters.get(command.replace(/\d+(?:\.\d+)*$/, ''))
    ?? []
  const hasShellBlock = /^[ \t]*if[ \t][^;\r\n]+;[ \t]*then[ \t]*(?:#.*)?$/m.test(sample)
    && /^[ \t]*fi[ \t]*(?:#.*)?$/m.test(sample)
  const signatures: [RegExp, string][] = [
    [/^\[Adblock(?: Plus)?(?: [^\]\r\n]+)?\]/i, 'adblock-filter-list'],
    [/\bvim:[ \t]*(?:set[ \t]+)?(?:ft|filetype)=help\b/, 'vim-help-file'],
    [/^[ \t]*\(define_(?:insn(?:_and_split)?|expand|split|peephole2?|attr|mode_iterator|code_iterator)\b/m, 'gcc-machine-description'],
    [/^ {0,3}#{1,6}[ \t]+\S|\[[^\]\n]+\]\([^\n)]+\)/m, 'markdown'],
    [/^<!doctype\s+html\b|^<html[\s>]/i, 'html'],
    [/^<\?xml\b|^<(?:svg|TS)[\s>/]/i, 'xml'],
    [/^\/\* XPM \*\//, 'x-pixmap'],
    [/^\s*use\s+v6\b/m, 'raku'],
    [/^\s*(?:@interface|@implementation|#import)\b/m, 'objective-c'],
    [/^\s*(?:#include\s*<(?:iostream|vector|string)>|namespace\s+\w+|template\s*<)/m, 'cpp'],
    [/^\s*(?:function\s+\[|classdef\s+\w+)/m, 'matlab'],
    [/^\s*use\s+(?:strict|warnings)\s*;/m, 'perl'],
    [/^# (?:CONFIG_\w+ is not set|.*Linux.*Kernel Configuration)/im, 'ini'],
  ]
  const ranked = [
    ...interpreterCandidates,
    ...(hasShellBlock
      ? ['shell']
      : []),
    ...signatures.filter(([pattern]) => pattern.test(sample)).map(([, id]) => id),
  ]
  const signatureMatch = ranked.find(id => !candidates || candidates.includes(id))
  if (signatureMatch)
    return signatureMatch
  const fallback = candidates?.[0] ?? 'plaintext'
  if (sample.length < 24 || (fallback === 'plaintext' && candidates?.length))
    return fallback

  try {
    const { default: detector } = await import('highlight.js')
    const byLanguage = new Map<string, string>()
    for (const id of candidates ?? new Set(sourceLanguages.map(language => language.id))) {
      const language = detectionAliases[id] ?? id
      if (detector.getLanguage(language) && !byLanguage.has(language))
        byLanguage.set(language, id)
    }
    if (byLanguage.size === 0)
      return fallback
    const result = detector.highlightAuto(sample, [
      ...byLanguage.keys(),
    ])
    const match = result.language && byLanguage.get(result.language)
    const lead = result.relevance - (result.secondBest?.relevance ?? 0)
    return match && result.relevance >= 4 && lead >= 2
      ? match
      : fallback
  }
  catch {
    return fallback
  }
}
