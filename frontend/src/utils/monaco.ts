import type { editor } from 'monaco-editor'
import * as monaco from 'monaco-editor'
import EditorWorker from 'monaco-editor/esm/vs/editor/editor.worker?worker'
import CSSWorker from 'monaco-editor/esm/vs/language/css/css.worker?worker'
import HTMLWorker from 'monaco-editor/esm/vs/language/html/html.worker?worker'
import JSONWorker from 'monaco-editor/esm/vs/language/json/json.worker?worker'
import TSWorker from 'monaco-editor/esm/vs/language/typescript/ts.worker?worker'
import { registerAdditionalLanguages } from '@/utils/monacoLanguages'

registerAdditionalLanguages(monaco)

globalThis.MonacoEnvironment = {
  getWorker(_moduleId, label) {
    switch (label) {
      case 'json': return new JSONWorker()
      case 'css':
      case 'scss':
      case 'less': return new CSSWorker()
      case 'html':
      case 'handlebars':
      case 'razor': return new HTMLWorker()
      case 'typescript':
      case 'javascript': return new TSWorker()
      default: return new EditorWorker()
    }
  },
}

export function editorTheme() {
  const dark = document.body.getAttribute('arco-theme') === 'dark'
  const name = dark ? 'easy-deploy-dark' : 'easy-deploy-light'
  const css = getComputedStyle(document.body)
  const canvas = document.createElement('canvas').getContext('2d')
  const colors: editor.IColors = {}
  for (const [key, variable] of [
    ['editor.background', '--log-background'],
    ['editor.foreground', '--color-text-1'],
  ] as const) {
    const value = css.getPropertyValue(variable).trim()
    if (canvas && value) {
      canvas.fillStyle = '#000000'
      canvas.fillStyle = value
      if (canvas.fillStyle.startsWith('#'))
        colors[key] = canvas.fillStyle
    }
  }
  monaco.editor.defineTheme(name, {
    base: dark ? 'vs-dark' : 'vs',
    inherit: true,
    rules: [],
    colors,
  })
  return name
}

export { monaco }
