<template>
  <div class="w-full min-w-0 overflow-hidden rounded-md border border-solid border-divider bg-[var(--log-background)]" :aria-busy="loading">
    <div class="monaco-editor-surface relative min-h-0 min-w-0" :style="{ height }">
      <div ref="surface" class="h-full w-full" />
      <div v-if="loading || error" class="absolute inset-0 bg-[var(--log-background)] p-3">
        <card-skeleton v-if="loading" :widths="['50%', '85%', '63%', '75%']" />
        <a-alert v-else type="error">
          编辑器加载失败
        </a-alert>
      </div>
    </div>
    <monaco-status-bar
      :language="activeLanguage"
      :languages="languages"
      :eol="eol"
      :wrap="wrap"
      :position="position"
      :busy="loading || error"
      :readonly="readonly || disabled"
      @language="changeLanguage"
      @eol="changeEOL"
      @wrap="changeWrap"
    >
      <a-button v-if="canFormat && !readonly" size="mini" type="text" :disabled="disabled || loading || error" @click="format">
        格式化
      </a-button>
    </monaco-status-bar>
  </div>
</template>

<script setup lang="ts">
import type { editor } from 'monaco-editor'
import { Message } from '@arco-design/web-vue'
import { computed, nextTick, onBeforeUnmount, onMounted, ref, useTemplateRef, watch } from 'vue'

const props = withDefaults(defineProps<{
  modelValue: string
  language?: string
  label?: string
  height?: string
  readonly?: boolean
  disabled?: boolean
  initialFind?: { keywords: string[], matchCase: boolean }
}>(), {
  language: 'plaintext',
  label: '文本编辑器',
  height: 'min(26rem, 55dvh)',
})
const emit = defineEmits<{ 'update:modelValue': [value: string], 'save': [] }>()
const surface = useTemplateRef<HTMLDivElement>('surface')
const loading = ref(true)
const error = ref(false)
const activeLanguage = ref(props.language)
const languages = ref<{ value: string, label: string }[]>([])
const eol = ref<'LF' | 'CRLF'>('LF')
const wrap = ref(false)
const position = ref<{ lineNumber: number, column: number }>()
const languageLabels: Record<string, string> = {
  plaintext: '纯文本',
  shell: 'Shell 脚本',
  ini: 'INI 配置',
  dockerfile: 'Dockerfile',
}
const canFormat = computed(() => [
  'json',
  'yaml',
  'javascript',
  'typescript',
  'html',
  'css',
  'scss',
  'less',
].includes(activeLanguage.value))
let active = true
let synchronizing = false
let instance: editor.IStandaloneCodeEditor | undefined
let model: editor.ITextModel | undefined
let themeObserver: MutationObserver | undefined
let replaceLanguage: ((language: string) => void) | undefined
let replaceEOL: ((value: 'LF' | 'CRLF') => void) | undefined

function changeLanguage(language: string) {
  activeLanguage.value = language
  replaceLanguage?.(language)
}

function changeEOL(value: 'LF' | 'CRLF') {
  if (!props.readonly && !props.disabled)
    replaceEOL?.(value)
}

function changeWrap(value: boolean) {
  wrap.value = value
  instance?.updateOptions({
    wordWrap: value ? 'on' : 'off',
  })
}

async function format() {
  if (!model || !instance)
    return
  if (activeLanguage.value === 'yaml') {
    const { parseAllDocuments } = await import('yaml')
    if (!active || activeLanguage.value !== 'yaml' || props.readonly || props.disabled)
      return
    const documents = parseAllDocuments(model.getValue())
    if (documents.some(document => document.errors.length)) {
      Message.error('请先修正 YAML 语法错误')
      return
    }
    if (documents.length) {
      const value = documents.map(document => document.toString()).join('')
      instance.executeEdits('yaml-format', [
        {
          range: model.getFullModelRange(),
          text: value,
        },
      ])
      instance.pushUndoStop()
    }
    return
  }
  await instance.getAction('editor.action.formatDocument')?.run()
}

onMounted(async () => {
  try {
    await import('virtual:monaco-zh-cn')
    const { monaco, editorTheme } = await import('@/utils/monaco')
    if (!active || !surface.value)
      return
    languages.value = monaco.languages.getLanguages().map(language => ({
      value: language.id,
      label: languageLabels[language.id] ?? language.aliases?.[0] ?? language.id,
    })).sort((a, b) => a.label.localeCompare(b.label, 'zh-CN'))
    model = monaco.editor.createModel(props.modelValue, activeLanguage.value)
    eol.value = model.getEOL() === '\r\n'
      ? 'CRLF'
      : 'LF'
    instance = monaco.editor.create(surface.value, {
      model,
      theme: editorTheme(),
      readOnly: props.readonly || props.disabled,
      ariaLabel: props.label,
      automaticLayout: true,
      minimap: { enabled: false },
      scrollBeyondLastLine: false,
      wordWrap: wrap.value ? 'on' : 'off',
      fontSize: 13,
      fontFamily: 'JetBrains Mono Variable, monospace',
      padding: { top: 8, bottom: 8 },
      renderLineHighlight: props.readonly ? 'none' : 'line',
      overviewRulerLanes: 0,
      folding: true,
      tabFocusMode: true,
      accessibilitySupport: 'auto',
    })
    replaceLanguage = language => model && monaco.editor.setModelLanguage(model, language)
    replaceEOL = value => model?.pushEOL(value === 'CRLF'
      ? monaco.editor.EndOfLineSequence.CRLF
      : monaco.editor.EndOfLineSequence.LF)
    position.value = instance.getPosition() ?? undefined
    instance.onDidChangeCursorPosition(event => position.value = event.position)
    instance.onDidChangeConfiguration(() => {
      wrap.value = instance?.getOption(monaco.editor.EditorOption.wordWrap) !== 'off'
    })
    instance.onDidChangeModelContent(() => {
      eol.value = model?.getEOL() === '\r\n'
        ? 'CRLF'
        : 'LF'
      const value = model?.getValue()
      if (!synchronizing && value !== undefined && value !== props.modelValue)
        emit('update:modelValue', value)
    })
    instance.addCommand(monaco.KeyMod.CtrlCmd | monaco.KeyCode.KeyS, () => {
      if (!props.readonly && !props.disabled)
        emit('save')
    })
    themeObserver = new MutationObserver(() => monaco.editor.setTheme(editorTheme()))
    themeObserver.observe(document.body, {
      attributes: true,
      attributeFilter: ['arco-theme'],
    })
    const find = props.initialFind
    if (find?.keywords.length) {
      loading.value = false
      await nextTick()
      if (!active)
        return
      const isRegex = find.keywords.length > 1
      const searchString = isRegex
        ? find.keywords.map(word => word.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')).join('|')
        : find.keywords[0]
      if (!searchString)
        return
      const firstMatch = model.findMatches(searchString, false, isRegex, find.matchCase, null, false, 1)[0]
      const seedSearchStringFromSelection = instance.getOption(monaco.editor.EditorOption.find).seedSearchStringFromSelection
      instance.updateOptions({
        find: { seedSearchStringFromSelection: 'never' },
      })
      try {
        if (firstMatch) {
          instance.setPosition(firstMatch.range.getStartPosition())
        }
        await instance.getAction('editor.actions.findWithArgs')?.run({
          searchString,
          isRegex,
          isCaseSensitive: find.matchCase,
          matchWholeWord: false,
          findInSelection: false,
        })
        if (active && firstMatch) {
          instance.setSelection(firstMatch.range)
          instance.revealRangeInCenter(firstMatch.range)
        }
      }
      finally {
        if (active) {
          instance.updateOptions({
            find: { seedSearchStringFromSelection },
          })
        }
      }
    }
  }
  catch {
    error.value = true
  }
  finally {
    loading.value = false
  }
})

watch(() => props.modelValue, (value) => {
  if (model && model.getValue() !== value) {
    synchronizing = true
    model.setValue(value)
    synchronizing = false
  }
})
watch(() => props.language, changeLanguage)
watch(() => [props.readonly, props.disabled, props.label] as const, ([readonly, disabled, ariaLabel]) => {
  instance?.updateOptions({ readOnly: readonly || disabled, ariaLabel })
})
onBeforeUnmount(() => {
  active = false
  themeObserver?.disconnect()
  instance?.dispose()
  model?.dispose()
})
</script>
