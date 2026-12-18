<template>
  <a-dropdown trigger="click" position="br" @select="setTheme">
    <a-button type="text" aria-label="切换主题" :title="`主题：${labels[theme]}`">
      <template #icon>
        <component :is="icons[theme]" />
      </template>
    </a-button>
    <template #content>
      <a-doption v-for="(label, mode) in labels" :key="mode" :value="mode">
        <template #icon>
          <component :is="icons[mode]" />
        </template>
        {{ label }}
        <icon-check v-if="theme === mode" class="ml-3" />
      </a-doption>
    </template>
  </a-dropdown>
</template>

<script setup lang="ts">
import { IconCheck, IconComputer, IconMoon, IconSun } from '@arco-design/web-vue/es/icon'
import { setTheme, theme } from '@/stores/theme'

const labels = { system: '跟随系统', light: '浅色', dark: '深色' }
const icons = { system: IconComputer, light: IconSun, dark: IconMoon }
</script>
