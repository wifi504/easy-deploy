<template>
  <a-form-item label="限速（Mbps）">
    <a-input-number v-model="limit" :min="0.001" :max="100000" :precision="3" placeholder="留空不限速" class="w-full" />
    <template v-if="limit" #extra>
      约 {{ Number((limit / 8).toFixed(6)) }} MB/s
    </template>
  </a-form-item>
</template>

<script setup lang="ts">
const limit = defineModel<number>()
</script>
