<template>
  <a-tooltip :content="label">
    <button
      type="button"
      class="@container relative block h-11 w-full min-w-0 cursor-pointer overflow-hidden rounded-sm border-0 p-0 text-xs text-[var(--color-text-1)] [clip-path:inset(0_round_4px)] focus-visible:ring-2 focus-visible:ring-[rgb(var(--primary-6))] focus-visible:ring-inset"
      :class="selected ? 'bg-[var(--color-primary-light-3)]' : 'bg-[var(--color-primary-light-1)]'"
      :aria-label="label"
      :aria-pressed="selected"
      @click="$emit('select')"
    >
      <span v-if="usedPercent !== undefined" aria-hidden="true" class="absolute inset-y-0 left-0 bg-[rgb(var(--primary-6))]/35" :style="{ width: `${usedPercent}%` }" />
      <span class="relative hidden truncate px-1 @min-[2.5rem]:block">{{ name }}</span>
      <span v-if="usageText" class="relative hidden truncate px-1 @min-[7rem]:block">{{ usageText }}</span>
    </button>
  </a-tooltip>
</template>

<script setup lang="ts">
defineProps<{
  label: string
  name: string
  selected: boolean
  usedPercent?: number
  usageText?: string
}>()

defineEmits<{ select: [] }>()
</script>
