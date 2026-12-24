<template>
  <div class="mb-3 flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
    <span class="shrink-0 text-sm font-medium">快速访问</span>
    <a-popconfirm
      v-if="currentShortcut"
      :key="currentShortcut.path"
      content="确认移除？"
      type="warning"
      ok-text="移除"
      cancel-text="取消"
      :ok-loading="saving"
      :on-before-ok="removeCurrent"
    >
      <span class="inline-flex shrink-0">
        <a-tooltip content="从快速访问移除当前目录">
          <a-button type="secondary" size="mini" aria-label="从快速访问移除当前目录" :disabled="disabled || saving">
            <template #icon><icon-delete /></template>
          </a-button>
        </a-tooltip>
      </span>
    </a-popconfirm>
    <a-tooltip v-else content="将当前目录添加到快速访问">
      <span class="inline-flex shrink-0 [&>button:disabled]:pointer-events-none">
        <a-button type="secondary" size="mini" aria-label="将当前目录添加到快速访问" :disabled="disabled || !loaded || saving" @click="openAddShortcut">
          <template #icon>
            <icon-plus />
          </template>
        </a-button>
      </span>
    </a-tooltip>
    <span
      v-for="(item, index) in shortcuts"
      :key="item.path"
      class="relative inline-flex"
      :class="{
        'opacity-50': draggedPath === item.path,
        'before:absolute before:inset-y-0 before:left-0 before:w-0.5 before:bg-[rgb(var(--primary-6))]': dropTarget?.path === item.path && !dropTarget.after,
        'after:absolute after:inset-y-0 after:right-0 after:w-0.5 after:bg-[rgb(var(--primary-6))]': dropTarget?.path === item.path && dropTarget.after,
      }"
      :draggable="shortcuts.length > 1 && !disabled && !saving"
      @dragstart="startDrag($event, item.path)"
      @dragover="dragOver($event, item.path)"
      @dragleave="leaveTarget"
      @drop="dropShortcut($event, item.path)"
      @dragend="resetDrag"
    >
      <a-tooltip :content="item.path" :disabled="!!draggedPath" content-class="wrap-anywhere">
        <a-button
          size="mini"
          :type="item.path === currentPath ? 'primary' : 'text'"
          :aria-current="item.path === currentPath ? 'location' : undefined"
          :aria-label="shortcutName(item)"
          @click="emit('navigate', item.path)"
          @keydown.alt.left.prevent="moveWithKeyboard(index, -1)"
          @keydown.alt.right.prevent="moveWithKeyboard(index, 1)"
        >
          <span class="block max-w-36 truncate">{{ shortcutName(item) }}</span>
        </a-button>
      </a-tooltip>
    </span>
  </div>
  <app-modal v-model:visible="editing" title="添加到快速访问" ok-text="添加" :ok-loading="saving" :mask-closable="false" @before-ok="addShortcut">
    <a-form layout="vertical" :model="{ alias }">
      <a-form-item label="别名">
        <a-input v-model="alias" :placeholder="directoryName(pendingPath)" :max-length="100" />
      </a-form-item>
    </a-form>
    <p class="m-0 text-sm wrap-anywhere text-[var(--color-text-2)]">
      {{ pendingPath }}
    </p>
    <a-alert v-if="error" class="mt-3" type="error">
      {{ error }}
    </a-alert>
  </app-modal>
</template>

<script setup lang="ts">
import { Message } from '@arco-design/web-vue'
import { IconDelete, IconPlus } from '@arco-design/web-vue/es/icon'
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'

interface Shortcut {
  path: string
  alias?: string
}

const props = defineProps<{ directory: string, disabled?: boolean }>()
const emit = defineEmits<{ navigate: [path: string] }>()
const endpoint = '/api/v1/files/shortcuts'
const changedEvent = 'easy-deploy:file-shortcuts-updated'
const shortcuts = ref<Shortcut[]>([])
const loaded = ref(false)
const editing = ref(false)
const pendingPath = ref('')
const alias = ref('')
const saving = ref(false)
const error = ref('')
const draggedPath = ref('')
const dropTarget = ref<{ path: string, after: boolean }>()
const currentPath = computed(() => `/${props.directory.split('/').filter(Boolean).join('/')}`)
const currentShortcut = computed(() => shortcuts.value.find(item => item.path === currentPath.value))
let listRequest: AbortController | undefined

function startDrag(event: DragEvent, path: string) {
  if (!event.dataTransfer)
    return
  draggedPath.value = path
  event.dataTransfer.effectAllowed = 'move'
  event.dataTransfer.setData('text/plain', path)
}

function isAfter(event: DragEvent) {
  const bounds = (event.currentTarget as HTMLElement).getBoundingClientRect()
  return event.clientX >= bounds.left + bounds.width / 2
}

function dragOver(event: DragEvent, path: string) {
  if (!draggedPath.value || draggedPath.value === path)
    return
  event.preventDefault()
  if (event.dataTransfer)
    event.dataTransfer.dropEffect = 'move'
  dropTarget.value = {
    path,
    after: isAfter(event),
  }
}

function leaveTarget(event: DragEvent) {
  if (!(event.currentTarget as HTMLElement).contains(event.relatedTarget as Node | null))
    dropTarget.value = undefined
}

function resetDrag() {
  draggedPath.value = ''
  dropTarget.value = undefined
}

function dropShortcut(event: DragEvent, target: string) {
  if (!draggedPath.value)
    return
  event.preventDefault()
  void moveShortcut(draggedPath.value, target, isAfter(event))
  resetDrag()
}

function moveWithKeyboard(index: number, direction: -1 | 1) {
  const source = shortcuts.value[index]
  const target = shortcuts.value[index + direction]
  if (source && target)
    void moveShortcut(source.path, target.path, direction > 0)
}

async function moveShortcut(source: string, target: string, after: boolean) {
  if (source === target || saving.value || props.disabled)
    return
  saving.value = true
  try {
    const response = await fetch(`${endpoint}/order`, {
      method: 'PATCH',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ source, target, after }),
    })
    if (!response.ok)
      throw new Error('无法保存快速访问顺序')
    window.dispatchEvent(new Event(changedEvent))
  }
  catch {
    Message.error('无法保存快速访问顺序')
    await loadShortcuts()
  }
  finally {
    saving.value = false
  }
}

function directoryName(path: string) {
  return path.slice(path.lastIndexOf('/') + 1) || '根目录'
}

function shortcutName(item: Shortcut) {
  return item.alias || directoryName(item.path)
}

async function loadShortcuts() {
  listRequest?.abort()
  const request = new AbortController()
  listRequest = request
  try {
    const response = await fetch(endpoint, { signal: request.signal })
    if (!response.ok)
      throw new Error('无法加载快速访问')
    const result = await response.json() as Shortcut[]
    if (!request.signal.aborted) {
      shortcuts.value = result
      loaded.value = true
    }
  }
  catch (cause) {
    if (!request.signal.aborted) {
      Message.error(cause instanceof Error
        ? cause.message
        : '无法加载快速访问')
    }
  }
}

async function changeShortcut(path: string, name?: string) {
  if (saving.value)
    return false
  saving.value = true
  error.value = ''
  try {
    const response = name === undefined
      ? await fetch(`${endpoint}?${new URLSearchParams({ path })}`, { method: 'DELETE' })
      : await fetch(endpoint, {
          method: 'PUT',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ path, alias: name }),
        })
    if (!response.ok)
      throw new Error((await response.json().catch(() => null))?.error || '无法更新快速访问')
    shortcuts.value = shortcuts.value.filter(item => item.path !== path)
    if (name !== undefined)
      shortcuts.value.push({ path, alias: name })
    window.dispatchEvent(new Event(changedEvent))
    Message.success(name === undefined
      ? '已移除快速访问'
      : '已添加到快速访问')
    return true
  }
  catch (cause) {
    error.value = cause instanceof Error
      ? cause.message
      : '无法更新快速访问'
    if (!editing.value)
      Message.error(error.value)
    return false
  }
  finally {
    saving.value = false
  }
}

function removeCurrent() {
  return currentShortcut.value
    ? changeShortcut(currentShortcut.value.path)
    : false
}

function openAddShortcut() {
  pendingPath.value = currentPath.value
  alias.value = ''
  error.value = ''
  editing.value = true
}

function addShortcut() {
  return changeShortcut(pendingPath.value, alias.value.trim())
}

onMounted(() => {
  void loadShortcuts()
  window.addEventListener(changedEvent, loadShortcuts)
})
onBeforeUnmount(() => {
  listRequest?.abort()
  window.removeEventListener(changedEvent, loadShortcuts)
})
</script>
