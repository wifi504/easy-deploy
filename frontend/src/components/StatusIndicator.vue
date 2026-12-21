<template>
  <a-badge :color="colors[tone]" :text="label" :dot-style="dotStyle" />
</template>

<script setup lang="ts">
withDefaults(defineProps<{ label: string, tone?: 'green' | 'orange' | 'blue' | 'red' | 'gray' }>(), {
  tone: 'gray',
})

const colors = {
  green: 'rgb(var(--success-6))',
  orange: 'rgb(var(--warning-6))',
  blue: 'rgb(var(--primary-6))',
  red: 'rgb(var(--danger-6))',
  gray: 'var(--color-text-3)',
}

const dotStyle = { width: '7px', height: '7px' }
</script>
