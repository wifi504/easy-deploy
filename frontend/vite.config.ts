import { existsSync, readFileSync } from 'node:fs'
import { Agent } from 'node:https'
import { createRequire } from 'node:module'
import { fileURLToPath } from 'node:url'
import { parseEnv } from 'node:util'
import tailwindcss from '@tailwindcss/vite'
import vue from '@vitejs/plugin-vue'
import * as linguist from 'linguist-languages'
import { ArcoResolver } from 'unplugin-vue-components/resolvers'
import Components from 'unplugin-vue-components/vite'
import { defineConfig } from 'vite'

const envFile = new URL('./.env.local', import.meta.url)
const monacoLocale = '\0virtual:monaco-zh-cn'
const languageMetadata = '\0virtual:language-metadata'
const require = createRequire(import.meta.url)

function devProxyOptions() {
  const env = existsSync(envFile)
    ? parseEnv(readFileSync(envFile, 'utf8'))
    : undefined
  const value = env?.EASY_DEPLOY_DEV_API_TARGET
  if (!value) {
    console.warn('frontend/.env.local 未设置 EASY_DEPLOY_DEV_API_TARGET，开发环境的 API 代理未启用。')
    return undefined
  }

  const target = URL.canParse(value)
    ? new URL(value)
    : undefined
  if (!target || target.protocol !== 'https:'
    || target.username || target.password || target.pathname !== '/' || target.search || target.hash) {
    throw new Error('EASY_DEPLOY_DEV_API_TARGET 必须是 HTTPS 服务地址，可带端口，不带路径或凭据。')
  }
  const skipTLSVerify = env?.EASY_DEPLOY_DEV_SKIP_TLS_VERIFY === 'true'
  const caFile = env?.EASY_DEPLOY_DEV_API_CA_FILE
  return {
    target: target.origin,
    secure: !skipTLSVerify,
    agent: !skipTLSVerify && caFile
      ? new Agent({
          ca: readFileSync(caFile),
        })
      : undefined,
  }
}

export default defineConfig(({ command, isPreview }) => {
  const proxy = command === 'serve' && !isPreview
    ? devProxyOptions()
    : undefined
  return {
    optimizeDeps: {
      include: ['highlight.js', 'vscode-oniguruma', 'vscode-textmate'],
    },
    server: {
      host: 'localhost',
      port: 5201,
      strictPort: true,
      proxy: proxy
        ? {
            '^/api/v1/terminal/socket(?:\\?|$)': {
              ...proxy,
              ws: true,
              changeOrigin: true,
              configure(server) {
                server.on('proxyReqWs', (request, incoming) => {
                  if (incoming.headers.host !== 'localhost:5201' || incoming.headers.origin !== 'http://localhost:5201') {
                    request.destroy()
                    return
                  }
                  request.setHeader('Origin', proxy.target)
                })
              },
            },
            '^/api/v1(?:/|\\?|$)': proxy,
          }
        : undefined,
    },
    resolve: {
      alias: {
        '@': fileURLToPath(new URL('./src', import.meta.url)),
      },
    },
    plugins: [
      {
        name: 'language-metadata',
        resolveId: id => id === 'virtual:language-metadata'
          ? languageMetadata
          : undefined,
        load: id => id === languageMetadata
          ? `export default ${JSON.stringify(Object.values(linguist))}`
          : undefined,
      },
      {
        name: 'monaco-zh-cn',
        resolveId: id => id === 'virtual:monaco-zh-cn'
          ? monacoLocale
          : undefined,
        load(id) {
          if (id === monacoLocale) {
            const source = readFileSync(require.resolve('monaco-editor/min/vs/nls.messages.zh-cn.js.js'), 'utf8')
            return `const define = (_id, initialize) => initialize();\n${source}`
          }
        },
      },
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
