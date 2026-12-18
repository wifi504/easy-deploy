import { ref, watchEffect } from 'vue'

type Theme = 'system' | 'light' | 'dark'

const storageKey = 'easy-deploy-theme'
const systemTheme = window.matchMedia('(prefers-color-scheme: dark)')
const systemDark = ref(systemTheme.matches)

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

export const theme = ref<Theme>(readTheme())

export function setTheme(value: unknown) {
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

systemTheme.addEventListener('change', (event) => {
  systemDark.value = event.matches
})

watchEffect(() => {
  const dark = theme.value === 'dark' || (theme.value === 'system' && systemDark.value)
  if (dark)
    document.body.setAttribute('arco-theme', 'dark')
  else
    document.body.removeAttribute('arco-theme')
  document.documentElement.style.colorScheme = dark ? 'dark' : 'light'
})
