<template>
  <div class="min-h-screen bg-canvas">
    <header class="bg-surface">
      <div class="mx-auto flex min-h-14 max-w-7xl items-center gap-2 px-4 sm:px-6">
        <img :src="logoUrl" alt="" width="32" height="32">
        <span class="text-base font-semibold">Easy Deploy</span>
      </div>
      <hr class="m-0 border-0 border-t border-solid border-divider">
    </header>
    <main class="mx-auto max-w-7xl px-4 py-6 sm:px-6 sm:py-8">
      <slot />
    </main>
  </div>
</template>

<script setup lang="ts">
const logoUrl = `${import.meta.env.BASE_URL}logo.svg`
</script>
