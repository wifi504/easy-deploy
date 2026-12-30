<template>
  <section v-if="embedded" class="min-w-0">
    <div class="mb-3">
      <slot name="extra" />
    </div>
    <slot />
  </section>
  <a-card v-else :title="title">
    <template #extra>
      <slot name="extra" />
    </template>
    <slot />
  </a-card>
</template>

<script setup lang="ts">
defineProps<{ title: string, embedded: boolean }>()
</script>
