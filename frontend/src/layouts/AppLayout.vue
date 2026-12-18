<template>
  <div class="flex h-dvh flex-col overflow-hidden bg-canvas">
    <header class="flex min-h-14 shrink-0 flex-wrap items-center justify-between gap-x-2 border-0 border-b border-solid border-divider bg-surface px-3 py-1 sm:px-6">
      <div class="flex min-w-0 items-center gap-2">
        <a-button type="text" class="lg:hidden!" aria-label="打开左侧导航" :aria-expanded="navigationOpen" @click="navigationOpen = true">
          <template #icon>
            <icon-menu />
          </template>
        </a-button>
        <img :src="logoUrl" alt="" width="32" height="32" class="shrink-0">
        <span class="text-base font-semibold">Easy Deploy</span>
        <a-tag v-if="version" size="small">
          {{ version }}
        </a-tag>
      </div>
      <div class="hidden min-w-0 items-center gap-3 lg:flex">
        <theme-switcher />
        <span class="max-w-24 truncate" :title="username">{{ username }}</span>
        <a-button type="text" @click="$emit('logout')">
          退出登录
        </a-button>
      </div>
    </header>
    <div class="flex min-h-0 min-w-0 flex-1">
      <aside class="hidden w-56 shrink-0 bg-surface [--color-menu-light-bg:var(--color-bg-1)] lg:block">
        <a-scrollbar outer-class="h-full" class="h-full overflow-auto">
          <app-navigation />
        </a-scrollbar>
      </aside>
      <a-scrollbar outer-class="min-h-0 min-w-0 flex-1" class="h-full overflow-y-auto" tabindex="0" role="region" aria-label="页面内容">
        <main class="@container min-w-0 px-3 py-5 sm:px-6 sm:py-8">
          <slot />
        </main>
      </a-scrollbar>
    </div>
    <a-drawer v-model:visible="navigationOpen" placement="left" width="min(18rem, 85vw)" title="Easy Deploy" :body-style="{ padding: 0, overflow: 'hidden' }">
      <a-scrollbar outer-class="h-full" class="h-full overflow-auto">
        <app-navigation
          class="pt-2 [--color-menu-light-bg:transparent] [&_.arco-menu-item]:px-2!"
          @navigate="navigationOpen = false"
        />
      </a-scrollbar>
      <template #footer>
        <div class="flex min-w-0 items-center gap-1 text-left">
          <theme-switcher position="tl" />
          <span class="min-w-0 flex-1 truncate" :title="username">{{ username }}</span>
          <a-button type="text" class="shrink-0" @click="$emit('logout')">
            退出登录
          </a-button>
        </div>
      </template>
    </a-drawer>
  </div>
</template>

<script setup lang="ts">
import { IconMenu } from '@arco-design/web-vue/es/icon'
import { ref } from 'vue'

defineProps<{ username: string, version?: string }>()
defineEmits<{ logout: [] }>()

const navigationOpen = ref(false)
const logoUrl = `${import.meta.env.BASE_URL}logo.svg`
</script>
