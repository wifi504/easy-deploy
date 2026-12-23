<template>
  <div class="w-full">
    <input ref="fileInput" type="file" multiple hidden @change="selectFiles">
    <input ref="directoryInput" type="file" webkitdirectory multiple hidden @change="selectFiles">
    <div class="rounded border border-dashed border-divider" @dragover.prevent @drop.prevent="dropEntries">
      <button
        type="button"
        class="flex w-full cursor-pointer flex-col items-center gap-2 border-0 bg-transparent px-4 py-6 text-sm text-[var(--color-text-1)] hover:bg-[var(--color-fill-2)] disabled:cursor-default"
        :disabled="disabled || scanning"
        @click="fileInput?.click()"
      >
        <icon-upload aria-hidden="true" />
        {{ scanning ? '正在读取目录' : '拖入文件或文件夹，或点击选择文件' }}
      </button>
      <div class="flex justify-center pb-3">
        <a-button type="text" size="small" :disabled="disabled || scanning" @click="directoryInput?.click()">
          选择文件夹
        </a-button>
      </div>
    </div>
    <div v-if="entries.length" class="mt-2 flex items-center justify-between gap-2">
      <span>{{ entries.filter(entry => entry.file).length }} 个文件 · {{ entries.filter(entry => !entry.file).length }} 个文件夹</span>
      <a-button type="text" size="mini" :disabled="disabled || scanning" @click="entries = []">
        清空
      </a-button>
    </div>
    <a-alert v-if="error" class="mt-2" type="error">
      {{ error }}
    </a-alert>
  </div>
</template>

<script setup lang="ts">
import { IconUpload } from '@arco-design/web-vue/es/icon'
import { ref, useTemplateRef } from 'vue'

const props = defineProps<{ disabled?: boolean }>()
const entries = defineModel<{ path: string, file?: File }[]>({ required: true })
const scanning = defineModel<boolean>('scanning', { required: true })
const fileInput = useTemplateRef<HTMLInputElement>('fileInput')
const directoryInput = useTemplateRef<HTMLInputElement>('directoryInput')
const error = ref('')

function addEntries(incoming: typeof entries.value) {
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
  addEntries(fileEntries(input.files ?? []))
  input.value = ''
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
  const transfer = event.dataTransfer
  if (!transfer || props.disabled || scanning.value)
    return
  const dropped = [...transfer.items].filter(item => item.kind === 'file').map(item => ({
    entry: item.webkitGetAsEntry?.(),
    file: item.getAsFile(),
  }))
  error.value = ''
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
