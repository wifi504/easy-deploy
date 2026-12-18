import { existsSync, readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { parseEnv } from 'node:util'
import tailwindcss from '@tailwindcss/vite'
import vue from '@vitejs/plugin-vue'
import { ArcoResolver } from 'unplugin-vue-components/resolvers'
import Components from 'unplugin-vue-components/vite'
import { defineConfig } from 'vite'

const envFile = new URL('./.env.local', import.meta.url)

function devProxyTarget() {
  const value = existsSync(envFile)
    ? parseEnv(readFileSync(envFile, 'utf8')).EASY_DEPLOY_DEV_API_TARGET
    : undefined
  if (!value) {
    console.warn('frontend/.env.local 未设置 EASY_DEPLOY_DEV_API_TARGET，开发环境的 API 代理未启用。')
    return undefined
  }

  const target = URL.canParse(value)
    ? new URL(value)
    : undefined
  if (!target || !['http:', 'https:'].includes(target.protocol)
    || target.username || target.password || target.pathname !== '/' || target.search || target.hash) {
    throw new Error('EASY_DEPLOY_DEV_API_TARGET 必须是 HTTP(S) 服务地址，可带端口，不带路径或凭据。')
  }
  return target.origin
}

export default defineConfig(({ command, isPreview }) => {
  const target = command === 'serve' && !isPreview
    ? devProxyTarget()
    : undefined
  return {
    server: {
      host: 'localhost',
      port: 5201,
      strictPort: true,
      proxy: target
        ? {
            '^/api/v1(?:/|\\?|$)': { target, changeOrigin: true },
          }
        : undefined,
    },
    resolve: {
      alias: {
        '@': fileURLToPath(new URL('./src', import.meta.url)),
      },
    },
    plugins: [
      vue(),
      tailwindcss(),
      Components({
        dirs: ['src/components', 'src/layouts'],
        dts: 'src/components.d.ts',
        resolvers: [
          ArcoResolver(),
        ],
      }),
    ],
  }
})
