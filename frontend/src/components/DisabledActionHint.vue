<template>
  <a-tooltip v-if="reason" :content="reason">
    <span class="inline-flex" tabindex="0">
      <slot />
    </span>
  </a-tooltip>
  <slot v-else />
</template>

<script setup lang="ts">
defineProps<{ reason?: string }>()
</script>
