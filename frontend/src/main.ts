import { createPinia } from 'pinia'
import { createApp } from 'vue'
import App from '@/App.vue'
import { router } from '@/router'
import '@arco-design/web-vue/es/style/index.css'
import '@fontsource-variable/inter'
import '@fontsource-variable/jetbrains-mono'
import '@/styles.css'

createApp(App).use(createPinia()).use(router).mount('#app')
