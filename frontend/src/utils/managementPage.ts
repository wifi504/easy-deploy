import { ref, shallowRef } from 'vue'

export const managementPageSizes = [10, 50, 100] as const
export type ManagementPageSize = typeof managementPageSizes[number]
export const defaultManagementPageSize = managementPageSizes[0]

export interface ManagementPage<T> {
  items: T[]
  page: number
  pageSize: ManagementPageSize
  hasNext: boolean
  total: number
  totalPages: number
}

export function useManagementPage<T, Page extends ManagementPage<T> = ManagementPage<T>>(fetchPage: (page: number, pageSize: ManagementPageSize) => Promise<Page & ManagementPage<T>>) {
  const pageSize = ref<ManagementPageSize>(defaultManagementPageSize)
  const result = shallowRef<ManagementPage<T>>({
    items: [],
    page: 1,
    pageSize: pageSize.value,
    hasNext: false,
    total: 0,
    totalPages: 0,
  })
  const loading = ref(false)
  const initialLoading = ref(true)
  let requestID = 0

  async function loadPage(page = result.value.page, size = pageSize.value) {
    const id = ++requestID
    if (size !== pageSize.value) {
      pageSize.value = size
      result.value = {
        items: [],
        page: 1,
        pageSize: size,
        hasNext: false,
        total: 0,
        totalPages: 0,
      }
    }
    loading.value = true
    try {
      let next = await fetchPage(page, size)
      if (id === requestID && page > 1 && !next.items.length) {
        next = await fetchPage(page - 1, size)
        if (id === requestID && next.page > 1 && !next.items.length)
          next = await fetchPage(1, size)
      }
      if (id === requestID) {
        result.value = next
        return next
      }
    }
    catch (cause) {
      if (id === requestID)
        throw cause
    }
    finally {
      if (id === requestID) {
        loading.value = false
        initialLoading.value = false
      }
    }
  }

  return {
    result,
    pageSize,
    loading,
    initialLoading,
    loadPage,
  }
}
