import { defineStore } from 'pinia'
import { computed, onScopeDispose, ref, watchEffect } from 'vue'

type Theme = 'system' | 'light' | 'dark'

const storageKey = 'easy-deploy-theme'

function readTheme(): Theme {
  try {
    const saved = localStorage.getItem(storageKey)
    if (saved === 'light' || saved === 'dark')
      return saved
  }
  catch {
    // 浏览器禁用存储时仍可跟随系统主题。
  }
  return 'system'
}

export const useThemeStore = defineStore('theme', () => {
  const theme = ref<Theme>(readTheme())
  const systemTheme = window.matchMedia('(prefers-color-scheme: dark)')
  const systemDark = ref(systemTheme.matches)
  const dark = computed(() => theme.value === 'dark' || (theme.value === 'system' && systemDark.value))

  function setTheme(value: unknown) {
    if (value !== 'system' && value !== 'light' && value !== 'dark')
      return
    theme.value = value
    try {
      localStorage.setItem(storageKey, value)
    }
    catch {
      // 无法保存偏好时仍应用本次选择。
    }
  }

  function syncSystemTheme(event: MediaQueryListEvent) {
    systemDark.value = event.matches
  }
  systemTheme.addEventListener('change', syncSystemTheme)
  onScopeDispose(() => systemTheme.removeEventListener('change', syncSystemTheme))

  watchEffect(() => {
    if (dark.value)
      document.body.setAttribute('arco-theme', 'dark')
    else
      document.body.removeAttribute('arco-theme')
    document.documentElement.style.colorScheme = dark.value ? 'dark' : 'light'
  })

  return { theme, dark, setTheme }
})
