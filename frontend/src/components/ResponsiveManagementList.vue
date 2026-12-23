<template>
  <div class="@container box-border w-full min-w-0" :aria-busy="loading || initialLoading">
    <div v-if="!cardsOnly" ref="tableViewport" class="hidden min-w-0" :class="wide ? '@min-[60rem]:block' : '@min-[50rem]:block'">
      <a-scrollbar class="overflow-auto">
        <slot name="table" />
      </a-scrollbar>
    </div>
    <div class="min-w-0" :class="cardsOnly ? undefined : wide ? '@min-[60rem]:hidden' : '@min-[50rem]:hidden'">
      <div v-if="initialLoading" class="grid gap-3" :class="{ '@min-[38rem]:grid-cols-2': !singleColumn }">
        <card-skeleton v-for="index in 2" :key="index" :widths="cardSkeletonWidths" :class="cardSkeletonClass" />
      </div>
      <a-spin v-else :loading="loading" class="block! w-full">
        <slot name="cards" />
      </a-spin>
    </div>
    <footer v-if="!initialLoading && (total > 0 || canNavigate || showPageSize)" class="mt-4 flex flex-wrap items-center justify-between gap-3 text-sm">
      <span v-if="total > 0" aria-live="polite" class="text-[var(--color-text-2)] tabular-nums">
        共 {{ total }} 条 · 第 {{ page }} / {{ totalPages }} 页
      </span>
      <nav v-if="canNavigate || showPageSize" aria-label="列表分页" class="ml-auto flex items-center gap-2">
        <a-dropdown v-if="showPageSize" trigger="click" position="tr" popup-container="body" @select="changePageSize">
          <a-button type="outline" size="small" :disabled="loading" aria-label="每页条数" aria-haspopup="menu">
            <template #icon>
              <icon-down />
            </template>
            {{ pageSize }} 条 / 页
          </a-button>
          <template #content>
            <a-doption v-for="size in managementPageSizes" :key="size" :value="size">
              {{ size }} 条 / 页
            </a-doption>
          </template>
        </a-dropdown>
        <template v-if="canNavigate">
          <a-tooltip content="上一页">
            <span class="inline-flex [&>button:disabled]:pointer-events-none">
              <a-button type="outline" size="small" aria-label="上一页" :disabled="loading || page <= 1" @click="$emit('pageChange', page - 1)">
                <template #icon>
                  <icon-left />
                </template>
              </a-button>
            </span>
          </a-tooltip>
          <a-tooltip content="下一页">
            <span class="inline-flex [&>button:disabled]:pointer-events-none">
              <a-button type="outline" size="small" aria-label="下一页" :disabled="loading || !hasNext" @click="$emit('pageChange', page + 1)">
                <template #icon>
                  <icon-right />
                </template>
              </a-button>
            </span>
          </a-tooltip>
        </template>
      </nav>
    </footer>
  </div>
</template>

<script setup lang="ts">
import type { ManagementPageSize } from '@/utils/managementPage'
import { IconDown, IconLeft, IconRight } from '@arco-design/web-vue/es/icon'
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { defaultManagementPageSize, managementPageSizes } from '@/utils/managementPage'

const props = defineProps<{ page: number, pageSize: ManagementPageSize, hasNext: boolean, total: number, totalPages: number, loading?: boolean, initialLoading?: boolean, wide?: boolean, cardsOnly?: boolean, singleColumn?: boolean, cardSkeletonWidths?: string[], cardSkeletonClass?: string }>()
const emit = defineEmits<{ pageChange: [page: number], pageSizeChange: [size: ManagementPageSize] }>()
const tableViewport = ref<HTMLElement | null>(null)
const tableMode = ref(false)
const canNavigate = computed(() => props.page > 1 || props.hasNext)
const showPageSize = computed(() => tableMode.value && (canNavigate.value || props.pageSize !== defaultManagementPageSize))
let observer: ResizeObserver | undefined

onMounted(() => {
  const table = tableViewport.value
  if (!table)
    return
  observer = new ResizeObserver(() => {
    tableMode.value = table.offsetWidth > 0
  })
  observer.observe(table)
  tableMode.value = table.offsetWidth > 0
})
onBeforeUnmount(() => observer?.disconnect())

watch([
  tableMode,
  () => props.pageSize,
], ([isTable, size]) => {
  if (!isTable && size !== defaultManagementPageSize)
    emit('pageSizeChange', defaultManagementPageSize)
})

function changePageSize(value: unknown) {
  const size = managementPageSizes.find(option => option === value)
  if (size !== undefined && size !== props.pageSize && tableMode.value)
    emit('pageSizeChange', size)
}
</script>
