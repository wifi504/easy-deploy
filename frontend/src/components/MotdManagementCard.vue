<template>
  <a-card title="MOTD 管理" class="min-w-0">
    <template #extra>
      <div class="flex flex-wrap gap-2">
        <a-dropdown v-if="state" trigger="click">
          <a-button type="primary" size="small">
            <template #icon>
              <icon-plus />
            </template>
            新增
          </a-button>
          <template #content>
            <a-doption v-if="state.dynamic" @click="edit()">
              Shell 脚本
            </a-doption>
            <a-doption @click="edit(undefined, false)">
              静态提示
            </a-doption>
          </template>
        </a-dropdown>
        <a-button v-if="state" size="small" @click="openPreview">
          <template #icon>
            <icon-eye />
          </template>
          预览
        </a-button>
      </div>
    </template>
    <a-alert v-if="error" type="error" class="mb-3">
      {{ error }}
    </a-alert>
    <a-spin :loading="loading" class="w-full">
      <ul v-if="state" class="m-0 list-none p-0">
        <li v-for="item in state.items" :key="item.id" class="flex flex-wrap items-center justify-between gap-x-4 gap-y-2 border-0 border-b border-solid border-divider py-3 first:pt-0 last:border-0 last:pb-0">
          <div class="flex min-w-0 flex-wrap items-center gap-2">
            <code class="[overflow-wrap:anywhere]" :title="item.script ? undefined : item.id">{{ item.name }}</code>
            <a-tag size="small">
              {{ item.script ? (item.managed ? '自定义脚本' : '系统脚本') : '静态提示' }}
            </a-tag>
          </div>
          <div class="flex flex-wrap items-center gap-2">
            <a-tooltip v-if="item.script" :disabled="item.toggleable" content="无法安全切换此脚本">
              <span class="inline-flex" :tabindex="item.toggleable ? undefined : 0">
                <a-switch
                  size="small"
                  :aria-label="`启用 ${item.name}`"
                  :model-value="item.enabled"
                  :disabled="!item.toggleable || Boolean(pending)"
                  :before-change="() => toggle(item)"
                />
              </span>
            </a-tooltip>
            <a-button size="mini" type="secondary" @click="edit(item, item.script, true)">
              <template #icon>
                <icon-file />
              </template>
              查看
            </a-button>
          </div>
        </li>
      </ul>
    </a-spin>

    <app-modal v-model:visible="editor" :width="isScript ? '56rem' : undefined" :title="editorTitle" :footer="canEdit || Boolean(editing?.editable || editing?.managed)" :mask-closable="false" :on-before-ok="save">
      <a-spin :loading="reading" class="w-full">
        <a-form :model="draft" layout="vertical">
          <a-form-item :label="isScript ? '脚本名称' : '提示名称'" :required="canEdit">
            <a-input v-model="draft.name" :readonly="!canEdit" :placeholder="isScript ? '例如 50-custom，按文件名排序' : '例如 welcome'" />
          </a-form-item>
          <a-form-item v-if="canEdit" :label="isScript ? 'Shell 脚本' : '自定义登录提示'">
            <a-scrollbar outer-class="w-full min-w-0" class="max-h-[40dvh] overflow-auto" disable-horizontal>
              <a-textarea v-model="draft.text" class="font-mono" :auto-size="{ minRows: 6 }" :disabled="reading" />
            </a-scrollbar>
          </a-form-item>
          <a-form-item v-else :label="isScript ? 'Shell 脚本' : '静态提示'">
            <a-scrollbar outer-class="w-full min-w-0 rounded-md border border-solid border-divider bg-[var(--log-background)]" class="max-h-[40dvh] overflow-auto" disable-horizontal>
              <pre class="m-0 whitespace-pre-wrap p-3 font-mono [overflow-wrap:anywhere]" :class="{ 'min-h-36': isScript }"><code v-if="isScript"><span v-for="(part, index) in highlightedScript" :key="index" :class="part.color">{{ part.text }}</span></code><template v-else>{{ draft.text }}</template></pre>
            </a-scrollbar>
          </a-form-item>
        </a-form>
        <div v-if="isScript" class="pt-3">
          <a-button :loading="trying" :disabled="reading || readFailed" @click="trial">
            <template #icon>
              <icon-play-arrow />
            </template>
            试运行
          </a-button>
        </div>
      </a-spin>
      <a-alert v-if="editorError" type="error" class="mt-3">
        {{ editorError }}
      </a-alert>
      <div v-if="trialResult" class="mt-3">
        <p class="mb-2">
          {{ trialResult.failed ? '试运行失败' : (trialResult.stderr ? '试运行完成，有诊断信息' : '试运行完成') }}{{ trialResult.truncated ? '，输出已截断' : '' }}
        </p>
        <a-scrollbar outer-class="rounded-md border border-solid border-divider bg-[var(--log-background)]" class="max-h-[24dvh] overflow-auto" disable-horizontal>
          <pre class="m-0 whitespace-pre-wrap p-3 font-mono [overflow-wrap:anywhere]">{{ trialResult.text || '无输出' }}</pre>
        </a-scrollbar>
        <p v-if="trialResult.stderr" class="mb-2 mt-3">
          标准错误
        </p>
        <a-scrollbar v-if="trialResult.stderr" outer-class="rounded-md border border-solid border-divider bg-[var(--log-background)]" class="max-h-[24dvh] overflow-auto" disable-horizontal>
          <pre class="m-0 whitespace-pre-wrap p-3 font-mono [overflow-wrap:anywhere]">{{ trialResult.stderr }}</pre>
        </a-scrollbar>
      </div>
      <template v-if="!canEdit && editing" #footer>
        <a-button v-if="editing.managed" status="danger" @click="remove(editing)">
          <template #icon>
            <icon-delete />
          </template>
          删除
        </a-button>
        <a-button v-if="editing.managed && !editing.script && state?.dynamic" :disabled="reading || readFailed" @click="startConversion(editing)">
          <template #icon>
            <icon-file />
          </template>
          转为 Shell
        </a-button>
        <a-button v-if="editing.editable" type="primary" :disabled="reading || readFailed || trying" @click="startEditing">
          <template #icon>
            <icon-edit />
          </template>
          编辑
        </a-button>
      </template>
    </app-modal>

    <app-modal
      :visible="Boolean(deleteTarget)"
      :title="deleteTarget?.script ? '删除 MOTD 脚本' : '删除静态提示'"
      width="28rem"
      ok-text="删除"
      :ok-button-props="{ status: 'danger' }"
      :mask-closable="false"
      :on-before-ok="confirmRemove"
      @update:visible="closeDelete"
    >
      <p class="m-0">
        删除 {{ deleteTarget?.name }} 后，它将不再参与生成登录提示。
      </p>
      <a-alert v-if="deleteError" type="error" class="mt-3">
        {{ deleteError }}
      </a-alert>
    </app-modal>

    <app-modal
      v-model:visible="conversionOpen"
      title="静态提示转为 Shell"
      ok-text="转换并启用"
      :mask-closable="false"
      :on-before-ok="confirmConversion"
    >
      <p class="mt-0">
        转换后，原静态提示会由 Shell 脚本替代，按脚本名称参与动态 MOTD 排序。
      </p>
      <a-form :model="conversion" layout="vertical">
        <a-form-item label="脚本名称" required>
          <a-input v-model="conversion.name" placeholder="例如 05-banner，按文件名排序" />
        </a-form-item>
      </a-form>
      <a-alert v-if="conversion.error" type="error">
        {{ conversion.error }}
      </a-alert>
    </app-modal>

    <app-modal v-model:visible="previewOpen" width="56rem" title="MOTD 预览" :footer="false">
      <div v-if="state?.dynamic" class="mb-3 flex justify-end">
        <a-button v-if="state?.dynamic" size="small" :loading="previewLoading" @click="loadPreview">
          <template #icon>
            <icon-refresh />
          </template>
          重新生成
        </a-button>
      </div>
      <a-alert v-if="previewError" type="error" class="mb-3">
        {{ previewError }}
      </a-alert>
      <a-spin :loading="previewLoading" class="w-full">
        <a-scrollbar v-if="previewResult?.text" outer-class="rounded-md border border-solid border-divider bg-[var(--log-background)]" class="max-h-[55dvh] overflow-auto" disable-horizontal>
          <pre class="m-0 whitespace-pre-wrap p-3 font-mono [overflow-wrap:anywhere]">{{ previewResult.text }}</pre>
        </a-scrollbar>
        <a-empty v-else-if="!previewLoading && !previewError" description="暂无登录提示" />
      </a-spin>
      <p v-if="previewResult?.truncated" class="mb-0 mt-2">
        输出已截断
      </p>
    </app-modal>
  </a-card>
</template>

<script setup lang="ts">
import type { MOTDEntry, MOTDPreview, MOTDState } from '@/utils/hostSettings'
import { Message } from '@arco-design/web-vue'
import { IconDelete, IconEdit, IconEye, IconFile, IconPlayArrow, IconPlus, IconRefresh } from '@arco-design/web-vue/es/icon'
import { computed, reactive, ref, shallowRef, watch } from 'vue'
import { hostSettings } from '@/utils/hostSettings'

const props = defineProps<{ refreshKey: number }>()
const state = shallowRef<MOTDState>()
const loading = ref(false)
const pending = ref('')
const error = ref('')
let loadID = 0

const editor = ref(false)
const editing = shallowRef<MOTDEntry>()
const draft = reactive({ name: '', text: '' })
let savedText = ''
const reading = ref(false)
const readFailed = ref(false)
const trying = ref(false)
const editorError = ref('')
const deleteTarget = shallowRef<MOTDEntry>()
const deleteError = ref('')
const conversionOpen = ref(false)
const conversion = reactive({ id: '', name: '', error: '' })
const trialResult = shallowRef<MOTDPreview>()
const newScript = ref(true)
const viewOnly = ref(false)
const isScript = computed(() => editing.value?.script ?? newScript.value)
const canEdit = computed(() => !viewOnly.value && (editing.value?.editable ?? true))
const shellTokens = /\\[^\r\n]|(?<comment>(?<![^\s;&|()<>])#[^\r\n]*)|(?<quoted>'[^']*'|"(?:\\[\s\S]|[^"\\])*")|(?<variable>\$\{[^}\r\n]*\}|\$(?:[A-Z_]\w*|[0-9@*#?$!-]))|(?<assignment>\b[A-Z_]\w*(?=\+?=))|(?<keyword>\b(?:if|then|elif|else|fi|for|in|do|done|case|esac|while|until|function|return|exit|export|local|unset|readonly|printf|echo)\b)|(?<operator>&&|\|\||[|;<>])/gi
const highlightedScript = computed(() => {
  if (!isScript.value || canEdit.value)
    return []
  const source = draft.text
  const parts: { text: string, color?: string }[] = []
  let cursor = 0
  for (const match of source.matchAll(shellTokens)) {
    if (match.index > cursor) {
      parts.push({
        text: source.slice(cursor, match.index),
      })
    }
    const groups = match.groups!
    let color: string | undefined
    if (groups.comment)
      color = 'text-[var(--log-muted)]'
    else if (groups.quoted)
      color = 'text-[var(--code-value)]'
    else if (groups.variable || groups.assignment)
      color = 'text-[var(--log-warning)]'
    else if (groups.keyword || groups.operator)
      color = 'text-[var(--log-info)]'
    parts.push({ text: match[0], color })
    cursor = match.index + match[0].length
  }
  if (cursor < source.length) {
    parts.push({
      text: source.slice(cursor),
    })
  }
  return parts
})
const editorTitle = computed(() => {
  if (!editing.value)
    return isScript.value ? '新增 MOTD 脚本' : '新增静态提示'
  if (!editing.value.script)
    return canEdit.value ? '编辑静态提示' : '静态提示'
  return canEdit.value ? '编辑 MOTD 脚本' : '查看 MOTD 脚本'
})
let editorID = 0

const previewOpen = ref(false)
const previewLoading = ref(false)
const previewError = ref('')
const previewResult = shallowRef<MOTDPreview>()
let previewID = 0

function message(cause: unknown) {
  return cause instanceof Error
    ? cause.message
    : 'MOTD 请求失败。'
}

async function load() {
  const id = ++loadID
  loading.value = true
  error.value = ''
  try {
    const result = await hostSettings.motd()
    if (id === loadID)
      state.value = result
  }
  catch (cause) {
    if (id === loadID)
      error.value = message(cause)
  }
  finally {
    if (id === loadID)
      loading.value = false
  }
}

async function toggle(item: MOTDEntry) {
  pending.value = item.id
  error.value = ''
  try {
    await hostSettings.apply({ operation: 'host-motd-toggle', id: item.id, enabled: !item.enabled })
    Message.success(item.enabled ? '已停用 MOTD 脚本' : '已启用 MOTD 脚本')
    await load()
  }
  catch (cause) {
    error.value = message(cause)
  }
  finally {
    pending.value = ''
  }
  return false
}

async function edit(item?: MOTDEntry, script = true, readonly = false) {
  const id = ++editorID
  editing.value = item
  newScript.value = script
  viewOnly.value = readonly
  draft.name = item?.name ?? ''
  savedText = ''
  draft.text = !item && script
    ? '#!/bin/sh\n'
    : ''
  editorError.value = ''
  trialResult.value = undefined
  readFailed.value = false
  trying.value = false
  reading.value = Boolean(item)
  editor.value = true
  if (!item)
    return
  try {
    const result = await hostSettings.motdContent(item.id)
    if (id === editorID) {
      savedText = result.text
      draft.text = result.text
    }
  }
  catch (cause) {
    if (id === editorID) {
      readFailed.value = true
      editorError.value = message(cause)
    }
  }
  finally {
    if (id === editorID)
      reading.value = false
  }
}

function startEditing() {
  editorError.value = ''
  viewOnly.value = false
}

async function save() {
  if (reading.value || readFailed.value)
    return false
  editorError.value = ''
  try {
    let operation: 'host-motd-static-add' | 'host-motd-static-edit' | 'host-motd-edit' | 'host-motd-add' = editing.value ? 'host-motd-static-edit' : 'host-motd-static-add'
    if (isScript.value)
      operation = editing.value ? 'host-motd-edit' : 'host-motd-add'
    await hostSettings.apply({
      operation,
      id: editing.value?.id,
      name: draft.name.trim(),
      value: draft.text,
    })
    Message.success(editing.value ? '已保存 MOTD 条目' : '已新增 MOTD 条目')
    await load()
    return true
  }
  catch (cause) {
    editorError.value = message(cause)
    return false
  }
}

function remove(item: MOTDEntry) {
  deleteError.value = ''
  deleteTarget.value = item
}

function closeDelete(visible: boolean) {
  if (!visible)
    deleteTarget.value = undefined
}

async function confirmRemove() {
  const item = deleteTarget.value
  if (!item)
    return false
  deleteError.value = ''
  try {
    await hostSettings.apply({
      operation: item.script ? 'host-motd-delete' : 'host-motd-static-delete',
      id: item.id,
    })
    Message.success('已删除 MOTD 条目')
    editor.value = false
    await load()
    return true
  }
  catch (cause) {
    deleteError.value = message(cause)
    return false
  }
}

function startConversion(item: MOTDEntry) {
  conversion.id = item.id
  conversion.name = /^\d{2}-/.test(item.name)
    ? item.name
    : `50-${item.name}`
  conversion.error = ''
  conversionOpen.value = true
}

async function confirmConversion() {
  conversion.error = ''
  try {
    await hostSettings.apply({
      operation: 'host-motd-static-convert',
      id: conversion.id,
      name: conversion.name.trim(),
    })
    Message.success('已转为 Shell 脚本并启用')
    editor.value = false
    await load()
    return true
  }
  catch (cause) {
    conversion.error = message(cause)
    return false
  }
}

async function trial() {
  const id = editorID
  trying.value = true
  editorError.value = ''
  trialResult.value = undefined
  try {
    const script = editing.value && (!canEdit.value || draft.text === savedText)
      ? { id: editing.value.id }
      : { value: draft.text }
    const result = await hostSettings.runMOTD({ script })
    if (id === editorID)
      trialResult.value = result
  }
  catch (cause) {
    if (id === editorID)
      editorError.value = message(cause)
  }
  finally {
    if (id === editorID)
      trying.value = false
  }
}

async function loadPreview() {
  const id = ++previewID
  previewLoading.value = true
  previewError.value = ''
  try {
    const result = await hostSettings.runMOTD({ regenerate: true })
    if (id === previewID)
      previewResult.value = result
  }
  catch (cause) {
    if (id === previewID)
      previewError.value = message(cause)
  }
  finally {
    if (id === previewID)
      previewLoading.value = false
  }
}

function openPreview() {
  previewResult.value = undefined
  previewOpen.value = true
  void loadPreview()
}

watch(() => props.refreshKey, load, { immediate: true })
</script>
