<template>
  <app-modal
    :visible="conflicts.length > 0"
    title="处理同名文件"
    :ok-button-props="{ disabled: !strategy }"
    @cancel="finish()"
    @before-ok="finish(strategy)"
  >
    <div class="space-y-3">
      <p>目标位置有 {{ conflicts.length }} 项同名。请选择整批处理方式。</p>
      <p v-if="incompatible">
        同名项中文件和目录的类型不同，可以跳过或重命名。
      </p>
      <file-conflict-strategy v-model="strategy" :incompatible="incompatible" />
    </div>
  </app-modal>
</template>

<script setup lang="ts">
import type { FileConflict, FileConflictStrategy } from '@/utils/fileConflicts'
import { computed, onBeforeUnmount, ref } from 'vue'

const conflicts = ref<FileConflict[]>([])
const strategy = ref<FileConflictStrategy>()
const incompatible = computed(() => conflicts.value.some(item => item.kind === 'incompatible'))
let pending: ((value: FileConflictStrategy | undefined) => void) | undefined

function finish(value?: FileConflictStrategy) {
  pending?.(value)
  pending = undefined
  conflicts.value = []
  strategy.value = undefined
}

function choose(items: FileConflict[]) {
  if (!items.length)
    return Promise.resolve<FileConflictStrategy>('skip')
  finish()
  conflicts.value = items
  return new Promise<FileConflictStrategy | undefined>((resolve) => {
    pending = resolve
  })
}

onBeforeUnmount(() => finish())
defineExpose({ choose })
</script>
