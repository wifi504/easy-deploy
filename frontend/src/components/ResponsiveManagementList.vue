<template>
  <div class="@container w-full min-w-0">
    <div ref="tableViewport" class="hidden min-w-0" :class="wide ? '@min-[60rem]:block' : '@min-[50rem]:block'">
      <a-scrollbar class="overflow-auto">
        <slot name="table" />
      </a-scrollbar>
    </div>
    <div class="min-w-0" :class="wide ? '@min-[60rem]:hidden' : '@min-[50rem]:hidden'">
      <a-spin :loading="loading" class="block! w-full">
        <slot name="cards" />
      </a-spin>
    </div>
    <nav v-if="canNavigate || showPageSize" aria-label="列表分页" class="mt-4 flex flex-wrap items-center justify-end gap-2">
      <a-select
        v-if="showPageSize"
        :model-value="pageSize"
        :disabled="loading"
        class="w-28!"
        aria-label="每页条数"
        @change="changePageSize"
      >
        <a-option v-for="size in managementPageSizes" :key="size" :value="size">
          {{ size }} 条 / 页
        </a-option>
      </a-select>
      <template v-if="canNavigate">
        <a-button :disabled="loading || page <= 1" @click="$emit('pageChange', page - 1)">
          上一页
        </a-button>
        <span aria-live="polite">第 {{ page }} 页</span>
        <a-button :disabled="loading || !hasNext" @click="$emit('pageChange', page + 1)">
          下一页
        </a-button>
      </template>
    </nav>
  </div>
</template>

<script setup lang="ts">
import type { ManagementPageSize } from '@/utils/managementPage'
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { defaultManagementPageSize, managementPageSizes } from '@/utils/managementPage'

const props = defineProps<{ page: number, pageSize: ManagementPageSize, hasNext: boolean, loading?: boolean, wide?: boolean }>()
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
