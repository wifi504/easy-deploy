<template>
  <pre class="m-0 min-w-0 whitespace-pre-wrap rounded-md border border-solid border-divider bg-[var(--log-background)] px-3 py-2 font-mono text-sm text-[var(--color-text-1)] [overflow-wrap:anywhere]" :aria-label="label"><code>{{ text }}</code></pre>
</template>

<script setup lang="ts">
defineProps<{ text: string, label?: string }>()
</script>
