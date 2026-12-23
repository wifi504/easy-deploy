const fileLanguages: Record<string, string> = {
  sh: 'shell',
  bash: 'shell',
  zsh: 'shell',
  env: 'shell',
  service: 'ini',
  timer: 'ini',
  socket: 'ini',
  mount: 'ini',
  ini: 'ini',
  cfg: 'ini',
  conf: 'ini',
  toml: 'ini',
  json: 'json',
  jsonc: 'json',
  yaml: 'yaml',
  yml: 'yaml',
  js: 'javascript',
  mjs: 'javascript',
  cjs: 'javascript',
  jsx: 'javascript',
  ts: 'typescript',
  mts: 'typescript',
  cts: 'typescript',
  tsx: 'typescript',
  html: 'html',
  htm: 'html',
  css: 'css',
  scss: 'scss',
  less: 'less',
  xml: 'xml',
  svg: 'xml',
  md: 'markdown',
  go: 'go',
  py: 'python',
  rb: 'ruby',
  php: 'php',
  sql: 'sql',
  ps1: 'powershell',
  rs: 'rust',
  java: 'java',
  c: 'c',
  cpp: 'cpp',
}

export function fileLanguage(name: string, text = '') {
  const filename = (name.split(/[\\/]/).at(-1) ?? '').toLowerCase()
  if (filename === 'dockerfile' || filename.startsWith('dockerfile.'))
    return 'dockerfile'
  if (filename.startsWith('.env.'))
    return 'shell'
  const extension = filename.includes('.')
    ? filename.split('.').at(-1) ?? ''
    : ''
  if (fileLanguages[extension])
    return fileLanguages[extension]

  const sample = text.slice(0, 8192).trimStart()
  const shebang = sample.match(/^#![^\n]*/)?.[0] ?? ''
  if (/\b(?:bash|sh|zsh|dash|ksh|fish)\b/.test(shebang))
    return 'shell'
  if (/\bpython(?:\d+(?:\.\d+)?)?\b/.test(shebang))
    return 'python'
  if (/\b(?:node|nodejs)\b/.test(shebang))
    return 'javascript'
  if (/^CONFIG_[A-Z0-9_]+=/m.test(sample) && /^# (?:CONFIG_\w+ is not set|.*Linux.*Kernel Configuration)/im.test(sample))
    return 'ini'
  if (/^<!doctype\s+html\b|^<html[\s>]/i.test(sample))
    return 'html'
  if (/^<\?xml\b/.test(sample))
    return 'xml'
  return 'plaintext'
}
