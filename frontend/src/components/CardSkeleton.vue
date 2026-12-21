<template>
  <div aria-hidden="true" class="min-w-0 rounded-md border border-solid border-divider p-3">
    <a-skeleton animation class="motion-reduce:[&_*]:animate-none!">
      <a-skeleton-line :rows="widths.length" :widths="widths" :line-height="16" :line-spacing="8" />
    </a-skeleton>
  </div>
</template>

<script setup lang="ts">
withDefaults(defineProps<{ widths?: string[] }>(), {
  widths: () => ['42%', '66%'],
})
</script>
