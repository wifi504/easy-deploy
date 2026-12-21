<template>
  <section class="mx-auto grid w-full max-w-5xl gap-5">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <h1 class="m-0 text-2xl font-semibold">
        面板用户
      </h1>
      <a-button type="primary" @click="open('create')">
        <template #icon>
          <icon-plus />
        </template>
        新增面板用户
      </a-button>
    </div>
    <a-alert v-if="loadError" type="error">
      {{ loadError }}
    </a-alert>
    <a-scrollbar class="overflow-auto">
      <a-table class="min-w-[38rem]" :data="users" :loading="loading" :pagination="false" row-key="id">
        <template #columns>
          <a-table-column title="用户名" data-index="username" />
          <a-table-column title="状态">
            <template #cell="{ record }">
              <a-tag :color="record.enabled ? 'green' : 'gray'">
                {{ record.enabled ? '已启用' : '已停用' }}
              </a-tag>
            </template>
          </a-table-column>
          <a-table-column title="创建时间">
            <template #cell="{ record }">
              {{ panelTime(record.createdAt) }}
            </template>
          </a-table-column>
          <a-table-column title="操作" :width="280">
            <template #cell="{ record }">
              <div class="flex flex-wrap gap-1">
                <a-button type="secondary" size="mini" @click="open('edit', record)">
                  <template #icon>
                    <icon-edit />
                  </template>
                  编辑
                </a-button>
                <a-button type="secondary" size="mini" :status="record.enabled ? 'warning' : 'success'" @click="open('toggle', record)">
                  <template #icon>
                    <icon-poweroff />
                  </template>
                  {{ record.enabled ? '停用' : '启用' }}
                </a-button>
                <a-button type="secondary" size="mini" status="danger" :disabled="record.id === currentUserId" @click="open('delete', record)">
                  <template #icon>
                    <icon-delete />
                  </template>
                  删除
                </a-button>
              </div>
            </template>
          </a-table-column>
        </template>
      </a-table>
    </a-scrollbar>
    <a-modal v-model:visible="visible" width="min(520px, calc(100vw - 24px))" :title="title" :ok-text="title" :ok-button-props="{ status: action === 'delete' ? 'danger' : undefined }" :ok-loading="saving" @before-ok="save" @close="clearPasswords">
      <a-form v-if="action === 'create' || action === 'edit'" :model="form" layout="vertical">
        <a-form-item field="username" label="用户名">
          <a-input v-model="form.username" :max-length="32" />
        </a-form-item>
        <a-form-item field="password" :label="action === 'create' ? '密码' : '新密码'">
          <a-input-password v-model="form.password" autocomplete="new-password" :placeholder="action === 'edit' ? '留空则保留原密码' : '至少 12 个字符，最多 72 字节'" />
        </a-form-item>
        <a-form-item v-if="action === 'create' || form.password" field="confirmation" label="确认密码">
          <a-input-password v-model="form.confirmation" autocomplete="new-password" />
        </a-form-item>
        <p v-if="action === 'edit' && form.password" class="m-0">
          重置密码会使该用户当前的登录会话失效。
        </p>
      </a-form>
      <p v-else-if="target" class="m-0">
        {{ action === 'delete'
          ? `删除 ${target.username} 后，该用户将无法登录，已有审计记录会保留。`
          : target.enabled
            ? `停用 ${target.username} 后，其当前会话将失效，重新启用后才可登录。`
            : `启用 ${target.username} 后，该用户可再次使用原密码登录。` }}
      </p>
      <a-alert v-if="actionError" type="error" class="mt-3">
        {{ actionError }}
      </a-alert>
    </a-modal>
  </section>
</template>

<script setup lang="ts">
import type { PanelUser } from '@/utils/panel'
import { Message } from '@arco-design/web-vue'
import { IconDelete, IconEdit, IconPlus, IconPoweroff } from '@arco-design/web-vue/es/icon'
import { computed, onMounted, reactive, ref } from 'vue'
import { auth, AuthResponseError } from '@/utils/auth'
import { panel, panelTime } from '@/utils/panel'
import '@arco-design/web-vue/es/message/style/css.js'

const emit = defineEmits<{ sessionChanged: [] }>()
const users = ref<PanelUser[]>([])
const currentUserId = ref<number>()
const loading = ref(false)
const loadError = ref('')
const visible = ref(false)
const saving = ref(false)
const actionError = ref('')
const action = ref<'create' | 'edit' | 'toggle' | 'delete'>('create')
const target = ref<PanelUser>()
const form = reactive({ username: '', password: '', confirmation: '' })
const title = computed(() => ({
  create: '新增面板用户',
  edit: '编辑面板用户',
  toggle: target.value?.enabled ? '停用面板用户' : '启用面板用户',
  delete: '删除面板用户',
})[action.value])

function report(cause: unknown) {
  if (cause instanceof AuthResponseError && cause.status === 401)
    emit('sessionChanged')
  return cause instanceof Error
    ? cause.message
    : '请求失败，请重试'
}

async function load() {
  loading.value = true
  loadError.value = ''
  try {
    users.value = await panel.users()
  }
  catch (cause) {
    loadError.value = report(cause)
  }
  finally {
    loading.value = false
  }
}

function clearPasswords() {
  form.password = ''
  form.confirmation = ''
}

function open(operation: typeof action.value, user?: PanelUser) {
  action.value = operation
  target.value = user
  form.username = user?.username ?? ''
  clearPasswords()
  actionError.value = ''
  visible.value = true
}

async function save() {
  if (saving.value)
    return false
  if (form.password !== form.confirmation) {
    actionError.value = '两次输入的密码不一致'
    return false
  }
  actionError.value = ''
  saving.value = true
  const selected = target.value
  try {
    if (action.value === 'create') {
      await panel.create(form.username, form.password)
    }
    else if (selected) {
      switch (action.value) {
        case 'edit':
          await panel.update(selected.id, { username: form.username, password: form.password || undefined })
          break
        case 'toggle':
          await panel.update(selected.id, { enabled: !selected.enabled })
          break
        case 'delete':
          await panel.remove(selected.id)
          break
      }
    }
    Message.success('已保存')
    if (selected?.id === currentUserId.value && action.value !== 'create')
      emit('sessionChanged')
    else
      await load()
    return true
  }
  catch (cause) {
    actionError.value = report(cause)
    return false
  }
  finally {
    saving.value = false
  }
}

onMounted(async () => {
  try {
    currentUserId.value = (await auth.status()).user?.id
    await load()
  }
  catch (cause) {
    loadError.value = report(cause)
  }
})
</script>
