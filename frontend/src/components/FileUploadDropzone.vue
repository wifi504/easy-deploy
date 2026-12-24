<template>
  <div class="w-full">
    <input ref="fileInput" type="file" :multiple="mode === 'files'" :webkitdirectory="mode === 'directory' ? '' : undefined" hidden @change="selectFiles">
    <div
      class="rounded border border-dashed transition-colors"
      :class="dragging ? 'border-[rgb(var(--primary-6))] bg-[var(--color-primary-light-1)]' : 'border-divider'"
      @dragenter.prevent="enterDropZone"
      @dragover.prevent="dragOver"
      @dragleave="leaveDropZone"
      @drop.prevent.stop="dropEntries"
    >
      <button
        type="button"
        class="flex w-full cursor-pointer flex-col items-center gap-2 border-0 bg-transparent px-4 py-6 text-sm disabled:cursor-default"
        :class="dragging ? 'text-[rgb(var(--primary-6))]' : 'text-[var(--color-text-1)] hover:bg-[var(--color-fill-2)]'"
        :disabled="disabled || scanning"
        @click="fileInput?.click()"
      >
        <icon-upload aria-hidden="true" />
        <span aria-live="polite">{{ prompt }}</span>
      </button>
    </div>
    <div v-if="entries.length" class="mt-2">
      <div class="flex items-center justify-end">
        <a-button type="text" size="mini" :disabled="disabled || scanning" @click="entries = []">
          清空
        </a-button>
      </div>
      <a-scrollbar
        v-if="!hideFileList"
        outer-class="rounded border border-solid border-divider"
        :class="{ 'max-h-80 overflow-y-auto overscroll-contain': entries.length > 10 }"
        :tabindex="entries.length > 10 ? 0 : undefined"
        role="region"
        aria-label="待上传列表"
        disable-horizontal
      >
        <ul class="m-0 list-none p-0">
          <li v-for="entry in entries" :key="entry.path" class="flex h-8 min-w-0 items-center gap-2 px-3 text-sm">
            <component :is="entry.file ? IconFile : IconFolder" class="shrink-0" aria-hidden="true" />
            <file-name-text :name="entry.path" />
          </li>
        </ul>
      </a-scrollbar>
    </div>
    <a-alert v-if="error" class="mt-2" type="error">
      {{ error }}
    </a-alert>
  </div>
</template>

<script setup lang="ts">
import { IconFile, IconFolder, IconUpload } from '@arco-design/web-vue/es/icon'
import { computed, ref, useTemplateRef } from 'vue'

const props = defineProps<{ mode: 'files' | 'directory', disabled?: boolean, hideFileList?: boolean }>()
const entries = defineModel<{ path: string, file?: File }[]>({ required: true })
const scanning = defineModel<boolean>('scanning', { required: true })
const fileInput = useTemplateRef<HTMLInputElement>('fileInput')
const error = ref('')
const dragDepth = ref(0)
const canAccept = computed(() => !props.disabled && !scanning.value)
const dragging = computed(() => canAccept.value && dragDepth.value > 0)
const itemLabel = computed(() => props.mode === 'directory'
  ? '文件夹'
  : '文件')
const prompt = computed(() => {
  if (scanning.value)
    return `正在读取${itemLabel.value}…`
  if (dragging.value)
    return `松开鼠标添加${itemLabel.value}`
  return `拖入${props.mode === 'directory'
    ? '一个文件夹'
    : '文件'}，或点击选择${itemLabel.value}`
})

function addEntries(incoming: typeof entries.value) {
  if (props.mode === 'directory') {
    entries.value = incoming
    return
  }
  const merged = new Map(entries.value.map(entry => [entry.path, entry]))
  for (const entry of incoming)
    merged.set(entry.path, entry)
  entries.value = [
    ...merged.values(),
  ]
}

function fileEntries(files: Iterable<File>) {
  const result = new Map<string, (typeof entries.value)[number]>()
  for (const file of files) {
    const path = file.webkitRelativePath || file.name
    const parts = path.split('/')
    for (let index = 1; index < parts.length; index++) {
      const parent = parts.slice(0, index).join('/')
      result.set(parent, { path: parent })
    }
    result.set(path, { path, file })
  }
  return [
    ...result.values(),
  ]
}

function selectFiles(event: Event) {
  const input = event.target as HTMLInputElement
  error.value = ''
  if (input.files?.length)
    addEntries(fileEntries(input.files))
  input.value = ''
}

function enterDropZone(event: DragEvent) {
  if (event.dataTransfer?.types.includes('Files'))
    dragDepth.value++
}

function dragOver(event: DragEvent) {
  if (event.dataTransfer) {
    event.dataTransfer.dropEffect = canAccept.value && dragging.value
      ? 'copy'
      : 'none'
  }
}

function leaveDropZone() {
  dragDepth.value = Math.max(0, dragDepth.value - 1)
}

async function walkEntry(entry: FileSystemEntry, result: typeof entries.value) {
  const path = entry.fullPath.slice(1)
  if (entry.isFile) {
    const file = await new Promise<File>((resolve, reject) => (entry as FileSystemFileEntry).file(resolve, reject))
    result.push({ path, file })
  }
  else if (entry.isDirectory) {
    result.push({ path })
    const reader = (entry as FileSystemDirectoryEntry).createReader()
    while (true) {
      const children = await new Promise<FileSystemEntry[]>((resolve, reject) => reader.readEntries(resolve, reject))
      if (!children.length)
        break
      for (const child of children)
        await walkEntry(child, result)
    }
  }
}

async function dropEntries(event: DragEvent) {
  dragDepth.value = 0
  const transfer = event.dataTransfer
  if (!transfer || !canAccept.value)
    return
  const dropped = [...transfer.items].filter(item => item.kind === 'file').map(item => ({
    entry: item.webkitGetAsEntry?.(),
    file: item.getAsFile(),
  }))
  error.value = ''
  if (props.mode === 'directory') {
    if (dropped.length !== 1 || !dropped[0]?.entry?.isDirectory) {
      error.value = '请拖入一个文件夹，或点击选择文件夹'
      return
    }
  }
  else if (dropped.some(item => item.entry?.isDirectory)) {
    error.value = '此处只接收文件，上传目录请使用「上传文件夹」'
    return
  }
  scanning.value = true
  try {
    const result: typeof entries.value = dropped.length
      ? []
      : fileEntries(transfer.files)
    for (const { entry, file } of dropped) {
      if (entry)
        await walkEntry(entry, result)
      else if (file)
        result.push(...fileEntries([file]))
    }
    addEntries(result)
  }
  catch {
    error.value = '无法读取拖入的文件或文件夹'
  }
  finally {
    scanning.value = false
  }
}
</script>
