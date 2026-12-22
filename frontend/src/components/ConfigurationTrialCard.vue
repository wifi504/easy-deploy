<template>
  <a-card>
    <div class="flex flex-wrap items-center justify-between gap-4">
      <div class="min-w-0">
        <h2 class="m-0 flex flex-wrap items-center gap-x-3 gap-y-1 text-sm font-semibold">
          {{ title }}
          <status-indicator tone="orange" :label="`${new Date(deadline).toLocaleTimeString()} 自动回退`" />
        </h2>
        <p class="m-0 mt-1 text-sm text-[var(--color-text-2)]">
          {{ guidance }}
        </p>
      </div>
      <div class="ml-auto flex flex-wrap items-center gap-2">
        <a-button type="secondary" size="mini" status="warning" :loading="busy" @click="$emit('rollback')">
          <template #icon>
            <icon-undo />
          </template>
          立即回退
        </a-button>
        <a-button type="secondary" size="mini" status="success" :loading="busy" @click="$emit('confirm')">
          <template #icon>
            <icon-check />
          </template>
          确认保留
        </a-button>
      </div>
    </div>
    <a-alert v-if="error" type="error" class="mt-3">
      {{ error }}
    </a-alert>
  </a-card>
</template>

<script setup lang="ts">
import { IconCheck, IconUndo } from '@arco-design/web-vue/es/icon'

defineProps<{ title: string, deadline: string, guidance: string, busy?: boolean, error?: string }>()
defineEmits<{ confirm: [], rollback: [] }>()
</script>
