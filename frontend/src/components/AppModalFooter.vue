<template>
  <div class="flex w-full flex-wrap items-center gap-3">
    <div v-if="$slots.leading" class="min-w-0">
      <slot name="leading" />
    </div>
    <div class="ml-auto flex flex-wrap items-center justify-end gap-2">
      <slot />
    </div>
  </div>
</template>
