<template>
  <guest-layout>
    <a-card class="box-border w-full min-w-0" :class="setup ? 'max-w-md' : 'max-w-sm'">
      <h1 class="m-0 mb-5 flex items-center justify-center gap-2 text-lg font-semibold sm:text-xl">
        <img :src="logoUrl" alt="" width="32" height="32" class="shrink-0">
        <span class="min-w-0 text-center">Easy Deploy {{ setup ? '创建首位管理员' : '登录' }}</span>
      </h1>
      <p v-if="setup" class="m-0 mb-5 text-sm text-[var(--color-text-2)]">
        创建账号后即可登录管理后台。
      </p>
      <a-form :model="form" layout="vertical" @submit-success="submit">
        <a-form-item field="username" label="用户名" :rules="[{ required: true, message: '请输入用户名' }]">
          <a-input v-model="form.username" autocomplete="username" :max-length="32" />
        </a-form-item>
        <a-form-item field="password" label="密码" :rules="[{ required: true, message: '请输入密码' }]">
          <a-input-password v-model="form.password" :autocomplete="setup ? 'new-password' : 'current-password'" :placeholder="setup ? '至少 12 个字符，最多 72 字节' : undefined" />
        </a-form-item>
        <a-form-item v-if="setup" field="confirmation" label="确认密码" :rules="[{ required: true, message: '请再次输入密码' }]">
          <a-input-password v-model="form.confirmation" autocomplete="new-password" />
        </a-form-item>
        <a-form-item v-if="setup" field="code" label="管理员初始化码" :rules="[{ required: true, message: '请输入管理员初始化码' }]">
          <a-input-password v-model="form.code" autocomplete="one-time-code" />
        </a-form-item>
        <a-alert v-if="setup" type="info" class="mb-5">
          <p class="m-0 mb-2">
            初始化码有效期为 15 分钟。过期后，在服务器终端运行以下命令重新生成。
          </p>
          <div class="flex items-center gap-2">
            <monaco-editor :model-value="renewCodeCommand" language="shell" label="重新生成初始化码命令" readonly height="5rem" />
            <a-button type="text" size="small" html-type="button" aria-label="复制命令" title="复制命令" @click="copyCommand(renewCodeCommand)">
              <template #icon>
                <icon-copy />
              </template>
            </a-button>
          </div>
          <p v-if="!hostIP" class="m-0 mt-2">
            请将「面板 IP」替换为安装时填写的 IP 地址。
          </p>
        </a-alert>
        <a-alert v-if="error" class="mb-4" type="error">
          {{ error }}
        </a-alert>
        <a-button type="primary" html-type="submit" long :loading="busy">
          {{ setup ? '创建用户' : '登录' }}
        </a-button>
      </a-form>
      <details v-if="!setup" class="mt-4 text-sm text-[var(--color-text-2)]" @toggle="recoveryExpanded = ($event.currentTarget as HTMLDetailsElement).open">
        <summary class="cursor-pointer">
          无法登录？
        </summary>
        <blockquote class="mx-0 mb-0 border-0 border-l-2 border-solid border-divider pl-3">
          <p class="m-0">
            在服务器终端执行命令，重置密码并启用已有面板用户。请将「用户名」替换为要恢复的用户名。
          </p>
          <div class="mt-2 flex items-center gap-2">
            <monaco-editor v-if="recoveryExpanded" :model-value="recoveryCommand" language="shell" label="恢复面板用户命令" readonly height="5rem" />
            <a-button type="text" size="small" aria-label="复制恢复命令" title="复制恢复命令" @click="copyCommand(recoveryCommand)">
              <template #icon>
                <icon-copy />
              </template>
            </a-button>
          </div>
        </blockquote>
      </details>
    </a-card>
  </guest-layout>
</template>

<script setup lang="ts">
import type { User } from '@/utils/auth'
import { Message } from '@arco-design/web-vue'
import { IconCopy } from '@arco-design/web-vue/es/icon'
import { reactive, ref } from 'vue'
import { auth, AuthResponseError } from '@/utils/auth'
import '@arco-design/web-vue/es/message/style/css.js'

const props = defineProps<{ setup: boolean }>()
const emit = defineEmits<{ loggedIn: [user: User], initialized: [] }>()
const logoUrl = `${import.meta.env.BASE_URL}logo.svg`
const hostname = window.location.hostname
const hostIP = hostname.startsWith('[')
  ? hostname.slice(1, -1)
  : /^\d+(?:\.\d+){3}$/.test(hostname)
    ? hostname
    : ''
const renewCodeCommand = `sudo easy-deploy installer prepare-install ${hostIP || '面板 IP'}`
const recoveryCommand = 'sudo easy-deploy recover-user \'用户名\''
const form = reactive({
  username: '',
  password: '',
  confirmation: '',
  code: '',
})
const busy = ref(false)
const recoveryExpanded = ref(false)
const error = ref('')

async function copyCommand(command: string) {
  try {
    await navigator.clipboard.writeText(command)
    Message.success('已复制命令')
  }
  catch {
    Message.error('剪贴板不可用，请手动复制')
  }
}

async function submit() {
  if (busy.value)
    return
  error.value = ''
  if (props.setup && form.password !== form.confirmation) {
    error.value = '两次输入的密码不一致。'
    return
  }
  busy.value = true
  const credentials = {
    username: form.username.trim(),
    password: form.password,
    code: props.setup
      ? form.code.trim()
      : undefined,
  }
  try {
    if (props.setup) {
      await auth.setup(credentials)
      emit('initialized')
    }
    else {
      emit('loggedIn', await auth.login(credentials))
    }
  }
  catch (cause) {
    if (props.setup && cause instanceof AuthResponseError && cause.status === 409) {
      emit('initialized')
    }
    else {
      error.value = cause instanceof Error
        ? cause.message
        : '请求失败，请重试。'
    }
  }
  finally {
    busy.value = false
  }
}
</script>
