<template>
  <a-scrollbar
    outer-class="isolate w-full overflow-hidden rounded-[var(--border-radius-small)] border border-solid border-transparent bg-[var(--color-fill-2)] focus-within:border-[rgb(var(--primary-6))]"
    class="h-[206px] overflow-y-auto"
    disable-horizontal
  >
    <a-textarea
      v-model="value"
      class="block! border-0! bg-transparent! [&_textarea]:resize-none"
      :auto-size="{ minRows: 9 }"
      :max-length="maxLength"
    />
  </a-scrollbar>
</template>

<script setup lang="ts">
defineProps<{ maxLength: number }>()
const value = defineModel<string>({ required: true })
</script>
