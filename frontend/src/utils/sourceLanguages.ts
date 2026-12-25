import type { Grammar } from '@wooorm/starry-night'
import linguist from 'virtual:language-metadata'

const grammarModules = import.meta.glob<Grammar>(
  '/node_modules/@wooorm/starry-night/lang/*.js',
  { import: 'default' },
)

export const grammars = new Map(Object.entries(grammarModules).map(([path, load]) => [
  path.slice(path.lastIndexOf('/') + 1, -3),
  load,
]))

const editorIds: Record<string, string> = {
  'batchfile': 'bat',
  'c#': 'csharp',
  'c++': 'cpp',
  'f#': 'fsharp',
  'git config': 'ini',
  'json with comments': 'json',
  'shell': 'shell',
  'visual basic .net': 'vb',
}

export const sourceLanguages = linguist
  .filter(language => grammars.has(language.tmScope))
  .map(language => ({
    ...language,
    id: editorIds[language.name.toLowerCase()] ?? language.name.toLowerCase().replaceAll(/[^a-z0-9+-]+/g, '-'),
  }))
