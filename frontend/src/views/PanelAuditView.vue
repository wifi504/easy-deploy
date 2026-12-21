<template>
  <section class="mx-auto grid w-full max-w-5xl gap-5">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <h1 class="m-0 text-2xl font-semibold">
        审计日志
      </h1>
      <a-button :loading="loading" @click="load(1)">
        <template #icon>
          <icon-refresh />
        </template>
        刷新
      </a-button>
    </div>
    <a-alert v-if="error" type="error">
      {{ error }}
    </a-alert>
    <a-scrollbar class="overflow-auto">
      <a-table class="min-w-[44rem]" :data="events" :loading="loading" :pagination="false" row-key="id">
        <template #columns>
          <a-table-column title="时间" :width="180">
            <template #cell="{ record }">
              {{ panelTime(record.createdAt) }}
            </template>
          </a-table-column>
          <a-table-column title="操作者">
            <template #cell="{ record }">
              {{ record.actorUsername }}{{ record.actorId ? ` (#${record.actorId})` : '' }}
            </template>
          </a-table-column>
          <a-table-column title="目标">
            <template #cell="{ record }">
              {{ record.targetUsername }} (#{{ record.targetId }})
            </template>
          </a-table-column>
          <a-table-column title="动作">
            <template #cell="{ record }">
              {{ actionLabels[record.action] ?? record.action }}
            </template>
          </a-table-column>
          <a-table-column title="变更摘要" data-index="detail" />
        </template>
      </a-table>
    </a-scrollbar>
    <div class="flex flex-wrap items-center justify-end gap-2">
      <a-button :disabled="loading || page === 1" @click="load(page - 1)">
        上一页
      </a-button>
      <span>第 {{ page }} 页</span>
      <a-button :disabled="loading || !hasNext" @click="load(page + 1)">
        下一页
      </a-button>
    </div>
  </section>
</template>

<script setup lang="ts">
import type { AuditEvent } from '@/utils/panel'
import { IconRefresh } from '@arco-design/web-vue/es/icon'
import { onMounted, ref } from 'vue'
import { AuthResponseError } from '@/utils/auth'
import { panel, panelTime } from '@/utils/panel'

const emit = defineEmits<{ sessionChanged: [] }>()
const actionLabels: Record<string, string> = {
  'create': '新增',
  'update': '编辑',
  'delete': '删除',
  'recover': '终端恢复',
  'ssh-policy-apply': '试用 SSH 配置',
  'ssh-policy-confirm': '确认 SSH 配置',
  'ssh-policy-rollback': '回退 SSH 配置',
  'system-password': '设置系统密码',
  'ssh-key-add': '添加公钥',
  'ssh-key-remove': '删除公钥',
  'system-user-create': '新增系统用户',
  'system-user-delete': '删除系统用户',
  'system-sudo': '变更 Sudo',
}
const events = ref<AuditEvent[]>([])
const page = ref(1)
const hasNext = ref(false)
const loading = ref(false)
const error = ref('')

async function load(target: number) {
  loading.value = true
  error.value = ''
  try {
    const result = await panel.audit(target)
    events.value = result.events
    hasNext.value = result.hasNext
    page.value = target
  }
  catch (cause) {
    if (cause instanceof AuthResponseError && cause.status === 401)
      emit('sessionChanged')
    error.value = cause instanceof Error
      ? cause.message
      : '无法读取审计日志'
  }
  finally {
    loading.value = false
  }
}

onMounted(() => load(1))
</script>
