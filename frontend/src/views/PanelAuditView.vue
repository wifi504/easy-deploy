<template>
  <section class="grid min-w-0 grid-cols-1 gap-5">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <h1 class="m-0 text-2xl font-semibold">
        审计日志
      </h1>
      <a-button :loading="loading" @click="load(result.page)">
        <template #icon>
          <icon-refresh />
        </template>
        刷新
      </a-button>
    </div>
    <a-alert v-if="error" type="error">
      {{ error }}
    </a-alert>
    <responsive-management-list :loading="loading" :initial-loading="initialLoading" single-column :card-skeleton-widths="['50%', '36%', '62%', '48%']" :page="result.page" :page-size="pageSize" :total="result.total" :total-pages="result.totalPages" :has-next="result.hasNext" @page-change="load" @page-size-change="load(1, $event)">
      <template #table>
        <a-table :data="result.items" :loading="loading || initialLoading" :pagination="false" table-layout-fixed row-key="id">
          <template #columns>
            <a-table-column title="时间" :width="172">
              <template #cell="{ record }">
                <time class="whitespace-nowrap">{{ panelTime(record.createdAt) }}</time>
              </template>
            </a-table-column>
            <a-table-column title="操作者" :width="116">
              <template #cell="{ record }">
                <span class="wrap-anywhere">{{ record.actorUsername }}{{ record.actorId ? ` (#${record.actorId})` : '' }}</span>
              </template>
            </a-table-column>
            <a-table-column title="领域" :width="110">
              <template #cell="{ record }">
                <a-tag :color="domains[record.domain]?.color">
                  {{ domains[record.domain]?.label ?? '未分类' }}
                </a-tag>
              </template>
            </a-table-column>
            <a-table-column title="目标" :width="156">
              <template #cell="{ record }">
                <span class="wrap-anywhere">{{ record.targetUsername }}{{ record.targetId ? ` (#${record.targetId})` : '' }}</span>
              </template>
            </a-table-column>
            <a-table-column title="动作" :width="128">
              <template #cell="{ record }">
                <span class="wrap-anywhere">{{ actionLabels[record.action] ?? record.action }}</span>
              </template>
            </a-table-column>
            <a-table-column title="变更摘要">
              <template #cell="{ record }">
                <span class="wrap-anywhere whitespace-pre-wrap">{{ record.detail }}</span>
              </template>
            </a-table-column>
          </template>
        </a-table>
      </template>
      <template #cards>
        <div class="grid min-w-0 gap-3">
          <a-empty v-if="!loading && !error && !result.items.length" class="col-span-full" description="暂无审计日志" />
          <article v-for="event in result.items" :key="event.id" class="min-w-0 rounded-md border border-solid border-divider bg-surface p-3 [overflow-wrap:anywhere]">
            <header class="flex flex-wrap items-center gap-2">
              <a-tag :color="domains[event.domain]?.color">
                {{ domains[event.domain]?.label ?? '未分类' }}
              </a-tag>
              <h2 class="m-0 text-sm font-semibold">
                {{ actionLabels[event.action] ?? event.action }}
              </h2>
            </header>
            <p class="mt-2 mb-0 text-xs text-[var(--color-text-2)]">
              {{ panelTime(event.createdAt) }}
            </p>
            <dl class="mt-3 mb-0 grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-1 text-sm">
              <dt class="text-[var(--color-text-2)]">
                操作者
              </dt>
              <dd class="m-0">
                {{ event.actorUsername }}{{ event.actorId ? ` (#${event.actorId})` : '' }}
              </dd>
              <dt class="text-[var(--color-text-2)]">
                目标
              </dt>
              <dd class="m-0">
                {{ event.targetUsername }}{{ event.targetId ? ` (#${event.targetId})` : '' }}
              </dd>
              <dt class="text-[var(--color-text-2)]">
                变更摘要
              </dt>
              <dd class="m-0">
                {{ event.detail }}
              </dd>
            </dl>
          </article>
        </div>
      </template>
    </responsive-management-list>
  </section>
</template>

<script setup lang="ts">
import type { ManagementPageSize } from '@/utils/managementPage'
import { IconRefresh } from '@arco-design/web-vue/es/icon'
import { onMounted, ref } from 'vue'
import { AuthResponseError } from '@/utils/auth'
import { labels as hostSettingLabels } from '@/utils/hostSettings'
import { useManagementPage } from '@/utils/managementPage'
import { panel, panelTime } from '@/utils/panel'

const emit = defineEmits<{ sessionChanged: [] }>()
const domains: Record<string, { label: string, color: string }> = {
  'panel-user': { label: '面板用户', color: 'blue' },
  'system-user': { label: '系统用户', color: 'purple' },
  'ssh-config': { label: 'SSH 配置', color: 'cyan' },
  'firewall': { label: '防火墙', color: 'arcoblue' },
  'system-service': { label: '系统服务', color: 'green' },
  'host-settings': { label: '通用设置', color: 'cyan' },
  'docker': { label: 'Docker 管理', color: 'blue' },
  'files': { label: '文件管理', color: 'arcoblue' },
  'terminal': { label: '终端', color: 'purple' },
}
const actionLabels: Record<string, string> = {
  ...hostSettingLabels,
  'create': '新增',
  'service-start': '启动服务',
  'service-stop': '停止服务',
  'service-restart': '重启服务',
  'service-enable': '启用自启',
  'service-disable': '关闭自启',
  'update': '编辑',
  'delete': '删除',
  'recover': '终端恢复',
  'ssh-policy-apply': '试用变更 · SSH',
  'ssh-policy-confirm': '确认 SSH 配置',
  'ssh-policy-rollback': '回退 SSH 配置',
  'system-password': '设置系统密码',
  'ssh-key-add': '添加公钥',
  'ssh-key-remove': '删除公钥',
  'firewall-rule-add': '添加防火墙规则',
  'firewall-rule-edit': '编辑防火墙规则',
  'firewall-rule-delete': '删除防火墙规则',
  'firewall-enable': '启用防火墙',
  'firewall-disable': '停用防火墙',
  'firewall-initialize': '初始化防火墙',
  'firewall-policy': '修改防火墙默认策略',
  'firewall-confirm': '确认防火墙变更',
  'firewall-rollback': '回退防火墙变更',
  'system-user-create': '新增系统用户',
  'system-user-delete': '删除系统用户',
  'system-sudo': '变更 Sudo',
  'file-archive-compress': '压缩文件',
  'file-archive-extract': '解压文件',
  'terminal-open': '开启终端',
  'terminal-reconnect': '重连终端',
  'terminal-close': '结束终端',
}
const { result, pageSize, loading, initialLoading, loadPage } = useManagementPage(panel.audit)
const error = ref('')

async function load(target: number, size?: ManagementPageSize) {
  error.value = ''
  try {
    await loadPage(target, size)
  }
  catch (cause) {
    if (cause instanceof AuthResponseError && cause.status === 401)
      emit('sessionChanged')
    error.value = cause instanceof Error
      ? cause.message
      : '无法读取审计日志'
  }
}

onMounted(() => load(1))
</script>
