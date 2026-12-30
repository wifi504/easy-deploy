<template>
  <a-radio-group :model-value="modelValue" aria-label="同名处理" @change="change">
    <a-radio value="overwrite" :disabled="incompatible">
      覆盖
    </a-radio>
    <a-radio value="skip">
      跳过
    </a-radio>
    <a-radio value="rename">
      重命名
    </a-radio>
  </a-radio-group>
</template>

<script setup lang="ts">
import type { FileConflictStrategy } from '@/utils/fileConflicts'

defineProps<{ modelValue?: FileConflictStrategy, incompatible?: boolean }>()
const emit = defineEmits<{ 'update:modelValue': [strategy: FileConflictStrategy] }>()

function change(value: unknown) {
  if (value === 'overwrite' || value === 'skip' || value === 'rename')
    emit('update:modelValue', value)
}
</script>
