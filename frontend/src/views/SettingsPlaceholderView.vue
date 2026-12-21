<template>
  <h1 class="m-0 text-2xl font-semibold">
    {{ title }}
  </h1>
</template>

<script setup lang="ts">
defineProps<{ title: string }>()
</script>
