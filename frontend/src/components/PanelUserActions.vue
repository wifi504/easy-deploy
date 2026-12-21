<template>
  <div class="flex flex-wrap gap-1">
    <a-button type="secondary" size="mini" @click="$emit('edit')">
      <template #icon>
        <icon-edit />
      </template>
      编辑
    </a-button>
    <a-button type="secondary" size="mini" :status="enabled ? 'warning' : 'success'" @click="$emit('toggle')">
      <template #icon>
        <icon-poweroff />
      </template>
      {{ enabled ? '停用' : '启用' }}
    </a-button>
    <a-button type="secondary" size="mini" status="danger" :disabled="deleteDisabled" @click="$emit('delete')">
      <template #icon>
        <icon-delete />
      </template>
      删除
    </a-button>
  </div>
</template>

<script setup lang="ts">
import { IconDelete, IconEdit, IconPoweroff } from '@arco-design/web-vue/es/icon'

defineProps<{ enabled: boolean, deleteDisabled: boolean }>()
defineEmits<{ edit: [], toggle: [], delete: [] }>()
</script>
