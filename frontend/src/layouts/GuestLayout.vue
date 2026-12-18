<template>
  <div class="relative h-dvh bg-canvas">
    <a-scrollbar outer-class="h-full" class="h-full overflow-auto">
      <main class="box-border flex min-h-full flex-col items-center px-4 pt-16 pb-8">
        <div class="my-auto flex w-full justify-center">
          <slot />
        </div>
      </main>
    </a-scrollbar>
    <div class="absolute top-3 right-4 z-10">
      <theme-switcher />
    </div>
  </div>
</template>
