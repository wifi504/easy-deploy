<template>
  <app-modal
    :visible="true"
    :title="resumeSaved && !batch ? '继续上传' : title"
    :ok-text="resumeSaved ? (recoveryFolder ? '选择原文件夹' : '选择原文件') : uploadLabel"
    :ok-button-props="{ disabled: scanning || !storageKey || (resumeSaved ? !recoveryFolder && !recoveryPaths.length : !picked.length) }"
    :closable="!batch"
    :esc-to-close="!batch"
    :mask-closable="false"
    @cancel="closeSelection"
    @before-ok="resumeSaved ? chooseRecovery() : start()"
  >
    <template v-if="!batch && resumeSaved">
      <template v-if="savedBatches.length">
        <a-select v-model="recoveryId" class="mb-3" aria-label="选择上传批次" @change="recoveryPaths = []">
          <a-option v-for="saved in savedBatches" :key="saved.key" :value="saved.key">
            {{ saved.data.directory }} · {{ saved.data.items.filter(item => item.status !== 'done').length }} 项待上传
          </a-option>
        </a-select>
        <p v-if="recoveryFolder" class="text-sm">
          请选择原文件夹，自动匹配待续传文件。
        </p>
        <a-scrollbar v-else class="max-h-[23rem] overflow-y-auto" disable-horizontal aria-label="未完成的文件">
          <a-checkbox-group v-model="recoveryPaths" direction="vertical">
            <a-checkbox v-for="item in recoveryItems" :key="item.path" :value="item.path" class="py-1">
              {{ item.path }} · {{ item.size === undefined ? '文件夹' : `${transferSize(item.offset)} / ${transferSize(item.size)}` }}
            </a-checkbox>
          </a-checkbox-group>
        </a-scrollbar>
      </template>
      <a-empty v-else-if="recoveryEmpty" description="没有可继续的上传任务" />
    </template>
    <template v-else-if="!batch">
      <a-form layout="vertical" :model="{ limit }">
        <a-form-item :label="mode === 'directory' ? '选择文件夹' : '选择文件'" required>
          <file-upload-dropzone v-model="picked" v-model:scanning="scanning" :mode="mode" />
        </a-form-item>
        <file-transfer-rate v-model="limit" />
      </a-form>
    </template>
    <template v-else>
      <div v-if="finished" class="mb-2 text-sm">
        已完成 {{ fileCount }} 个文件 · {{ transferSize(total) }}
      </div>
      <div v-if="needsFiles" class="mb-3">
        <p class="mt-0 text-sm">
          {{ mode === 'directory' ? '重新选择原文件夹以匹配待续传文件。' : '重新选择原文件，从已保存的位置继续。' }}
        </p>
        <file-upload-dropzone v-model="picked" v-model:scanning="scanning" :mode="batch.mode" :hide-file-list="folderPreflight" :disabled="matching" />
      </div>
      <p v-if="folderPreflight && picked.length" class="mb-2 text-sm" role="status">
        {{ matching ? '正在匹配文件…' : `已匹配 ${matchedPaths.size} 项 · 未匹配 ${unmatched.size} 项` }}
      </p>
      <a-scrollbar v-if="!folderPreflight || matchedPaths.size" class="max-h-[23rem] overflow-y-auto overscroll-contain" disable-horizontal aria-label="上传进度">
        <ul class="m-0 list-none divide-y divide-divider p-0">
          <li v-for="item in visibleItems" :key="item.path" class="py-2 text-sm">
            <div class="flex min-w-0 items-center gap-3">
              <file-name-text :name="item.path" />
              <a-tag size="small" :color="statusColors[item.status]">
                {{ folderPreflight ? '已匹配' : labels[item.status] }}
              </a-tag>
            </div>
            <template v-if="item.size !== undefined">
              <a-progress :percent="item.status === 'done' ? 1 : item.size ? Math.min(1, item.offset / item.size) : 0">
                <template #text="{ percent }">
                  {{ progressPercent.format(percent) }}
                </template>
              </a-progress>
              <div class="flex flex-wrap justify-between gap-x-2 text-xs text-[var(--color-text-2)]">
                <span>{{ transferSize(item.offset) }} / {{ transferSize(item.size) }}</span>
                <span v-if="item.status === 'uploading'">{{ transferSize(itemSpeeds.get(item.path) ?? 0) }}/s</span>
              </div>
            </template>
            <div v-if="item.error" class="mt-1 text-xs text-[rgb(var(--danger-6))]">
              {{ item.error }}
            </div>
          </li>
        </ul>
      </a-scrollbar>
      <div v-if="unmatched.size" class="mt-3 text-sm">
        <div class="font-medium">
          未匹配的文件（{{ unmatched.size }}）
        </div>
        <a-scrollbar class="max-h-32 overflow-y-auto" disable-horizontal>
          <ul class="m-0 list-none p-0">
            <li v-for="[path, reason] in unmatched" :key="path" class="py-1 break-all">
              {{ path }} · {{ reason }}
            </li>
          </ul>
        </a-scrollbar>
      </div>
    </template>
    <a-alert v-if="error" class="mt-3" type="error">
      {{ error }}
    </a-alert>
    <template v-if="batch || recoveryEmpty" #footer>
      <app-modal-footer v-if="recoveryEmpty">
        <a-button @click="closeSelection">
          关闭
        </a-button>
      </app-modal-footer>
      <app-modal-footer v-else>
        <template v-if="!finished" #leading>
          <div class="w-[min(24rem,70vw)] text-left text-xs">
            <a-progress :percent="batchProgress" status="normal" aria-label="总上传进度">
              <template #text="{ percent }">
                {{ progressPercent.format(percent) }}
              </template>
            </a-progress>
            <div>
              {{ transferSize(uploaded) }} / {{ transferSize(total) }}
              <span class="text-[var(--color-text-2)]"> · {{ transferSize(speed) }}/s</span>
            </div>
          </div>
        </template>
        <a-button v-if="finished" type="primary" @click="finishDialog">
          完成
        </a-button>
        <template v-else>
          <a-button v-if="running" :disabled="stopping" @click="pause">
            暂停
          </a-button>
          <a-button v-else type="primary" :disabled="stopping || scanning || (needsFiles && (folderPreflight ? !matchedPaths.size || matching : !picked.length))" @click="resume">
            继续上传
          </a-button>
          <a-button v-if="!running" :disabled="stopping || scanning || matching" @click="closePaused">
            稍后继续
          </a-button>
          <a-popconfirm content="确认取消上传并清理尚未完成的分片？" type="warning" :on-before-ok="cancel">
            <a-button status="danger" :disabled="stopping || matching">
              取消
            </a-button>
          </a-popconfirm>
        </template>
      </app-modal-footer>
    </template>
  </app-modal>
  <file-conflict-modal ref="upload-conflict-modal" />
</template>

<script setup lang="ts">
import type { FileConflict, FileConflictStrategy } from '@/utils/fileConflicts'
import { Message } from '@arco-design/web-vue'
import { computed, onBeforeUnmount, onMounted, reactive, ref, useTemplateRef, watch } from 'vue'
import { auth } from '@/utils/auth'
import { digestFilePart, fileFingerprint, transferEndpoint, transferRate, transferRequestId, transferResponse, transferSize, uploadPart, waitForTransfer } from '@/utils/fileTransfers'

type Mode = 'files' | 'directory'
type Status = 'queued' | 'uploading' | 'done' | 'failed'
interface UploadTarget {
  path: string
  target: string
  revision?: string
  existingDirectory?: boolean
  skipped?: boolean
}
interface Item {
  target?: string
  overwriteRevision?: string
  existingDirectory?: boolean
  path: string
  size?: number
  fingerprint?: string
  requestId?: string
  id?: string
  offset: number
  status: Status
  error?: string
}
interface Batch {
  id?: string
  mode: Mode
  directory: string
  rate: number
  items: Item[]
}

const props = defineProps<{ directory: string, mode: Mode, resumeSaved?: boolean }>()
const emit = defineEmits<{ close: [], changed: [] }>()
const progressPercent = new Intl.NumberFormat('zh-CN', { style: 'percent', maximumFractionDigits: 2 })
const batch = ref<Batch>()
const mode = computed(() => batch.value?.mode ?? props.mode)
const title = computed(() => mode.value === 'directory'
  ? '上传文件夹'
  : '上传文件')
const labels = {
  queued: '排队中',
  uploading: '上传中',
  done: '成功',
  failed: '失败',
}
const statusColors: Partial<Record<Status, string>> = {
  uploading: 'arcoblue',
  done: 'green',
  failed: 'red',
}
const picked = ref<{ path: string, file?: File }[]>([])
const scanning = ref(false)
const limit = ref<number>()
const error = ref('')
const running = ref(false)
const stopping = ref(false)
const needsFiles = ref(false)
const unmatched = reactive(new Map<string, string>())
const matching = ref(false)
const matchedPaths = ref(new Set<string>())
const folderPreflight = computed(() => needsFiles.value && mode.value === 'directory')
const itemSpeeds = reactive(new Map<string, number>())
const speed = ref(0)
const storageKey = ref('')
const activeKey = ref('')
const savedBatches = ref<{ key: string, data: Batch }[]>([])
const recoveryLoaded = ref(false)
const recoveryEmpty = computed(() => props.resumeSaved && !batch.value && recoveryLoaded.value && !savedBatches.value.length)
const recoveryId = ref<string>()
const recoveryPaths = ref<string[]>([])
const recoveryFolder = computed(() => savedBatches.value.find(saved => saved.key === recoveryId.value)?.data.mode === 'directory')
const recoveryItems = computed(() => {
  const items = savedBatches.value.find(saved => saved.key === recoveryId.value)?.data.items ?? []
  const unfinished = items.filter(item => item.status !== 'done')
  return unfinished.filter(item => item.size !== undefined || !unfinished.some(other => other.path.startsWith(`${item.path}/`)))
})
const files = new Map<string, File>()
const reselected = new Set<string>()
let userId: number | undefined
let worker: Promise<void> | undefined
let controller: AbortController | undefined
let disposed = false

const uploadLabel = computed(() => {
  const count = picked.value.filter(item => item.file).length
  return mode.value === 'directory' && count === 0
    ? '上传文件夹'
    : `上传 ${count} 个文件`
})
const statusOrder: Record<Status, number> = {
  failed: 0,
  uploading: 1,
  queued: 2,
  done: 3,
}
const displayedItems = computed(() => {
  const items = batch.value?.items.filter(item => !unmatched.has(item.path)) ?? []
  return items.sort((a, b) => statusOrder[a.status] - statusOrder[b.status])
})
const visibleItems = computed(() => folderPreflight.value
  ? displayedItems.value.filter(item => matchedPaths.value.has(item.path))
  : displayedItems.value)
const remaining = computed(() => displayedItems.value.filter(item => item.status !== 'done'))
const fileCount = computed(() => displayedItems.value.filter(item => item.size !== undefined).length)
const total = computed(() => displayedItems.value.reduce((sum, item) => sum + (item.size ?? 0), 0))
const uploaded = computed(() => displayedItems.value.reduce((sum, item) => sum + item.offset, 0))
const finished = computed(() => !!batch.value && !needsFiles.value && !remaining.value.length)
const batchProgress = computed(() => total.value
  ? Math.min(1, uploaded.value / total.value)
  : 0)

function persist(discard = false) {
  const active = batch.value
  if (!active || !activeKey.value)
    return
  const raw = localStorage.getItem(activeKey.value)
  const saved = raw
    ? JSON.parse(raw) as Batch
    : active
  const updated = new Map(active.items.map(item => [item.path, item]))
  const items = saved.items.flatMap((item) => {
    const current = updated.get(item.path)
    if (!current)
      return [item]
    return discard
      ? []
      : [current]
  })
  if (items.some(item => item.status !== 'done'))
    localStorage.setItem(activeKey.value, JSON.stringify({ ...active, items }))
  else
    localStorage.removeItem(activeKey.value)
}

function chooseRecovery() {
  const saved = savedBatches.value.find(candidate => candidate.key === recoveryId.value)
  if (!saved || (saved.data.mode !== 'directory' && !recoveryPaths.value.length))
    return false
  const selected = new Set(recoveryPaths.value)
  const items = saved.data.items.filter(item => item.status !== 'done' && (
    saved.data.mode === 'directory'
    || selected.has(item.path)
    || (item.size === undefined && recoveryPaths.value.some(path => path.startsWith(`${item.path}/`)))
  ))
  activeKey.value = saved.key
  batch.value = { ...saved.data, items }
  needsFiles.value = items.some(item => item.size !== undefined)
  error.value = ''
  return false
}

function closePaused() {
  persist()
  emit('close')
}

function closeSelection() {
  if (!batch.value && !scanning.value)
    emit('close')
}

const uploadConflictModal = useTemplateRef('upload-conflict-modal')

async function uploadPlan(items: Item[], strategy?: FileConflictStrategy, conflicts?: FileConflict[]) {
  const result = await transferResponse(await fetch('/api/v1/files/upload-plan', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({
      directory: props.directory,
      items: items.map(item => ({ path: item.path, directory: item.size === undefined })),
      strategy,
      conflicts,
    }),
  }))
  return result.json() as Promise<{ conflicts: FileConflict[], items: UploadTarget[] }>
}

async function start() {
  if (scanning.value || batch.value || !picked.value.length)
    return false
  let items: Item[] = []
  scanning.value = true
  try {
    for (const { path, file } of picked.value) {
      if (file)
        files.set(path, file)
      items.push({
        path,
        size: file?.size,
        fingerprint: file && await fileFingerprint(file),
        requestId: file && transferRequestId(),
        offset: 0,
        status: 'queued',
      })
    }
    if (disposed)
      return false
    const checked = await uploadPlan(items)
    const strategy = await uploadConflictModal.value?.choose(checked.conflicts)
    if (!strategy || disposed)
      return false
    const { items: targets } = checked.conflicts.length
      ? await uploadPlan(items, strategy, checked.conflicts)
      : checked
    const byPath = new Map(targets.map(item => [item.path, item]))
    const initialCount = items.length
    items = items.filter(item => !byPath.get(item.path)?.skipped)
    for (const item of items) {
      const target = byPath.get(item.path)
      item.target = target?.target
      item.overwriteRevision = target?.revision
      item.existingDirectory = target?.existingDirectory
    }
    const skipped = initialCount - items.length
    if (skipped)
      Message.warning(`已跳过 ${skipped} 项同名内容`)
    if (!items.length)
      return false
    items.sort((a, b) => a.path.split('/').length - b.path.split('/').length)
    batch.value = {
      id: transferRequestId(),
      mode: mode.value,
      directory: props.directory,
      rate: transferRate(limit.value),
      items,
    }
    activeKey.value = `${storageKey.value}.${batch.value.id}`
    persist()
    launch()
  }
  catch (cause) {
    batch.value = undefined
    error.value = describe(cause)
  }
  finally {
    scanning.value = false
  }
  return false
}

function describe(cause: unknown) {
  return cause instanceof Error
    ? cause.message
    : '上传失败'
}

function launch() {
  if (running.value || !batch.value)
    return
  const request = new AbortController()
  controller = request
  running.value = true
  worker = transferBatch(batch.value, request).finally(() => {
    running.value = false
    speed.value = 0
    itemSpeeds.clear()
  })
}

async function transferBatch(batch: Batch, request: AbortController) {
  const { signal } = request
  const chunkSize = batch.rate
    ? Math.max(1, Math.min(8 * 1024 ** 2, Math.floor(batch.rate / 4)))
    : 8 * 1024 ** 2
  const transmitted = new Map<string, number>()
  const sampled = new Map<string, number>()
  let batchBytesSent = 0
  let sampledBatchBytes = 0
  let sampledAt = performance.now()
  const sampleTimer = setInterval(() => {
    const now = performance.now()
    const elapsedSeconds = (now - sampledAt) / 1000
    speed.value = (batchBytesSent - sampledBatchBytes) / elapsedSeconds
    sampledBatchBytes = batchBytesSent
    for (const [path, bytes] of transmitted) {
      itemSpeeds.set(path, (bytes - (sampled.get(path) ?? 0)) / elapsedSeconds)
      sampled.set(path, bytes)
    }
    sampledAt = now
  }, 1000)
  class UploadTargetConflict extends Error {}
  async function checkTarget(response: Response) {
    if (response.status === 409 && response.headers.get('X-File-Conflict') === 'true')
      throw new UploadTargetConflict('目标文件已变化')
    return transferResponse(response)
  }

  const skippedDirectories = new Set<string>()
  let nextSend = 0
  function pace(bytes: number) {
    const now = performance.now()
    const sendAt = Math.max(now, nextSend)
    nextSend = sendAt + bytes / batch.rate * 1000
    return waitForTransfer(sendAt - now, signal)
  }

  async function transferItem(item: Item) {
    item.status = 'uploading'
    item.error = undefined
    try {
      if ([...skippedDirectories].some(directory => item.path.startsWith(`${directory}/`)))
        throw new UploadTargetConflict('父目录发生同名冲突')
      const path = item.target ?? `${batch.directory.replace(/\/$/, '')}/${item.path}`
      if (item.size === undefined && !item.existingDirectory) {
        await checkTarget(await fetch(`/api/v1/files/change?${new URLSearchParams({ path })}`, {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({
            action: item.target ? 'mkdir' : 'upload-directory',
          }),
          signal,
        }))
      }
      else if (item.size !== undefined) {
        const file = files.get(item.path)
        if (!file)
          throw new Error('请选择原文件继续上传')
        if (!item.id) {
          const response = await checkTarget(await fetch(transferEndpoint, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({
              kind: 'upload',
              path,
              size: item.size,
              requestId: item.requestId,
              batchId: batch.id,
              rate: batch.rate,
              overwriteRevision: item.overwriteRevision,
            }),
            signal,
          }))
          item.id = (await response.json()).id
          persist()
        }
        const url = `${transferEndpoint}/${encodeURIComponent(item.id!)}`
        const verify = reselected.has(item.path)
        const statusUrl = verify
          ? `${url}?verifyPrefix=1`
          : url
        const response = await transferResponse(await fetch(statusUrl, { signal }))
        const state = await response.json() as { offset: number, done: boolean, prefixDigest?: string }
        item.offset = state.offset
        if (!state.done) {
          if (verify && state.offset > 0 && await digestFilePart(file.slice(0, state.offset)) !== state.prefixDigest) {
            if (batch.mode === 'directory') {
              item.status = 'queued'
              unmatched.set(item.path, '已上传的分片与原文件不一致')
              persist()
              return
            }
            needsFiles.value = true
            throw new Error('已上传的分片与所选文件不一致，请重新选择原文件')
          }
          reselected.delete(item.path)
          while (item.offset < item.size) {
            signal.throwIfAborted()
            const offset = item.offset
            const part = file.slice(offset, offset + chunkSize)
            const digest = await digestFilePart(part)
            try {
              if (batch.rate)
                await pace(part.size)
              const sentBeforePart = transmitted.get(item.path) ?? 0
              let partBytesSent = 0
              function updatePartProgress(sent: number) {
                const next = Math.max(partBytesSent, Math.min(sent, part.size))
                batchBytesSent += next - partBytesSent
                partBytesSent = next
                transmitted.set(item.path, sentBeforePart + next)
                item.offset = offset + next
              }
              const result = await uploadPart(url, part, offset, digest, signal, updatePartProgress)
              updatePartProgress(part.size)
              item.offset = result.offset
              persist()
            }
            catch (cause) {
              item.offset = offset
              throw cause
            }
          }
          itemSpeeds.delete(item.path)
          await checkTarget(await fetch(`${url}/finish`, { method: 'POST', signal }))
        }
      }
      item.status = 'done'
      persist()
      emit('changed')
    }
    catch (cause) {
      if (cause instanceof UploadTargetConflict) {
        if (item.size === undefined)
          skippedDirectories.add(item.path)
        if (item.id) {
          const url = `${transferEndpoint}/${encodeURIComponent(item.id)}`
          await fetch(url, { method: 'DELETE', signal }).catch(() => undefined)
        }
        item.status = 'done'
        item.error = `已跳过：${cause.message}`
        Message.warning(`已跳过 ${item.path}`)
        persist()
        return
      }
      item.status = signal.aborted ? 'queued' : 'failed'
      item.error = signal.aborted
        ? undefined
        : describe(cause)
      persist()
      request.abort()
    }
    finally {
      transmitted.delete(item.path)
      sampled.delete(item.path)
      itemSpeeds.delete(item.path)
    }
  }

  try {
    const pending = batch.items.filter(item => item.status !== 'done' && !unmatched.has(item.path))
    for (const item of pending) {
      if (signal.aborted)
        return
      if (item.size === undefined)
        await transferItem(item)
    }

    const queue = pending.filter(item => item.size !== undefined)
    let next = 0
    async function uploadQueuedFiles() {
      while (!signal.aborted && next < queue.length)
        await transferItem(queue[next++]!)
    }
    const concurrency = Math.min(3, queue.length)
    await Promise.all(Array.from({ length: concurrency }, uploadQueuedFiles))
  }
  finally {
    clearInterval(sampleTimer)
  }
}

watch(picked, async (selection) => {
  if (!folderPreflight.value)
    return
  matchedPaths.value = new Set()
  unmatched.clear()
  error.value = ''
  if (!selection.length)
    return
  matching.value = true
  try {
    const selected = new Map(selection.map(item => [item.path, item.file]))
    const matches = new Set<string>()
    const misses = new Map<string, string>()
    for (const item of batch.value?.items ?? []) {
      if (disposed || picked.value !== selection)
        return
      if (item.status === 'done')
        continue
      const file = selected.get(item.path)
      if (!selected.has(item.path)) {
        misses.set(item.path, '原文件夹中未找到')
        continue
      }
      if (item.size !== undefined) {
        if (!file || file.size !== item.size || await fileFingerprint(file) !== item.fingerprint) {
          misses.set(item.path, '文件已变化')
          continue
        }
        files.set(item.path, file)
        reselected.add(item.path)
      }
      matches.add(item.path)
    }
    if (!disposed && picked.value === selection) {
      for (const [path, reason] of misses)
        unmatched.set(path, reason)
      matchedPaths.value = matches
    }
  }
  catch (cause) {
    error.value = describe(cause)
  }
  finally {
    matching.value = false
  }
})

async function resume() {
  if (folderPreflight.value) {
    if (matching.value || !matchedPaths.value.size)
      return
    needsFiles.value = false
    picked.value = []
    launch()
    return
  }
  if (needsFiles.value) {
    scanning.value = true
    error.value = ''
    try {
      const selected = new Map(picked.value.map(item => [item.path, item.file]))
      const pending = batch.value?.items.filter(item => item.status !== 'done') ?? []
      unmatched.clear()
      for (const item of pending) {
        if (item.size === undefined)
          continue
        const file = selected.get(item.path)
        if (!file || file.size !== item.size || await fileFingerprint(file) !== item.fingerprint)
          throw new Error(`请选择与原文件一致的「${item.path}」`)
        files.set(item.path, file)
        reselected.add(item.path)
      }
      needsFiles.value = false
      picked.value = []
    }
    catch (cause) {
      error.value = describe(cause)
      return
    }
    finally {
      scanning.value = false
    }
  }
  launch()
}

async function pause() {
  stopping.value = true
  controller?.abort()
  try {
    await worker
  }
  finally {
    stopping.value = false
  }
}

async function cancel() {
  await pause()
  stopping.value = true
  error.value = ''
  try {
    for (const item of batch.value?.items ?? []) {
      if (item.status === 'done')
        continue
      if (item.requestId) {
        const id = item.id ?? `${userId}-${item.requestId}`
        const url = `${transferEndpoint}/${encodeURIComponent(id)}`
        let response = await fetch(url, { method: 'DELETE' })
        for (let retry = 0; response.status === 409 && retry < 4; retry++) {
          await new Promise(resolve => setTimeout(resolve, 250))
          response = await fetch(url, { method: 'DELETE' })
        }
        if (response.status !== 404)
          await transferResponse(response)
        item.id = undefined
        item.offset = 0
      }
    }
    persist(true)
    emit('close')
    return true
  }
  catch (cause) {
    error.value = describe(cause)
    persist()
    return false
  }
  finally {
    stopping.value = false
  }
}

function finishDialog() {
  persist()
  emit('close')
}

onMounted(async () => {
  try {
    const { user } = await auth.status()
    if (!user || disposed)
      return
    userId = user.id
    storageKey.value = `easy-deploy.upload.v1.${user.id}`
    if (!props.resumeSaved)
      return
    const prefix = `${storageKey.value}.`
    for (const key of Object.keys(localStorage)) {
      if (key !== storageKey.value && !key.startsWith(prefix))
        continue
      const raw = localStorage.getItem(key)
      if (!raw)
        continue
      const data = JSON.parse(raw) as Batch
      if (!data.items.some(item => item.status !== 'done'))
        continue
      for (const item of data.items) {
        if (item.status === 'uploading')
          item.status = 'queued'
      }
      savedBatches.value.push({ key, data })
    }
    recoveryId.value = savedBatches.value[0]?.key
    recoveryLoaded.value = true
  }
  catch (cause) {
    error.value = describe(cause)
  }
})
onBeforeUnmount(() => {
  disposed = true
  controller?.abort()
})
</script>
