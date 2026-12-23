<template>
  <pre class="m-0 min-w-0 whitespace-pre-wrap rounded-md border border-solid border-divider bg-[var(--log-background)] px-3 py-2 font-mono text-sm text-[var(--color-text-1)] [overflow-wrap:anywhere]" :aria-label="label"><code><span v-for="(part, index) in parts" :key="index" :class="part.color">{{ part.value }}</span></code></pre>
</template>

<script setup lang="ts">
import { computed } from 'vue'

const props = defineProps<{ text: string, label?: string, language?: 'shell' }>()
const parts = computed(() => {
  if (props.language !== 'shell') {
    return [
      { value: props.text, color: '' },
    ]
  }

  let command = true
  return (props.text.match(/'[^']*'|"(?:\\.|[^"\\])*"|&&|\|\||[|;&]|\s+|[^\s|;&]+/g) ?? []).map((value) => {
    if (/^\s+$/.test(value)) {
      if (value.includes('\n'))
        command = true
      return { value, color: '' }
    }
    if (/^(?:&&|\|\||[|;&])$/.test(value)) {
      command = true
      return { value, color: 'text-[var(--color-text-2)]' }
    }
    let color = ''
    if (command)
      color = 'text-[var(--log-info)]'
    else if (/^-\D/.test(value))
      color = 'text-[rgb(var(--arcoblue-6))]'
    else if (/^\d+(?:\.\d+)?$/.test(value))
      color = 'text-[var(--log-warning)]'
    else if (/^(?:['"]|~?\/|\.{1,2}\/)/.test(value))
      color = 'text-[rgb(var(--success-6))]'
    command = value === 'sudo' && command
    return { value, color }
  })
})
</script>
