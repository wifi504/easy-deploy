<template>
  <div class="flex h-dvh flex-col overflow-hidden bg-canvas">
    <header class="flex min-h-14 shrink-0 flex-wrap items-center justify-between gap-x-2 border-0 border-b border-solid border-divider bg-surface px-3 py-1 sm:px-6">
      <div class="flex min-w-0 items-center gap-2">
        <a-button type="text" class="lg:hidden!" aria-label="打开左侧导航" :aria-expanded="navigationOpen" @click="navigationOpen = true">
          <template #icon>
            <icon-menu />
          </template>
        </a-button>
        <router-link
          :to="{ name: 'dashboard' }"
          class="flex min-h-10 min-w-0 items-center gap-2 rounded px-1 text-inherit no-underline hover:bg-[var(--color-fill-2)] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[rgb(var(--primary-6))]"
          aria-label="Easy Deploy，返回 Dashboard"
        >
          <img :src="logoUrl" alt="" width="32" height="32" class="shrink-0">
          <span class="text-base font-semibold">Easy Deploy</span>
          <a-tag v-if="version" size="small">
            {{ version }}
          </a-tag>
        </router-link>
      </div>
      <div class="flex min-w-0 items-center gap-3">
        <background-tasks :compact="compactHeader" :trigger-target="drawerTaskTarget" />
        <div class="hidden items-center gap-3 lg:flex">
          <theme-switcher />
          <panel-user-menu :username="username" @logout="$emit('logout')" />
        </div>
      </div>
    </header>
    <div class="flex min-h-0 min-w-0 flex-1">
      <aside class="hidden w-56 shrink-0 bg-surface [--color-menu-light-bg:var(--color-bg-1)] lg:block">
        <a-scrollbar outer-class="h-full" class="h-full overflow-auto">
          <app-navigation />
        </a-scrollbar>
      </aside>
      <a-scrollbar outer-class="min-h-0 min-w-0 flex-1" class="h-full overflow-y-auto" tabindex="0" role="region" aria-label="页面内容">
        <main class="min-w-0 px-3 py-5 sm:px-6 sm:py-8">
          <div class="@container mx-auto w-full max-w-5xl min-w-0 2xl:max-w-7xl min-[120rem]:max-w-[96rem]">
            <slot />
          </div>
        </main>
      </a-scrollbar>
    </div>
    <app-drawer v-model:visible="navigationOpen" placement="left" width="min(18rem, 85vw)" title="Easy Deploy" :body-style="{ padding: 0, overflow: 'hidden' }">
      <a-scrollbar outer-class="h-full" class="h-full overflow-auto">
        <app-navigation
          class="pt-2 [--color-menu-light-bg:transparent] [&_.arco-menu-item]:px-2!"
          @navigate="navigationOpen = false"
        />
      </a-scrollbar>
      <template #footer>
        <div class="flex min-w-0 items-center justify-between gap-1 text-left">
          <div class="flex items-center gap-1">
            <div ref="drawerTaskTarget" />
            <theme-switcher position="tl" />
          </div>
          <panel-user-menu :username="username" position="tr" @navigate="navigationOpen = false" @logout="$emit('logout')" />
        </div>
      </template>
    </app-drawer>
  </div>
</template>

<script setup lang="ts">
import { IconMenu } from '@arco-design/web-vue/es/icon'
import { onBeforeUnmount, onMounted, ref, useTemplateRef } from 'vue'
import BackgroundTasks from '../components/BackgroundTasks.vue'

defineProps<{ username: string, version?: string }>()
defineEmits<{ logout: [] }>()

const navigationOpen = ref(false)
const drawerTaskTarget = useTemplateRef<HTMLDivElement>('drawerTaskTarget')
const desktop = window.matchMedia('(min-width: 64rem)')
const compactHeader = ref(!desktop.matches)
function updateHeader(event: MediaQueryListEvent) {
  compactHeader.value = !event.matches
}
onMounted(() => desktop.addEventListener('change', updateHeader))
onBeforeUnmount(() => desktop.removeEventListener('change', updateHeader))
const logoUrl = `${import.meta.env.BASE_URL}logo.svg`
</script>
