<template>
  <app-drawer
    :visible="true"
    title="文件搜索"
    :footer="false"
    :body-style="{ display: 'flex', flexDirection: 'column', overflow: 'hidden' }"
    @cancel="emit('close')"
  >
    <a-scrollbar outer-class="min-h-0 flex-1" class="h-full overflow-auto" disable-horizontal>
      <template v-if="!selected">
        <div class="mb-3">
          <a-button type="primary" size="small" @click="creating = true">
            <template #icon>
              <icon-plus />
            </template>
            新建搜索任务
          </a-button>
        </div>
        <a-alert v-if="error" type="error" class="mb-3">
          {{ error }}
        </a-alert>
        <responsive-management-list
          :page="result.page"
          :page-size="result.pageSize"
          :total="result.total"
          :total-pages="result.totalPages"
          :has-next="result.hasNext"
          :loading="loading"
          :initial-loading="initialLoading"
          cards-only
          single-column
          @page-change="load"
        >
          <template #cards>
            <div v-if="result.items.length" class="grid gap-3">
              <a-card v-for="record in result.items" :key="record.name" size="small">
                <div class="flex items-start justify-between gap-2">
                  <span class="min-w-0 font-medium wrap-anywhere">搜索目录 {{ record.directory }}</span>
                  <a-tag class="shrink-0" :color="stateLabels[record.state].color">
                    {{ stateLabels[record.state].text }}
                  </a-tag>
                </div>
                <dl class="mt-2 mb-0 grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-1 text-sm">
                  <dt class="text-[var(--color-text-2)]">
                    关键词
                  </dt>
                  <dd class="m-0 wrap-anywhere">
                    {{ record.keywords.join(' · ') }}
                  </dd>
                  <dt class="text-[var(--color-text-2)]">
                    开始时间
                  </dt>
                  <dd class="m-0">
                    {{ formatTime(record.startedAt) }}
                  </dd>
                  <dt class="text-[var(--color-text-2)]">
                    结束时间
                  </dt>
                  <dd class="m-0">
                    {{ formatTime(record.finishedAt) }}
                  </dd>
                  <dt class="text-[var(--color-text-2)]">
                    搜索耗时
                  </dt>
                  <dd class="m-0 tabular-nums">
                    {{ formatDuration(record.startedAt, record.finishedAt) }}
                  </dd>
                  <dt class="text-[var(--color-text-2)]">
                    区分大小写
                  </dt>
                  <dd class="m-0">
                    {{ record.ignoreCase ? '否' : '是' }}
                  </dd>
                  <dt class="text-[var(--color-text-2)]">
                    跳过数量
                  </dt>
                  <dd class="m-0 tabular-nums">
                    {{ record.skipped?.toLocaleString() ?? '—' }}
                  </dd>
                </dl>
                <div class="mt-3 flex flex-wrap gap-2 border-t border-[var(--color-border-2)] pt-2">
                  <a-button type="secondary" size="mini" @click="showDetails(record)">
                    <template #icon>
                      <icon-eye />
                    </template>
                    查看详情
                  </a-button>
                  <a-popconfirm content="删除这条搜索记录及对应的报告文件？" type="warning" @ok="remove(record.name)">
                    <a-button type="secondary" size="mini" status="danger" :loading="deleting === record.name" :disabled="!!deleting">
                      <template #icon>
                        <icon-delete />
                      </template>
                      删除
                    </a-button>
                  </a-popconfirm>
                </div>
              </a-card>
            </div>
            <a-empty v-else description="暂无搜索历史" />
          </template>
        </responsive-management-list>
      </template>
      <template v-else>
        <a-button size="small" @click="selected = undefined">
          <template #icon>
            <icon-left />
          </template>
          返回搜索历史
        </a-button>
        <h3 class="mt-3 mb-1 wrap-anywhere">
          {{ selected.directory }}
        </h3>
        <a-select
          v-if="matchedKeywords.length"
          v-model="filterKeywords"
          multiple
          allow-clear
          allow-search
          class="mb-3 w-full"
          placeholder="筛选命中关键词（同时包含所选词）"
          aria-label="筛选命中关键词"
          @change="loadDetail(1)"
        >
          <a-option v-for="keyword in matchedKeywords" :key="keyword" :value="keyword">
            {{ keyword }}
          </a-option>
        </a-select>
        <p v-if="detailSkipped !== undefined" class="mt-0 mb-3 text-sm text-[var(--color-text-2)]">
          命中 {{ detailMatched }}<span v-if="filterKeywords.length"> · 筛选后 {{ detail.total }}</span> · 跳过 {{ detailSkipped }}
        </p>
        <a-alert v-if="detailError" type="error" class="mb-3">
          {{ detailError }}
        </a-alert>
        <responsive-management-list
          :page="detail.page"
          :page-size="detail.pageSize"
          :total="detail.total"
          :total-pages="detail.totalPages"
          :has-next="detail.hasNext"
          :loading="detailLoading"
          :initial-loading="detailInitialLoading"
          cards-only
          single-column
          @page-change="loadDetail"
        >
          <template #cards>
            <ul v-if="!detailLoading && !detailError && detail.items.length" class="m-0 list-none p-0">
              <li v-for="row in detail.items" :key="row.path" class="border-b border-[var(--color-border-2)] py-2">
                <div class="flex items-center gap-1">
                  <button type="button" class="min-w-0 cursor-pointer border-0 bg-transparent p-0 text-left wrap-anywhere text-[rgb(var(--link-6))] hover:underline" @click="open(row)">
                    {{ row.path }}
                  </button>
                  <a-tooltip content="复制绝对路径">
                    <a-button type="text" size="mini" class="shrink-0" aria-label="复制绝对路径" @click="emit('copy', row.path)">
                      <template #icon>
                        <icon-copy />
                      </template>
                    </a-button>
                  </a-tooltip>
                </div>
                <div class="mt-1 text-sm wrap-anywhere text-[var(--color-text-2)]">
                  {{ row.keywords?.join(' · ') }}
                </div>
                <div class="mt-2 flex flex-wrap gap-2">
                  <a-button type="secondary" size="mini" @click="emit('locate', row.path)">
                    <template #icon>
                      <icon-folder />
                    </template>
                    在文件管理显示
                  </a-button>
                </div>
              </li>
            </ul>
            <a-empty v-else-if="!detailLoading && !detailError" description="没有命中文件" />
          </template>
        </responsive-management-list>
      </template>
    </a-scrollbar>
  </app-drawer>
  <file-search-dialog v-if="creating" :directory="directory" @close="creating = false" />
</template>

<script setup lang="ts">
import type { ManagementPage } from '@/utils/managementPage'
import { Message } from '@arco-design/web-vue'
import { IconCopy, IconDelete, IconEye, IconFolder, IconLeft, IconPlus } from '@arco-design/web-vue/es/icon'
import { onBeforeUnmount, onMounted, ref } from 'vue'
import FileSearchDialog from '@/components/FileSearchDialog.vue'
import { useManagementPage } from '@/utils/managementPage'

defineProps<{ directory: string }>()
const emit = defineEmits<{ close: [], open: [path: string, keywords: string[], matchCase: boolean], locate: [path: string], copy: [path: string] }>()

interface SearchReport {
  name: string
  taskId: string
  owner: number
  directory: string
  keywords: string[]
  startedAt: string
  finishedAt?: string
  skipped?: number
  state: 1 | 2 | 3
  ignoreCase: boolean
}

interface SearchReportRow {
  path: string
  keywords?: string[]
}

type SearchReportPage = ManagementPage<SearchReportRow> & { skipped: number, matched: number, matchedKeywords: string[] }

const stateLabels = {
  1: { text: '已完成', color: 'green' },
  2: { text: '已取消', color: 'gray' },
  3: { text: '失败', color: 'red' },
}
const creating = ref(false)
const error = ref('')
const deleting = ref('')
const selected = ref<SearchReport>()
const detailSkipped = ref<number>()
const detailMatched = ref(0)
const matchedKeywords = ref<string[]>([])
const filterKeywords = ref<string[]>([])
const detailError = ref('')
const endpoint = '/api/v1/files/search-reports'
const { result, loading, initialLoading, loadPage } = useManagementPage<SearchReport>(async (page, size) => {
  const response = await fetch(`${endpoint}?page=${page}&pageSize=${size}`)
  if (!response.ok)
    throw new Error('无法加载搜索历史')
  return await response.json() as ManagementPage<SearchReport>
})

function reportURL(name: string) {
  return `${endpoint}/${encodeURIComponent(name)}`
}

function formatTime(value?: string) {
  if (!value)
    return '—'
  const date = new Date(value)
  return Number.isNaN(date.getTime())
    ? '—'
    : date.toLocaleString()
}

function formatDuration(start: string, end?: string) {
  const elapsed = end
    ? Date.parse(end) - Date.parse(start)
    : Number.NaN
  if (!Number.isFinite(elapsed) || elapsed < 0)
    return '—'
  if (elapsed < 1000)
    return `${elapsed} 毫秒`
  const seconds = Math.floor(elapsed / 1000)
  const hours = Math.floor(seconds / 3600)
  const minutes = Math.floor(seconds / 60) % 60
  return [hours && `${hours} 小时`, minutes && `${minutes} 分`, `${seconds % 60} 秒`].filter(Boolean).join(' ')
}

const { result: detail, loading: detailLoading, initialLoading: detailInitialLoading, loadPage: loadDetailPage } = useManagementPage<SearchReportRow, SearchReportPage>(async (page, size) => {
  const record = selected.value!
  const query = new URLSearchParams({
    page: String(page),
    pageSize: String(size),
  })
  for (const keyword of filterKeywords.value)
    query.append('keywordIndex', String(record.keywords.indexOf(keyword)))
  const response = await fetch(`${reportURL(record.name)}?${query}`)
  if (!response.ok)
    throw new Error('无法读取搜索报告')
  return await response.json() as SearchReportPage
})

function showDetails(record: SearchReport) {
  selected.value = record
  detailSkipped.value = undefined
  matchedKeywords.value = []
  filterKeywords.value = []
  void loadDetail(1)
}

async function loadDetail(page: number) {
  detailError.value = ''
  try {
    const loaded = await loadDetailPage(page)
    if (loaded) {
      detailSkipped.value = loaded.skipped
      detailMatched.value = loaded.matched
      matchedKeywords.value = loaded.matchedKeywords ?? []
    }
  }
  catch {
    detailError.value = '无法读取搜索报告'
  }
}

function open(row: SearchReportRow) {
  const report = selected.value
  if (report)
    emit('open', row.path, row.keywords ?? report.keywords, !report.ignoreCase)
}

async function load(page = result.value.page) {
  error.value = ''
  try {
    await loadPage(page)
  }
  catch (cause) {
    error.value = cause instanceof Error
      ? cause.message
      : '无法加载搜索历史'
  }
}

async function remove(name: string) {
  if (deleting.value)
    return
  deleting.value = name
  error.value = ''
  try {
    const response = await fetch(reportURL(name), { method: 'DELETE' })
    if (!response.ok && response.status !== 404)
      throw new Error('无法删除搜索报告')
    if (response.ok)
      Message.success('已删除搜索记录')
    await load()
  }
  catch (cause) {
    error.value = cause instanceof Error
      ? cause.message
      : '无法删除搜索报告'
  }
  finally {
    deleting.value = ''
  }
}

function refresh() {
  void load(1)
}

onMounted(() => {
  refresh()
  window.addEventListener('easy-deploy:search-reports-updated', refresh)
})
onBeforeUnmount(() => window.removeEventListener('easy-deploy:search-reports-updated', refresh))
</script>
