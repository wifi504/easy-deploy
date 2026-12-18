<template>
  <div class="flex h-dvh flex-col overflow-hidden bg-canvas">
    <header class="flex min-h-14 shrink-0 flex-wrap items-center justify-between gap-3 border-0 border-b border-solid border-divider bg-surface px-4 sm:px-6">
      <div class="flex items-center gap-2">
        <img :src="logoUrl" alt="" width="32" height="32">
        <span class="text-base font-semibold">Easy Deploy</span>
        <a-tag v-if="version" size="small">
          {{ version }}
        </a-tag>
      </div>
      <div class="flex items-center gap-3">
        <theme-switcher />
        <span>{{ username }}</span>
        <a-button type="text" @click="$emit('logout')">
          退出登录
        </a-button>
      </div>
    </header>
    <div class="flex min-h-0 flex-1 flex-col sm:flex-row">
      <aside class="bg-surface [--color-menu-light-bg:var(--color-bg-1)] sm:w-56 sm:shrink-0">
        <a-scrollbar outer-class="sm:h-full" class="max-h-[35dvh] overflow-auto sm:h-full sm:max-h-none">
          <nav aria-label="后台导航">
            <a-menu :selected-keys="['dashboard']" @menu-item-click="router.push({ name: 'dashboard' })">
              <a-menu-item key="dashboard">
                Dashboard
              </a-menu-item>
            </a-menu>
          </nav>
        </a-scrollbar>
      </aside>
      <a-scrollbar outer-class="min-h-0 min-w-0 flex-1" class="h-full overflow-auto" tabindex="0" role="region" aria-label="页面内容">
        <main class="px-4 py-6 sm:px-8 sm:py-8">
          <slot />
        </main>
      </a-scrollbar>
    </div>
  </div>
</template>

<script setup lang="ts">
import { useRouter } from 'vue-router'

defineProps<{ username: string, version?: string }>()
defineEmits<{ logout: [] }>()

const router = useRouter()
const logoUrl = `${import.meta.env.BASE_URL}logo.svg`
</script>
