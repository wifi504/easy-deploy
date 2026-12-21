<template>
  <section class="mx-auto grid w-full max-w-5xl min-w-0 grid-cols-1 gap-5">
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
    <responsive-management-list :loading="loading" :initial-loading="initialLoading" :card-skeleton-widths="['44%', '32%', '60%']" :page="result.page" :page-size="pageSize" :total="result.total" :total-pages="result.totalPages" :has-next="result.hasNext" @page-change="load" @page-size-change="load(1, $event)">
      <template #table>
        <a-table class="min-w-[38rem]" :data="result.items" :loading="loading || initialLoading" :pagination="false" row-key="id">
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
                <panel-user-actions
                  :enabled="record.enabled"
                  :delete-disabled="record.id === currentUserId"
                  @edit="open('edit', record)"
                  @toggle="open('toggle', record)"
                  @delete="open('delete', record)"
                />
              </template>
            </a-table-column>
          </template>
        </a-table>
      </template>
      <template #cards>
        <div class="grid min-w-0 gap-3 @min-[38rem]:grid-cols-2">
          <a-empty v-if="!loading && !loadError && !result.items.length" class="col-span-full" description="暂无面板用户" />
          <article v-for="user in result.items" :key="user.id" class="min-w-0 rounded-md border border-solid border-divider bg-surface p-3 [overflow-wrap:anywhere]">
            <header class="flex flex-wrap items-center justify-between gap-2">
              <h2 class="m-0 min-w-0 text-sm font-semibold">
                {{ user.username }}
              </h2>
              <a-tag :color="user.enabled ? 'green' : 'gray'">
                {{ user.enabled ? '已启用' : '已停用' }}
              </a-tag>
            </header>
            <p class="my-3 text-sm text-[var(--color-text-2)]">
              创建时间 {{ panelTime(user.createdAt) }}
            </p>
            <panel-user-actions
              class="border-0 border-t border-solid border-divider pt-2"
              :enabled="user.enabled"
              :delete-disabled="user.id === currentUserId"
              @edit="open('edit', user)"
              @toggle="open('toggle', user)"
              @delete="open('delete', user)"
            />
          </article>
        </div>
      </template>
    </responsive-management-list>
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
import type { ManagementPageSize } from '@/utils/managementPage'
import type { PanelUser } from '@/utils/panel'
import { Message } from '@arco-design/web-vue'
import { IconPlus } from '@arco-design/web-vue/es/icon'
import { computed, onMounted, reactive, ref } from 'vue'
import { auth, AuthResponseError } from '@/utils/auth'
import { useManagementPage } from '@/utils/managementPage'
import { panel, panelTime } from '@/utils/panel'
import '@arco-design/web-vue/es/message/style/css.js'

const emit = defineEmits<{ sessionChanged: [] }>()
const { result, pageSize, loading, initialLoading, loadPage } = useManagementPage(panel.users)
const currentUserId = ref<number>()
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

async function load(page?: number, size?: ManagementPageSize) {
  loadError.value = ''
  try {
    await loadPage(page, size)
  }
  catch (cause) {
    loadError.value = report(cause)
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
