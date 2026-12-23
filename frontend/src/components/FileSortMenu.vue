<template>
  <a-dropdown trigger="click" @select="setOrder">
    <button type="button" class="inline-flex cursor-pointer items-center whitespace-nowrap border-0 bg-transparent p-0 [font:inherit] text-inherit hover:underline" :aria-label="`${label}排序，当前${labels[order]}`">
      {{ label }}
      <icon-arrow-up v-if="order === 'asc'" class="ml-1" />
      <icon-arrow-down v-else-if="order === 'desc'" class="ml-1" />
      <icon-sort v-else class="ml-1" />
    </button>
    <template #content>
      <a-doption v-for="(text, value) in labels" :key="value" :value="value">
        <template #icon>
          <icon-check v-if="value === order" />
        </template>
        {{ text }}
      </a-doption>
    </template>
  </a-dropdown>
</template>

<script setup lang="ts">
import { IconArrowDown, IconArrowUp, IconCheck, IconSort } from '@arco-design/web-vue/es/icon'

defineProps<{ label: string }>()
const order = defineModel<'asc' | 'desc' | 'none'>({ required: true })
const labels = { asc: '升序', desc: '降序', none: '不启用' }

function setOrder(value: unknown) {
  if (value === 'asc' || value === 'desc' || value === 'none')
    order.value = value
}
</script>
