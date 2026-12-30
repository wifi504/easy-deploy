<template>
  <section class="space-y-5">
    <header class="flex flex-wrap items-center justify-between gap-3">
      <h1 class="text-2xl font-semibold">
        {{ title }}
      </h1>
      <div class="flex flex-wrap gap-2">
        <a-button v-if="kind === 'networks' || kind === 'volumes'" type="primary" @click="openAction('create')">
          新增
        </a-button>
        <a-button v-if="kind === 'images'" type="primary" @click="openImage('pull')">
          拉取镜像
        </a-button>
        <a-button-group v-if="kind === 'containers'" class="shrink-0">
          <a-button size="medium" :loading="loading" aria-label="立即刷新容器列表" @click="load">
            <template #icon>
              <icon-refresh />
            </template>
            <span class="inline-flex items-center gap-2 leading-none">
              <span>刷新</span>
              <a-tooltip v-if="containerRefresh" :content="`${refreshCountdown} 秒后自动刷新`">
                <span
                  class="text-[var(--color-text-2)] tabular-nums"
                  :class="{ invisible: loading }"
                >{{ refreshCountdown }} 秒</span>
              </a-tooltip>
            </span>
          </a-button>
          <a-dropdown trigger="click" position="br">
            <span class="inline-flex">
              <a-tooltip content="设置自动刷新间隔">
                <a-button class="rounded-l-none!" size="medium" aria-label="设置自动刷新间隔">
                  <template #icon>
                    <icon-down />
                  </template>
                </a-button>
              </a-tooltip>
            </span>
            <template #content>
              <a-doption v-for="option in refreshOptions" :key="option.seconds" @click="containerRefresh = option.seconds">
                {{ option.label }}
                <icon-check v-if="containerRefresh === option.seconds" class="ml-2" aria-label="当前设置" />
              </a-doption>
            </template>
          </a-dropdown>
        </a-button-group>
        <a-button v-else-if="columns.length" :loading="loading" @click="load">
          刷新
        </a-button>
      </div>
    </header>
    <a-alert v-if="error" type="error">
      {{ error }}
    </a-alert>
    <docker-compose-projects v-if="kind === 'compose'" />
    <docker-daemon-settings v-if="kind === 'settings' && settings?.installed" :running="settings.running" />
    <a-card v-if="columns.length" :title="kind === 'containers' ? '容器列表' : undefined">
      <template v-if="kind === 'containers'" #extra>
        <div class="flex flex-wrap justify-end gap-2">
          <a-button type="primary" size="small" @click="openContainerForm()">
            <template #icon>
              <icon-plus />
            </template>
            创建容器
          </a-button>
          <a-button status="danger" size="small" @click="openAction('prune')">
            <template #icon>
              <icon-delete />
            </template>
            清理容器
          </a-button>
        </div>
      </template>
      <div v-if="kind === 'containers'" class="mb-4 grid gap-2">
        <a-input-search v-model="containerQuery" placeholder="搜索容器名称、镜像或端口" allow-clear />
        <div class="grid gap-2 [grid-template-columns:repeat(auto-fit,minmax(min(100%,10rem),1fr))]">
          <a-select v-model="containerFilter" aria-label="容器状态">
            <a-option value="all">
              全部状态 · {{ containerCount }}
            </a-option>
            <a-option value="running">
              运行中 · {{ containerRunning }}
            </a-option>
            <a-option value="exited">
              已停止
            </a-option>
            <a-option value="paused">
              已暂停
            </a-option>
            <a-option value="restarting">
              重启中
            </a-option>
          </a-select>
          <a-select v-model="containerImageFilter" aria-label="镜像筛选" allow-search>
            <a-option value="">
              全部镜像
            </a-option>
            <a-option v-for="image in containerImages" :key="image" :value="image">
              {{ image }}
            </a-option>
          </a-select>
          <a-select v-model="containerNetworkFilter" aria-label="网卡筛选">
            <a-option value="">
              全部网卡
            </a-option>
            <a-option v-for="network in containerNetworks" :key="network" :value="network">
              {{ network }}
            </a-option>
          </a-select>
          <a-select v-model="containerPortFilter" aria-label="端口映射筛选">
            <a-option value="">
              全部端口配置
            </a-option>
            <a-option value="published">
              有端口映射
            </a-option>
            <a-option value="unpublished">
              无端口映射
            </a-option>
          </a-select>
        </div>
      </div>
      <template v-if="kind === 'containers'">
        <div class="mb-3 flex flex-wrap items-center gap-x-4 gap-y-2" role="group" aria-label="批量操作">
          <div class="flex flex-wrap items-center gap-2">
            <a-checkbox :model-value="allPageSelected" :indeterminate="somePageSelected && !allPageSelected" :disabled="!pageRows.length" @change="togglePage">
              全选本页
            </a-checkbox>
            <span v-if="selectedContainers.length" class="text-sm">已选 {{ selectedContainers.length }} 项</span>
          </div>
          <div class="flex flex-wrap items-center gap-2">
            <a-button v-for="command in containerActions" :key="command" size="small" :status="command === 'rm' || command === 'kill' ? 'danger' : undefined" :disabled="!selectedContainers.length" @click="openBatch(command)">
              {{ actionLabels[command] }}
            </a-button>
          </div>
        </div>
        <responsive-management-list cards-only :loading="containerPaging && loading" :initial-loading="loading && !containerPageLoaded" :page="containerPage" :page-size="10" :total="containerTotal" :total-pages="containerTotalPages" :has-next="containerHasNext" @page-change="changeContainerPage">
          <template #cards>
            <div v-if="pageRows.length" class="grid gap-3 [grid-template-columns:repeat(auto-fill,minmax(min(100%,17rem),1fr))]">
              <a-card v-for="record in pageRows" :key="record.ID" size="small" class="min-w-0 max-w-[26rem]">
                <div class="flex min-w-0 items-start gap-2">
                  <div class="mr-auto flex min-w-0 items-center gap-1">
                    <button type="button" class="min-w-0 cursor-pointer border-none bg-transparent p-0 text-left font-semibold text-[rgb(var(--primary-6))] [overflow-wrap:anywhere]" @click="openContainerDetail(record)">
                      {{ record.Names }}
                    </button>
                    <a-tooltip v-if="record.Names" content="复制容器名称">
                      <a-button type="text" size="mini" class="shrink-0" aria-label="复制容器名称" @click="copyContainerValue(record.Names, '容器名称')">
                        <template #icon>
                          <icon-copy />
                        </template>
                      </a-button>
                    </a-tooltip>
                  </div>
                  <a-tag size="small" class="shrink-0 whitespace-nowrap" :color="record.State === 'running' ? 'green' : record.State === 'restarting' || record.State === 'paused' ? 'orange' : undefined">
                    {{ record.State === 'running' ? '运行中' : record.State === 'paused' ? '已暂停' : record.State === 'exited' ? '已停止' : record.State === 'restarting' ? '重启中' : record.State }}
                  </a-tag>
                </div>
                <p class="mt-1 mb-0 font-mono text-xs text-[var(--color-text-2)] [overflow-wrap:anywhere]">
                  {{ record.Image }}
                </p>
                <dl class="my-3 grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-1 text-sm">
                  <dt>状态</dt><dd class="m-0 [overflow-wrap:anywhere]">
                    {{ formatDockerContainerStatus(record.Status) }}
                  </dd>
                  <dt>端口</dt><dd class="m-0 font-mono text-xs leading-5 whitespace-pre-line [overflow-wrap:anywhere]">
                    {{ containerPortBindings(record.Ports).ports || '—' }}
                  </dd>
                  <dt>
                    <a-tooltip content="发布端口在宿主机上绑定的 IP">
                      <span>绑定 IP</span>
                    </a-tooltip>
                  </dt><dd class="m-0 font-mono text-xs leading-5 whitespace-pre-line [overflow-wrap:anywhere]">
                    {{ containerPortBindings(record.Ports).addresses || '—' }}
                  </dd>
                  <dt>网卡</dt><dd class="m-0 [overflow-wrap:anywhere]">
                    <div v-for="network in containerNetworkNames(record.Networks)" :key="network" class="not-first:mt-1">
                      <div>
                        {{ network }}
                      </div>
                      <div class="text-xs text-[var(--color-text-2)] [overflow-wrap:anywhere]">
                        IP <span class="font-mono">{{ networkAddressing[network]?.containers?.[String(record.ID)]?.join(' / ') || '—' }}</span>
                      </div>
                    </div>
                    <span v-if="!record.Networks">
                      —
                    </span>
                  </dd>
                  <template v-for="metric in containerMetrics(record)" :key="metric.label">
                    <dt>{{ metric.label }}</dt>
                    <dd class="m-0 min-w-0">
                      <div class="flex min-h-5 min-w-0 items-baseline gap-x-2 text-xs leading-5 tabular-nums">
                        <span class="w-[6ch] shrink-0">{{ metric.percent || '—' }}</span>
                        <a-tooltip :content="metric.usage" :disabled="!metric.usage">
                          <span class="min-w-0 text-[var(--color-text-2)]">{{ metric.usage || '—' }}</span>
                        </a-tooltip>
                        <span class="inline-flex size-3 shrink-0 items-center justify-center self-center">
                          <a-spin v-if="statsLoading && record.State === 'running'" :size="12" :aria-label="`正在读取${metric.label}用量`" />
                        </span>
                      </div>
                      <a-tooltip :content="metric.title" :disabled="!metric.title">
                        <a-progress
                          :percent="progressFraction(metric.percent ?? '')"
                          :show-text="false"
                          :stroke-width="4"
                          :aria-label="`${metric.label}用量 ${metric.percent || '暂无数据'}`"
                        />
                      </a-tooltip>
                    </dd>
                  </template>
                </dl>
                <div class="flex flex-wrap items-center gap-2 border-0 border-t border-solid border-divider pt-2">
                  <a-button v-for="command in commonContainerActions(record.State)" :key="command" size="mini" :status="command === 'stop' ? 'warning' : undefined" @click="openAction(command, String(record.ID))">
                    {{ actionLabels[command] }}
                  </a-button>
                  <a-button type="secondary" size="mini" @click="openContainerForm(String(record.ID))">
                    <template #icon>
                      <icon-edit />
                    </template>
                    编辑
                  </a-button>
                  <a-button size="mini" :disabled="record.State !== 'running'" @click="openContainerTerminal(record)">
                    打开终端
                  </a-button>
                  <a-checkbox class="ml-auto" :aria-label="`选择容器 ${record.Names}`" :model-value="selectedContainers.includes(String(record.ID))" @change="toggleContainer(String(record.ID), !!$event)" />
                </div>
              </a-card>
            </div>
            <a-empty v-else-if="!loading" description="没有匹配的容器" />
          </template>
        </responsive-management-list>
      </template>
      <a-table
        v-else
        :columns="columns"
        :data="rows"
        :loading="loading"
        :scroll="{ x: 'max-content' }"
      >
        <template #imageActions="{ record }">
          <a-button size="mini" @click="openDetail(String(record.ID))">
            详情
          </a-button>
          <a-button v-if="imageReference(record)" size="mini" @click="openImage('push', imageReference(record))">
            推送
          </a-button>
          <a-button v-if="imageReference(record)" size="mini" @click="openAction('tag', imageReference(record))">
            添加标签
          </a-button>
          <a-button size="mini" status="danger" @click="openAction('rm', imageReference(record) || String(record.ID))">
            删除
          </a-button>
        </template>
        <template #resourceActions="{ record }">
          <a-button size="mini" @click="openDetail(String(record.Name))">
            详情
          </a-button>
          <a-button size="mini" status="danger" @click="openAction('rm', String(record.Name))">
            删除
          </a-button>
        </template>
        <template #composeActions="{ record }">
          <a-button v-if="!String(record.ConfigFiles).includes('/.easy-deploy/compose/')" size="mini" @click="openAction('import', String(record.Name))">
            接管
          </a-button>
          <span v-else>已托管</span>
        </template>
      </a-table>
    </a-card>
    <a-card v-if="kind === 'repositories'">
      <a-form :model="registry" layout="vertical">
        <a-form-item label="仓库地址" required>
          <a-input v-model="registry.registry" placeholder="例如 registry.example.com" />
        </a-form-item>
        <a-form-item label="用户名">
          <a-input v-model="registry.username" autocomplete="username" />
        </a-form-item>
        <a-form-item label="密码">
          <a-input-password v-model="registry.password" autocomplete="off" />
        </a-form-item>
        <a-form-item label="用于连接检查的镜像">
          <a-input v-model="registry.image" placeholder="例如 team/app:latest" />
        </a-form-item>
      </a-form>
      <a-alert v-if="registryError" class="mb-3" type="error">
        {{ registryError }}
      </a-alert>
      <a-space wrap>
        <a-button type="primary" :loading="registryAction === 'login'" :disabled="!!registryAction" @click="applyRegistry('login')">
          登录
        </a-button>
        <a-button :loading="registryAction === 'logout'" :disabled="!!registryAction" @click="applyRegistry('logout')">
          退出
        </a-button>
        <a-button :loading="registryAction === 'check'" :disabled="!!registryAction" @click="applyRegistry('check')">
          检查连接
        </a-button>
      </a-space>
    </a-card>
    <a-card v-if="kind === 'settings'" title="Docker 服务">
      <a-spin :loading="loading">
        <p v-if="settings">
          {{ settings.installed ? '已安装' : '未检测到 Docker CLI' }} · {{ settings.running ? '服务可连接' : '服务不可连接' }}
        </p>
        <p v-if="settings?.version">
          Docker Engine {{ settings.version }}
        </p>
        <a-space wrap>
          <docker-cleanup v-if="settings && !settings.installed" />
          <a-button :loading="loading" @click="load">
            刷新
          </a-button>
          <a-button v-if="settings && !settings.installed" type="primary" @click="openPackage('install')">
            安装 Docker
          </a-button>
          <a-button v-if="settings?.installed" status="danger" @click="openPackage('uninstall')">
            卸载 Docker
          </a-button>
        </a-space>
      </a-spin>
    </a-card>
    <app-modal v-model:visible="imageOpen" :title="action === 'pull' ? '拉取镜像' : '推送镜像'" :ok-loading="submitting" @before-ok="submitImage">
      <a-form layout="vertical" :model="{ reference }">
        <a-form-item label="镜像引用" required>
          <a-input v-model="reference" placeholder="例如 ubuntu:24.04" />
        </a-form-item>
      </a-form>
      <a-alert v-if="formError" type="error">
        {{ formError }}
      </a-alert>
    </app-modal>
    <docker-container-form :visible="containerFormOpen" :container-id="containerFormId" :host-capacity="dockerHostCapacity" @close="containerFormOpen = false" />
    <app-modal :visible="!!operation" :title="operation ? actionLabels[operation] : undefined" :ok-loading="actionBusy" @cancel="operation = undefined" @before-ok="submitAction">
      <template v-if="actionContainers.length">
        <p v-if="operation && operation !== 'rename'" class="mt-0 mb-3">
          确认{{ actionLabels[operation] }}以下 {{ actionContainers.length }} 个容器？{{ containerActionEffects[operation] }}
        </p>
        <ul class="m-0 mb-4 grid list-none gap-2 p-0">
          <li v-for="target in actionContainers" :key="target.ID" class="rounded-md border border-solid border-divider p-3">
            <p class="m-0 font-semibold [overflow-wrap:anywhere]">
              {{ target.Names }}
            </p>
            <dl class="mt-2 mb-0 grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-1 text-sm">
              <dt>镜像</dt><dd class="m-0 [overflow-wrap:anywhere]">
                {{ target.Image || '—' }}
              </dd>
              <dt>状态</dt><dd class="m-0">
                {{ formatDockerContainerStatus(target.Status) }}
              </dd>
              <dt>端口</dt><dd class="m-0 whitespace-pre-line [overflow-wrap:anywhere]">
                {{ containerPortBindings(target.Ports).ports || '—' }}
              </dd>
              <dt>
                <a-tooltip content="发布端口在宿主机上绑定的 IP">
                  <span>绑定 IP</span>
                </a-tooltip>
              </dt><dd class="m-0 whitespace-pre-line [overflow-wrap:anywhere]">
                {{ containerPortBindings(target.Ports).addresses || '—' }}
              </dd>
              <dt>网卡</dt><dd class="m-0 [overflow-wrap:anywhere]">
                {{ target.Networks || '—' }}
              </dd>
            </dl>
          </li>
        </ul>
      </template>
      <a-form v-if="operation === 'create' || operation === 'tag' || operation === 'rename'" layout="vertical" :model="{ actionName }">
        <a-form-item :label="operation === 'tag' ? '新镜像引用' : '名称'" required>
          <a-input v-model="actionName" />
        </a-form-item>
      </a-form>
      <p v-else-if="operation === 'prune'">
        清理会删除所有已停止的容器及其可写层。镜像和存储卷会保留。
      </p>
      <p v-else-if="operation === 'import'">
        将「{{ actionTarget }}」的 YAML 和 .env 移入托管目录。接管前会核对迁移后的配置和应用数据路径。
      </p>
      <p v-else-if="!actionContainers.length">
        {{ actionTarget }}
      </p>
      <a-alert v-if="actionError" type="error">
        {{ actionError }}
      </a-alert>
    </app-modal>
    <app-drawer :visible="!!logContainer" :title="String(containerDetail?.Names ?? '容器详情')" width="min(42rem, 100vw)" :footer="false" :body-style="{ display: 'flex', flexDirection: 'column' }" @cancel="closeContainerDetail">
      <dl v-if="containerDetail" class="mt-0 mb-3 grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-1 text-sm">
        <dt>镜像</dt><dd class="m-0 [overflow-wrap:anywhere]">
          {{ containerDetail.Image }}
        </dd>
        <dt>状态</dt><dd class="m-0">
          {{ formatDockerContainerStatus(containerDetail.Status) }}
        </dd>
        <dt>端口</dt><dd class="m-0 whitespace-pre-line [overflow-wrap:anywhere]">
          {{ containerPortBindings(containerDetail.Ports).ports || '—' }}
        </dd>
        <dt>
          <a-tooltip content="发布端口在宿主机上绑定的 IP">
            <span>绑定 IP</span>
          </a-tooltip>
        </dt><dd class="m-0 whitespace-pre-line [overflow-wrap:anywhere]">
          {{ containerPortBindings(containerDetail.Ports).addresses || '—' }}
        </dd>
        <dt>网卡</dt><dd class="m-0 [overflow-wrap:anywhere]">
          {{ containerDetail.Networks || '—' }}
        </dd>
      </dl>
      <div v-if="containerDetail" class="mb-4 flex shrink-0 flex-wrap gap-2" role="group" aria-label="容器操作">
        <a-button v-for="command in containerActions" :key="command" size="small" :status="command === 'rm' || command === 'kill' ? 'danger' : undefined" @click="openAction(command, logContainer)">
          {{ actionLabels[command] }}
        </a-button>
        <a-button size="small" @click="openContainerForm(logContainer)">
          编辑
        </a-button>
        <a-button size="small" :disabled="containerDetail.State !== 'running'" @click="openContainerTerminal(containerDetail)">
          打开终端
        </a-button>
      </div>
      <a-tabs v-model:active-key="containerDetailTab" class="flex min-h-0 flex-1 flex-col [&_.arco-tabs-content]:min-h-0 [&_.arco-tabs-content]:flex-1 [&_.arco-tabs-content-list]:h-full [&_.arco-tabs-pane]:h-full">
        <a-tab-pane key="config" title="配置">
          <a-alert v-if="detailError" type="error">
            {{ detailError }}
          </a-alert>
          <div v-else-if="detailLoading" class="space-y-4" role="status" aria-label="正在读取容器配置">
            <div>
              <h2 class="mb-2 mt-0 text-sm font-semibold">
                基本配置
              </h2>
              <card-skeleton :widths="['88%', '82%', '42%', '42%']" />
            </div>
            <div>
              <h2 class="mb-2 mt-0 text-sm font-semibold">
                挂载
              </h2>
              <card-skeleton :widths="['38%', '66%']" />
            </div>
          </div>
          <a-scrollbar v-else-if="containerConfig" outer-class="h-full" class="h-full overflow-auto">
            <div class="mb-2 flex flex-wrap items-center justify-between gap-2">
              <h2 class="m-0 text-sm font-semibold">
                基本配置
              </h2>
              <a-button type="secondary" size="mini" @click="rawConfigOpen = true">
                查看原始内容
              </a-button>
            </div>
            <a-descriptions :column="1" bordered size="small" class="mb-4 [overflow-wrap:anywhere]">
              <a-descriptions-item label="容器 ID">
                {{ containerConfig.Id || '—' }}
                <a-tooltip v-if="containerConfig.Id" content="复制容器 ID">
                  <a-button type="text" size="mini" aria-label="复制容器 ID" @click="copyContainerValue(containerConfig.Id, '容器 ID')">
                    <template #icon>
                      <icon-copy />
                    </template>
                  </a-button>
                </a-tooltip>
              </a-descriptions-item>
              <a-descriptions-item label="镜像 ID">
                {{ containerConfig.Image || '—' }}
                <a-tooltip v-if="containerConfig.Image" content="复制镜像 ID">
                  <a-button type="text" size="mini" aria-label="复制镜像 ID" @click="copyContainerValue(containerConfig.Image, '镜像 ID')">
                    <template #icon>
                      <icon-copy />
                    </template>
                  </a-button>
                </a-tooltip>
              </a-descriptions-item>
              <a-descriptions-item label="创建时间">
                {{ containerDate(containerConfig.Created) }}
              </a-descriptions-item>
              <a-descriptions-item label="启动时间">
                {{ containerDate(containerConfig.State?.StartedAt) }}
              </a-descriptions-item>
              <a-descriptions-item v-if="!containerConfig.State?.Running" label="退出码">
                {{ containerConfig.State?.ExitCode ?? '—' }}
              </a-descriptions-item>
            </a-descriptions>
            <h2 class="m-0 mb-2 text-sm font-semibold">
              挂载
            </h2>
            <a-empty v-if="!containerConfig.Mounts?.length" description="无挂载" />
            <ul v-else class="m-0 grid list-none gap-2 p-0">
              <li v-for="mount in containerConfig.Mounts" :key="mount.Destination" class="rounded-md border border-solid border-divider p-3 text-sm">
                <div class="flex flex-wrap items-center gap-2">
                  <span class="font-mono [overflow-wrap:anywhere]">{{ mount.Destination }}</span>
                  <a-tag size="small">
                    {{ mount.RW ? '可读写' : '只读' }}
                  </a-tag>
                </div>
                <div class="mt-1 text-[var(--color-text-2)] [overflow-wrap:anywhere]">
                  {{ mount.Type }}
                  <template v-if="mount.Source">
                    ·
                    <a-link v-if="mount.Source.startsWith('/')" :loading="openingMount === mount.Source" :disabled="!!openingMount" @click="openMountSource(mount.Source)">
                      {{ mount.Source }}
                    </a-link>
                    <template v-else>
                      {{ mount.Source }}
                    </template>
                  </template>
                </div>
              </li>
            </ul>
          </a-scrollbar>
        </a-tab-pane>
        <a-tab-pane key="logs" title="日志">
          <log-viewer v-if="logContainer && containerDetailTab === 'logs'" :key="logContainer" :follow="liveContainerLogs" class="h-full min-h-0" :entries="logs" label="容器日志" empty-text="暂无日志" @update:follow="followLogs = $event" @reach-start="loadOlderContainerLogs">
            <template #title>
              <div class="flex min-w-0 max-w-full items-center gap-2">
                <a-range-picker
                  :model-value="logRange"
                  :shortcuts="logRangeShortcuts"
                  shortcuts-position="bottom"
                  show-time
                  allow-clear
                  size="small"
                  value-format="timestamp"
                  aria-label="日志日期时间范围"
                  class="min-w-0"
                  @change="logRange = Array.isArray($event) ? $event.filter(value => typeof value === 'number') : []"
                />
                <a-tooltip v-if="logExportRange" content="导出日志">
                  <a-button class="shrink-0" size="small" :loading="exportingLogs" aria-label="导出日志" @click="exportContainerLogs">
                    <template #icon>
                      <icon-download />
                    </template>
                  </a-button>
                </a-tooltip>
              </div>
            </template>
            <template #actions>
              <a-tooltip content="清除日期时间范围后可恢复实时跟随" :disabled="!logRange.length">
                <label class="flex items-center gap-2">
                  实时跟随
                  <a-switch :model-value="liveContainerLogs" :disabled="logRange.length > 0" size="small" aria-label="实时跟随容器日志" @change="followLogs = $event === true" />
                </label>
              </a-tooltip>
            </template>
            <template #notice>
              <p v-if="historyLoading" class="my-1 text-xs" role="status">
                正在加载更早的日志…
              </p>
              <a-alert v-if="logError" class="mb-2" type="error">
                {{ logError }}
              </a-alert>
            </template>
          </log-viewer>
        </a-tab-pane>
        <a-tab-pane key="files" title="文件">
          <a-scrollbar outer-class="h-full min-h-0" class="h-full overflow-y-auto" disable-horizontal>
            <a-button v-if="canExtractStoppedContainer" type="primary" :loading="fileExtractPreparing" @click="openContainerExtraction">
              提取容器文件
            </a-button>
            <div v-else-if="containerDetail?.State === 'running' && containerToolStatus !== 'ready'" class="space-y-3">
              <div v-if="containerToolBusy" role="status" class="flex items-center gap-2 text-sm text-[var(--color-text-2)]">
                <a-spin />
                <span>正在连接容器</span>
              </div>
              <a-alert v-if="containerToolError" type="error">
                {{ containerToolError }}
              </a-alert>
              <template v-if="containerToolStatus === 'conflict'">
                <a-alert type="warning">
                  /opt/easy-deploy-container-tool 已存在其他文件。请在容器终端处理后重新检查。
                </a-alert>
                <a-button v-if="containerDetail" @click="openContainerTerminal(containerDetail)">
                  打开终端
                </a-button>
              </template>
              <p v-if="containerToolStatus === 'missing'">
                将在容器内放置小型 CLI 工具，用于管理容器文件。
              </p>
              <a-alert v-if="containerToolStatus === 'insufficient-memory'" type="warning">
                容器内存上限低于 {{ containerToolMinimumMemoryMiB }} MiB，只能提取容器文件。
              </a-alert>
              <div v-if="canExtractContainerFiles && !containerToolBusy" class="flex flex-wrap gap-2">
                <a-button v-if="containerToolStatus === 'missing'" type="primary" @click="containerToolDialog = 'inject'">
                  注入管理工具
                </a-button>
                <a-button :loading="fileExtractPreparing" @click="openContainerExtraction">
                  提取容器文件
                </a-button>
              </div>
              <a-button v-if="containerToolStatus === 'conflict' || containerToolError" :disabled="containerToolBusy" @click="changeContainerTool()">
                重新检查
              </a-button>
            </div>
            <server-file-browser
              v-else-if="logContainer && containerFilesOpened && containerDetail?.State === 'running' && containerToolStatus === 'ready'"
              :key="logContainer"
              :container-id="logContainer"
            >
              <template #actions>
                <a-button size="small" @click="fileTransferOpen = true">
                  文件传输
                </a-button>
                <a-button size="small" @click="containerToolDialog = 'remove'">
                  移除管理工具
                </a-button>
              </template>
            </server-file-browser>
          </a-scrollbar>
        </a-tab-pane>
      </a-tabs>
    </app-drawer>
  </section>
  <terminal-command-modal ref="container-terminal-modal" />
  <app-modal
    :visible="!!containerToolDialog"
    :title="containerToolDialog === 'remove' ? '移除管理工具' : '注入管理工具'"
    :ok-loading="containerToolBusy"
    :mask-closable="false"
    @cancel="containerToolDialog = undefined"
    @before-ok="confirmContainerTool"
  >
    <p v-if="containerToolDialog === 'remove'">
      将从容器删除 /opt/easy-deploy-container-tool，文件管理需要重新注入后才能使用。
    </p>
    <p v-else>
      将小型文件管理 CLI 复制到容器内的 /opt/easy-deploy-container-tool。
    </p>
    <a-alert v-if="containerToolError" type="error">
      {{ containerToolError }}
    </a-alert>
  </app-modal>
  <app-modal
    :visible="fileExtractVisible"
    title="提取容器文件"
    width="min(64rem, 94vw)"
    ok-text="提取"
    :ok-loading="fileExtractBusy"
    :ok-button-props="{ disabled: !fileExtractDestination.length }"
    :mask-closable="false"
    @cancel="closeContainerExtraction"
    @close="resetContainerExtraction"
    @before-ok="submitContainerExtraction"
  >
    <div class="space-y-3">
      <a-alert v-if="fileExtractContainer?.running" type="info">
        提取期间容器会继续运行，正在写入的文件可能随时变化。
      </a-alert>
      <a-alert type="warning">
        挂载文件、目录和命名卷会以符号链接指向宿主机上的原始数据。通过链接编辑内容会直接修改原始数据，可能影响此容器下次启动，也可能立即影响正在使用同一挂载的其他容器。
      </a-alert>
      <server-file-browser
        v-if="fileExtractContainer"
        v-model:selection="fileExtractDestination"
        mode="picker"
        :start-directory="fileExtractDirectory"
        :selectable-kinds="['directory']"
        follow-directory
        :picker-disabled="fileExtractBusy"
        @directory-ready="showContainerExtraction"
      />
      <p v-if="fileExtractContainer && fileExtractDestination[0]" class="break-all">
        提取位置 {{ fileExtractDestination[0].replace(/\/$/, '') }}/{{ fileExtractContainer.name }}
      </p>
      <a-alert v-if="fileExtractError" type="error">
        {{ fileExtractError }}
      </a-alert>
    </div>
  </app-modal>
  <docker-file-transfer
    v-if="logContainer && containerDetail?.State === 'running'"
    :key="logContainer"
    v-model:visible="fileTransferOpen"
    :container-id="logContainer"
    :container-name="String(containerDetail?.Names ?? logContainer)"
  />
  <app-modal v-model:visible="packageOpen" :title="packageAction === 'install' ? '安装 Docker' : '卸载 Docker'" :ok-loading="packageBusy" @before-ok="submitPackage">
    <p v-if="packageAction === 'install'">
      通过 Docker 官方软件源安装 Docker Engine 和 Compose。
    </p>
    <p v-else>
      卸载可能中断运行中的容器。容器数据、配置和 Compose 项目目录会保留。
    </p>
    <a-alert v-if="packageError" type="error">
      {{ packageError }}
    </a-alert>
  </app-modal>
  <app-modal v-model:visible="detailOpen" title="Docker 资源详情" :footer="false" expandable>
    <a-spin :loading="detailLoading" class="w-full">
      <a-alert v-if="detailError" type="error">
        {{ detailError }}
      </a-alert>
      <monaco-editor v-else-if="detailOpen && detail" class="app-modal-expand" :model-value="detail" language="json" label="Docker 资源详情" readonly />
    </a-spin>
  </app-modal>
  <app-modal v-model:visible="rawConfigOpen" title="容器配置 JSON" :footer="false" width="min(56rem, 94vw)" expandable>
    <monaco-editor v-if="rawConfigOpen" class="app-modal-expand" :model-value="detail" language="json" label="容器配置 JSON" readonly height="min(34rem, 65dvh)" />
  </app-modal>
</template>

<script setup lang="ts">
import type { DockerHostCapacity, DockerPage } from '@/utils/docker'
import { Message } from '@arco-design/web-vue'
import { IconCheck, IconCopy, IconDelete, IconDown, IconDownload, IconEdit, IconPlus, IconRefresh } from '@arco-design/web-vue/es/icon'
import { computed, onMounted, onUnmounted, ref, useTemplateRef, watch } from 'vue'
import { useRouter } from 'vue-router'
import DockerFileTransfer from '@/components/DockerFileTransfer.vue'
import ServerFileBrowser from '@/components/ServerFileBrowser.vue'
import TerminalCommandModal from '@/components/TerminalCommandModal.vue'
import { formatDockerContainerStatus, formatDockerMemory } from '@/utils/docker'
import { checked, getLastHostDirectory, resolvedPathQuery, resolvePath } from '@/utils/filePaths'

type Resource = Record<string, string | number>

const props = defineProps<{ kind: DockerPage, title: string }>()

async function copyContainerValue(value: string | number, label: string) {
  try {
    await navigator.clipboard.writeText(String(value))
    Message.success(`已复制${label}`)
  }
  catch {
    Message.error('剪贴板不可用，请手动复制')
  }
}

const fields: Partial<Record<DockerPage, [string, string][]>> = {
  containers: [
    ['Names', '容器'],
    ['Image', '镜像'],
    ['Status', '状态'],
    ['Ports', '端口'],
    ['Networks', '网络'],
  ],
  compose: [
    ['Name', '项目'],
    ['Status', '状态'],
    ['ConfigFiles', '配置文件'],
  ],
  images: [
    ['Repository', '镜像'],
    ['Tag', '标签'],
    ['Size', '大小'],
  ],
  networks: [
    ['Name', '网络'],
    ['Driver', '驱动'],
    ['Scope', '范围'],
  ],
  volumes: [
    ['Name', '存储卷'],
    ['Driver', '驱动'],
  ],
}
const columns = computed(() => {
  const items = (fields[props.kind] ?? []).map(([dataIndex, title]) => ({ dataIndex, title }))
  if (props.kind === 'networks' || props.kind === 'volumes') {
    return [
      ...items,
      { title: '操作', slotName: 'resourceActions' },
    ]
  }
  if (props.kind === 'compose') {
    return [
      ...items,
      { title: '操作', slotName: 'composeActions' },
    ]
  }
  return props.kind === 'images'
    ? [
        ...items,
        { title: '操作', slotName: 'imageActions' },
      ]
    : items
})
const rows = ref<Resource[]>([])
const networkAddressing = ref<Record<string, { containers: Record<string, string[]> }>>({})

function containerNetworkNames(value?: string | number) {
  return String(value ?? '').split(',').map(name => name.trim()).filter(Boolean)
}

function containerPortBindings(value?: string | number) {
  const ports = new Set<string>()
  const addresses = new Set<string>()
  for (const binding of String(value ?? '').split(',')) {
    const [host, container] = binding.trim().split(/->|→/)
    if (!host || !container)
      continue
    const separator = host.lastIndexOf(':')
    if (separator >= 0) {
      const address = host.slice(0, separator)
      if (address)
        addresses.add(address.replace(/^\[(.*)\]$/, '$1'))
    }
    ports.add(`${host.slice(separator + 1)} → ${container}`)
  }
  return {
    ports: [...ports].join('\n'),
    addresses: [...addresses].join('\n'),
  }
}
const containerStats = ref<Record<string, { cpu: string, cpuLimit?: string, memory: string, memoryUsage?: string, memoryLimit?: string }>>({})
const dockerHostCapacity = ref<DockerHostCapacity>()
let capacityLoading = false

async function loadDockerHostCapacity() {
  if (capacityLoading || dockerHostCapacity.value)
    return
  capacityLoading = true
  try {
    const response = await fetch('/api/v1/docker/host-capacity')
    if (response.ok)
      dockerHostCapacity.value = await response.json()
  }
  catch {
    // Retry on the next container refresh or when opening the form.
  }
  finally {
    capacityLoading = false
  }
}

function progressFraction(percent: string) {
  const value = Number.parseFloat(percent)
  return Number.isFinite(value)
    ? Math.max(0, Math.min(value / 100, 1))
    : 0
}

function containerMetrics(record: Resource) {
  const stats = containerStats.value[String(record.ID)]
  const cores = Number.parseFloat(stats?.cpu ?? '') / 100
  const limit = Number.parseFloat(stats?.cpuLimit ?? '')
  const host = dockerHostCapacity.value
  const memoryUsage = stats?.memoryUsage
  const [usedMemory, reportedMemory] = memoryUsage?.split(/\s*\/\s*/, 2) ?? []
  const hostMemory = host
    ? formatDockerMemory(host.memory)
    : reportedMemory
  const usedCores = Number.isFinite(cores)
    ? Number(cores.toFixed(4))
    : undefined
  return [
    {
      label: 'CPU',
      percent: limit > 0 && usedCores !== undefined
        ? `${(cores / limit * 100).toFixed(2)}%`
        : stats?.cpu,
      usage: usedCores !== undefined
        ? `${usedCores} 核${limit > 0
          ? ` / ${Number(limit.toFixed(4))} 核`
          : limit === 0
            ? host
              ? ` / 未限额 (${host.cpus} 核)`
              : ' / 未限额'
            : ''}`
        : '',
      title: limit > 0
        ? 'CPU 用量占容器核数限额的比例'
        : '100% 表示占用一个逻辑核心',
    },
    {
      label: '内存',
      percent: stats?.memory,
      usage: stats?.memoryLimit === '0' && usedMemory
        ? `${usedMemory} / 未限额${hostMemory
          ? ` (${hostMemory})`
          : ''}`
        : memoryUsage,
      title: stats?.memoryLimit === '0'
        ? '内存用量占宿主机总内存的比例'
        : '内存用量占限额的比例',
    },
  ]
}
const statsLoading = ref(false)
let statsController: AbortController | undefined
const containerQuery = ref('')
const containerFilter = ref('all')
const containerImageFilter = ref('')
const containerNetworkFilter = ref('')
const containerPortFilter = ref('')
const containerImages = ref<string[]>([])
const containerNetworks = ref<string[]>([])
const containerTotal = ref(0)
const containerTotalPages = ref(0)
const containerCount = ref(0)
const containerRunning = ref(0)
const containerHasNext = ref(false)
const containerPageLoaded = ref(false)
const containerPaging = ref(false)
const containerRefresh = ref(5)
const refreshCountdown = ref(0)
const refreshOptions = [
  { seconds: 0, label: '手动刷新' },
  { seconds: 5, label: '每 5 秒刷新' },
  { seconds: 15, label: '每 15 秒刷新' },
]
const selectedContainers = ref<(string | number)[]>([])
const containerPage = ref(1)
const batchTargets = ref<string[]>([])
const pageRows = computed(() => rows.value)
const pageIDs = computed(() => pageRows.value.map(row => String(row.ID)))
const allPageSelected = computed(() => pageIDs.value.length > 0 && pageIDs.value.every(id => selectedContainers.value.includes(id)))
const somePageSelected = computed(() => pageIDs.value.some(id => selectedContainers.value.includes(id)))

function toggleContainer(id: string | number, checked: boolean) {
  const selected = new Set(selectedContainers.value)
  if (checked)
    selected.add(id)
  else
    selected.delete(id)
  selectedContainers.value = [...selected]
}

function togglePage(checked: boolean | string | number) {
  const ids = new Set(pageIDs.value)
  selectedContainers.value = checked
    ? [
        ...new Set([
          ...selectedContainers.value,
          ...ids,
        ]),
      ]
    : selectedContainers.value.filter(id => !ids.has(String(id)))
}

function changeContainerPage(page: number) {
  containerPage.value = page
  selectedContainers.value = []
  containerPaging.value = true
  void load()
}

watch([
  containerQuery,
  containerFilter,
  containerImageFilter,
  containerNetworkFilter,
  containerPortFilter,
], (_filters, _previous, onCleanup) => {
  if (props.kind !== 'containers')
    return
  const timer = setTimeout(changeContainerPage, 200, 1)
  onCleanup(() => clearTimeout(timer))
})
const containerActions = [
  'start',
  'stop',
  'restart',
  'kill',
  'pause',
  'unpause',
  'rm',
] as const
const loading = ref(false)
const error = ref('')
const imageOpen = ref(false)
const action = ref<'pull' | 'push'>('pull')
const reference = ref('')
const formError = ref('')
const submitting = ref(false)
const detailOpen = ref(false)
const detail = ref('')
const rawConfigOpen = ref(false)
interface ContainerConfig {
  Id?: string
  Image?: string
  Created?: string
  State?: { StartedAt?: string, Running?: boolean, ExitCode?: number }
  Mounts?: { Type: string, Source: string, Destination: string, RW: boolean }[]
}
const containerConfig = ref<ContainerConfig>()
function containerDate(value?: string) {
  if (!value || value.startsWith('0001-'))
    return '—'
  const time = new Date(value)
  return Number.isFinite(time.getTime())
    ? time.toLocaleString()
    : value
}
const detailLoading = ref(false)
const detailError = ref('')
let detailRequest: AbortController | undefined
const settings = ref<{ installed: boolean, running: boolean, version?: string }>()
const packageAction = ref<'install' | 'uninstall'>('install')
const packageOpen = ref(false)
const packageBusy = ref(false)
const packageError = ref('')
const registry = ref({
  registry: '',
  username: '',
  password: '',
  image: '',
})
const registryAction = ref('')
const registryError = ref('')
const actionLabels = {
  create: '新增',
  tag: '添加标签',
  start: '启动',
  stop: '停止',
  restart: '重启',
  kill: '强制停止',
  pause: '暂停',
  unpause: '恢复',
  rm: '删除',
  import: '接管编排',
  prune: '清理容器',
  rename: '重命名',
}
const operation = ref<keyof typeof actionLabels>()
const actionTarget = ref('')
const containerActionEffects: Partial<Record<keyof typeof actionLabels, string>> = {
  start: '容器将开始运行。',
  stop: '容器提供的服务将停止。',
  restart: '容器提供的服务可能短暂中断。',
  kill: '容器进程将立即终止。',
  pause: '容器进程将暂停。',
  unpause: '容器进程将恢复运行。',
  rm: '容器及其可写层将被删除。',
}
const actionContainers = computed<Resource[]>(() => {
  if (props.kind !== 'containers')
    return []
  const ids = batchTargets.value.length
    ? batchTargets.value
    : actionTarget.value
      ? [actionTarget.value]
      : []
  return ids.map(id => rows.value.find(row => String(row.ID) === id) ?? { ID: id, Names: id })
})
const actionName = ref('')
const containerFormOpen = ref(false)
const containerFormId = ref<string>()
function openContainerForm(id?: string) {
  void loadDockerHostCapacity()
  containerFormId.value = id
  containerFormOpen.value = true
}
const actionBusy = ref(false)
const actionError = ref('')
let request: AbortController | undefined
const logContainer = ref('')
const containerDetailTab = ref('logs')
const containerFilesOpened = ref(false)
const fileTransferOpen = ref(false)
const fileExtractContainer = ref<{ id: string, name: string, running: boolean }>()
const fileExtractVisible = ref(false)
const fileExtractPreparing = ref(false)
const fileExtractDestination = ref<string[]>([])
const fileExtractDirectory = ref('/')
const fileExtractBusy = ref(false)
const fileExtractError = ref('')
watch(containerDetailTab, (tab) => {
  if (tab === 'files')
    containerFilesOpened.value = true
})
const router = useRouter()
const openingMount = ref('')
const containerTerminalModal = useTemplateRef('container-terminal-modal')
const containerDetailSnapshot = ref<Resource>()
const containerDetail = computed(() => rows.value.find(row => String(row.ID) === logContainer.value) ?? containerDetailSnapshot.value)
const containerToolStatus = ref<'missing' | 'ready' | 'conflict' | 'insufficient-memory' | ''>('')
const containerToolMinimumMemoryMiB = ref(0)
const containerToolDialog = ref<'inject' | 'remove'>()
const containerToolError = ref('')
const containerToolBusy = ref(false)
let containerToolRequest: AbortController | undefined

async function changeContainerTool(action: 'tool' | 'inject' | 'remove' = 'tool') {
  containerToolRequest?.abort()
  const request = new AbortController()
  containerToolRequest = request
  containerToolBusy.value = true
  containerToolError.value = ''
  try {
    const response = await checked(await fetch(`/api/v1/docker/containers/${encodeURIComponent(logContainer.value)}/files/${action}`, {
      method: action === 'tool'
        ? 'GET'
        : 'POST',
      signal: request.signal,
    }))
    const { state, minimumMemoryMiB } = await response.json() as { state: typeof containerToolStatus.value, minimumMemoryMiB: number }
    if (request.signal.aborted)
      return false
    containerToolStatus.value = state
    containerToolMinimumMemoryMiB.value = minimumMemoryMiB
    if (action === 'inject' && state === 'ready')
      Message.success('管理工具已注入')
    if (action === 'remove' && state === 'missing')
      Message.success('管理工具已移除')
    return true
  }
  catch (error) {
    if (!request.signal.aborted) {
      containerToolError.value = error instanceof Error
        ? error.message
        : '无法检查容器管理工具'
    }
    return false
  }
  finally {
    if (!request.signal.aborted)
      containerToolBusy.value = false
  }
}

async function confirmContainerTool() {
  if (!containerToolDialog.value || containerToolBusy.value)
    return false
  if (!await changeContainerTool(containerToolDialog.value))
    return false
  containerToolDialog.value = undefined
  return true
}

watch([
  logContainer,
  containerDetailTab,
  () => containerDetail.value?.State,
], ([id, tab, state]) => {
  containerToolRequest?.abort()
  containerToolStatus.value = ''
  containerToolError.value = ''
  containerToolBusy.value = false
  containerToolDialog.value = undefined
  if (id && tab === 'files' && state === 'running')
    void changeContainerTool()
})
const canExtractStoppedContainer = computed(() => containerDetail.value?.State === 'exited' || containerDetail.value?.State === 'created')
const canExtractContainerFiles = computed(() => canExtractStoppedContainer.value || (
  containerDetail.value?.State === 'running' && ['missing', 'insufficient-memory'].includes(containerToolStatus.value)
))
watch(() => containerDetail.value?.State, (state) => {
  if (state !== 'running')
    fileTransferOpen.value = false
})
const followLogs = ref(true)
const logRange = ref<number[]>([])
const logRangeShortcuts = [
  {
    label: '近 1 小时',
    value: () => recentLogRange(60 * 60 * 1000),
  },
  {
    label: '今天',
    value: () => {
      const end = new Date()
      const start = new Date(end)
      start.setHours(0, 0, 0, 0)
      return [start, end]
    },
  },
  {
    label: '近 3 天',
    value: () => recentLogRange(3 * 24 * 60 * 60 * 1000),
  },
  {
    label: '近 1 月',
    value: () => {
      const end = new Date()
      const start = new Date(end)
      start.setDate(1)
      start.setMonth(start.getMonth() - 1)
      const lastDay = new Date(start.getFullYear(), start.getMonth() + 1, 0).getDate()
      start.setDate(Math.min(end.getDate(), lastDay))
      return [start, end]
    },
  },
]
const logExportRange = computed(() => {
  const [start, end] = logRange.value
  if (start === undefined || end === undefined || !Number.isFinite(start) || !Number.isFinite(end) || start >= end)
    return
  return {
    since: new Date(start).toISOString(),
    until: new Date(end).toISOString(),
  }
})
const exportingLogs = ref(false)
const liveContainerLogs = computed(() => followLogs.value && !logRange.value.length)
const logError = ref('')
interface ContainerLog { cursor: string, message: string, timestamp: string }
const logs = ref<ContainerLog[]>([])
const historyLoading = ref(false)
let historyStream: EventSource | undefined
let historyExhausted = false
let logSequence = 0

function recentLogRange(duration: number) {
  const end = Date.now()
  return [
    new Date(end - duration),
    new Date(end),
  ]
}

async function exportContainerLogs() {
  const id = logContainer.value
  const range = logExportRange.value
  if (!id || !range || exportingLogs.value)
    return
  const name = String(containerDetail.value?.Names || id)
  exportingLogs.value = true
  try {
    if (typeof DecompressionStream === 'undefined')
      throw new TypeError('当前浏览器不支持解压日志，请使用支持 gzip 解压的浏览器')
    const query = new URLSearchParams(range)
    const response = await fetch(`/api/v1/docker/containers/${encodeURIComponent(id)}/logs/export?${query}`)
    if (!response.ok) {
      const result = await response.json().catch(() => ({})) as { error?: string }
      throw new Error(result.error || '导出容器日志失败')
    }
    if (!response.body)
      throw new Error('日志下载响应为空')
    const stream = response.body.pipeThrough(new DecompressionStream('gzip'))
    const blob = await new Response(stream, {
      headers: { 'Content-Type': 'text/plain;charset=utf-8' },
    }).blob()
    const url = URL.createObjectURL(blob)
    const link = document.createElement('a')
    link.href = url
    link.download = `${name.replace(/[^\w.-]+/g, '_')}-${range.since.slice(0, 10)}.log`
    link.click()
    window.setTimeout(() => URL.revokeObjectURL(url), 30_000)
  }
  catch (error) {
    Message.error(error instanceof Error
      ? error.message
      : '导出容器日志失败')
  }
  finally {
    exportingLogs.value = false
  }
}

function containerLogEntry(event: MessageEvent<string>): ContainerLog {
  const data = JSON.parse(event.data) as Omit<ContainerLog, 'cursor'>
  return {
    ...data,
    cursor: String(++logSequence),
  }
}

function loadOlderContainerLogs() {
  const before = logs.value.find(entry => entry.timestamp)?.timestamp
  const since = logRange.value[0]
  if (!before || !logContainer.value || liveContainerLogs.value || historyStream || historyExhausted)
    return
  if (since !== undefined && Date.parse(before) <= since) {
    historyExhausted = true
    return
  }
  const query = new URLSearchParams({ before })
  if (since !== undefined)
    query.set('since', new Date(since).toISOString())
  const stream = new EventSource(`/api/v1/docker/containers/${encodeURIComponent(logContainer.value)}/logs?${query}`)
  historyStream = stream
  historyLoading.value = true
  logError.value = ''
  const older: ContainerLog[] = []
  const finish = (failed: boolean) => {
    stream.close()
    if (historyStream !== stream)
      return
    historyStream = undefined
    historyLoading.value = false
    if (failed) {
      logError.value = '无法读取更早的容器日志'
      return
    }
    historyExhausted = older.length < 250
    logs.value = [
      ...older,
      ...logs.value,
    ]
  }
  stream.addEventListener('log', event => older.push(containerLogEntry(event)))
  stream.addEventListener('log-end', () => finish(false))
  stream.addEventListener('log-error', () => finish(true))
  stream.onerror = () => finish(true)
}

watch([
  logContainer,
  containerDetailTab,
  logRange,
], ([id, tab, range], _previous, onCleanup) => {
  logs.value = []
  logError.value = ''
  historyExhausted = false
  if (!id || tab !== 'logs')
    return
  let pending: typeof logs.value = []
  let frame: number | undefined
  let initialTimer: number | undefined
  let initialDeadline = 0
  let initialBatch = true
  const query = new URLSearchParams({
    follow: String(!range.length),
  })
  const [since, until] = range
  if (since !== undefined && until !== undefined) {
    query.set('since', new Date(since).toISOString())
    query.set('until', new Date(until).toISOString())
  }
  const stream = new EventSource(`/api/v1/docker/containers/${encodeURIComponent(id)}/logs?${query}`)
  function flushLogs() {
    window.clearTimeout(initialTimer)
    initialBatch = false
    frame = undefined
    if (!pending.length)
      return
    logs.value = [
      ...logs.value,
      ...pending,
    ]
    if (liveContainerLogs.value)
      logs.value = logs.value.slice(-2000)
    pending = []
  }
  stream.addEventListener('log', (event) => {
    pending.push(containerLogEntry(event))
    if (initialBatch && !range.length) {
      const now = performance.now()
      initialDeadline ||= now + 500
      window.clearTimeout(initialTimer)
      if (pending.length >= 250 || now >= initialDeadline)
        flushLogs()
      else
        initialTimer = window.setTimeout(flushLogs, Math.min(100, initialDeadline - now))
      return
    }
    frame ??= requestAnimationFrame(flushLogs)
  })
  stream.addEventListener('log-error', () => {
    logError.value = '读取 Docker 日志失败'
    stream.close()
  })
  stream.addEventListener('log-end', () => {
    if (initialBatch)
      flushLogs()
    stream.close()
  })
  stream.onerror = () => {
    logError.value = '日志连接已断开，请重新打开日志'
    stream.close()
  }
  onCleanup(() => {
    stream.close()
    historyStream?.close()
    historyStream = undefined
    historyLoading.value = false
    window.clearTimeout(initialTimer)
    if (frame !== undefined)
      cancelAnimationFrame(frame)
  })
})

async function loadContainerStats() {
  if (statsController)
    return
  const controller = new AbortController()
  statsController = controller
  statsLoading.value = true
  try {
    const response = await fetch('/api/v1/docker/containers/stats', { signal: controller.signal })
    const stats = response.ok
      ? await response.json()
      : {}
    if (!controller.signal.aborted)
      containerStats.value = stats
  }
  catch {
    if (!controller.signal.aborted)
      containerStats.value = {}
  }
  finally {
    if (statsController === controller) {
      statsController = undefined
      statsLoading.value = false
    }
  }
}

function resetContainerStats() {
  statsController?.abort()
  statsController = undefined
  statsLoading.value = false
  containerStats.value = {}
}

function legacyContainerPage(items: Resource[]) {
  const query = containerQuery.value.trim().toLowerCase()
  const filtered = items.filter((row) => {
    const published = Boolean(containerPortBindings(row.Ports).ports)
    return (containerFilter.value === 'all' || row.State === containerFilter.value)
      && (!containerImageFilter.value || row.Image === containerImageFilter.value)
      && (!containerNetworkFilter.value || containerNetworkNames(row.Networks).includes(containerNetworkFilter.value))
      && (!containerPortFilter.value || published === (containerPortFilter.value === 'published'))
      && [row.Names, row.Image, row.Ports].some(value => String(value ?? '').toLowerCase().includes(query))
  }).sort((left, right) => String(left.Names).localeCompare(String(right.Names)))
  const totalPages = Math.ceil(filtered.length / 10)
  const page = Math.min(containerPage.value, Math.max(1, totalPages))
  return {
    items: filtered.slice((page - 1) * 10, page * 10),
    page,
    total: filtered.length,
    totalPages,
    hasNext: page < totalPages,
    containerCount: items.length,
    running: items.filter(row => row.State === 'running').length,
    images: [
      ...new Set(items.map(row => String(row.Image ?? '')).filter(Boolean)),
    ].sort(),
    networks: [
      ...new Set(items.flatMap(row => containerNetworkNames(row.Networks))),
    ].sort(),
  }
}

async function load() {
  request?.abort()
  const controller = new AbortController()
  request = controller
  if (props.kind === 'containers') {
    void loadContainerStats()
    void loadDockerHostCapacity()
    void fetch('/api/v1/docker/networks/addressing', { signal: controller.signal })
      .then(async (response) => {
        if (!response.ok)
          return
        const addressing = await response.json()
        if (!controller.signal.aborted)
          networkAddressing.value = addressing
      })
      .catch(() => {})
  }
  error.value = ''
  loading.value = true
  try {
    const isSettings = props.kind === 'settings'
    const path = isSettings
      ? 'settings'
      : `resources/${props.kind}`
    const query = props.kind === 'containers'
      ? `?${new URLSearchParams({
        page: String(containerPage.value),
        pageSize: '10',
        q: containerQuery.value,
        state: containerFilter.value,
        image: containerImageFilter.value,
        network: containerNetworkFilter.value,
        ports: containerPortFilter.value,
      })}`
      : ''
    const response = await fetch(`/api/v1/docker/${path}${query}`, { signal: controller.signal })
    if (!response.ok)
      throw new Error((await response.json().catch(() => null))?.error ?? '无法读取 Docker 资源')
    const payload = await response.json()
    const result = props.kind === 'containers' && Array.isArray(payload)
      ? legacyContainerPage(payload)
      : payload
    if (!controller.signal.aborted) {
      if (isSettings) {
        settings.value = result
      }
      else if (props.kind === 'containers') {
        if (!Array.isArray(result.items))
          throw new Error('当前后端不支持容器分页，请更新后端')
        rows.value = result.items
        containerPage.value = result.page
        containerTotal.value = result.total
        containerTotalPages.value = result.totalPages
        containerHasNext.value = result.hasNext
        containerCount.value = result.containerCount
        containerRunning.value = result.running
        containerImages.value = result.images
        containerNetworks.value = result.networks
        containerPageLoaded.value = true
      }
      else {
        rows.value = ((result ?? []) as Resource[]).map((item, key) => ({ ...item, key }))
      }
    }
  }
  catch (cause) {
    if (!controller.signal.aborted) {
      error.value = cause instanceof Error
        ? cause.message
        : '无法读取 Docker 资源'
    }
  }
  finally {
    if (!controller.signal.aborted) {
      loading.value = false
      containerPaging.value = false
    }
  }
}

async function applyRegistry(next: 'login' | 'logout' | 'check') {
  registryAction.value = next
  registryError.value = ''
  const { registry: host, username, password, image } = registry.value
  registry.value.password = ''
  try {
    const response = await fetch(`/api/v1/docker/registry/${next}`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(next === 'login'
        ? {
            registry: host.trim(),
            username,
            password,
          }
        : {
            registry: host.trim(),
            image: image.trim(),
          }),
    })
    if (!response.ok)
      throw new Error((await response.json().catch(() => null))?.error ?? '仓库操作失败')
    Message.success({ login: '登录成功', logout: '已退出仓库', check: '镜像访问检查通过' }[next])
  }
  catch (cause) {
    registryError.value = cause instanceof Error
      ? cause.message
      : '仓库操作失败'
  }
  finally {
    registryAction.value = ''
  }
}

function imageReference(record: Resource) {
  return record.Repository === '<none>' || record.Tag === '<none>'
    ? ''
    : `${record.Repository}:${record.Tag}`
}

async function openMountSource(path: string) {
  if (openingMount.value)
    return
  const container = logContainer.value
  openingMount.value = path
  try {
    const target = await resolvePath(path)
    if (logContainer.value === container) {
      await router.push({
        name: 'files',
        query: resolvedPathQuery(target),
      })
    }
  }
  catch (cause) {
    if (logContainer.value === container) {
      Message.error(cause instanceof Error
        ? cause.message
        : '无法打开挂载来源')
    }
  }
  finally {
    openingMount.value = ''
  }
}

function openContainerTerminal(record: Resource) {
  const id = String(record.ID)
  if (record.State !== 'running' || !/^[\da-f]{12,64}$/i.test(id))
    return
  containerTerminalModal.value?.open({
    title: '打开容器终端',
    okText: '打开',
    choice: {
      label: '容器 Shell',
      values: ['/bin/bash', '/bin/sh'],
      storageKey: 'docker-shell',
    },
    command: shell => `docker exec -it ${id} ${shell}`,
  })
}

function openContainerDetail(record: Resource) {
  containerFilesOpened.value = false
  containerDetailTab.value = 'logs'
  containerDetailSnapshot.value = record
  followLogs.value = true
  logRange.value = []
  logContainer.value = String(record.ID)
  void openDetail(logContainer.value)
}

function openContainerExtraction() {
  if (!canExtractContainerFiles.value || !containerDetail.value || fileExtractContainer.value)
    return
  fileExtractPreparing.value = true
  fileExtractDestination.value = []
  fileExtractDirectory.value = getLastHostDirectory()
  fileExtractError.value = ''
  fileExtractContainer.value = {
    id: logContainer.value,
    name: String(containerDetail.value.Names),
    running: containerDetail.value.State === 'running',
  }
}

function showContainerExtraction() {
  if (!fileExtractPreparing.value)
    return
  fileExtractPreparing.value = false
  fileExtractVisible.value = true
}

function resetContainerExtraction() {
  if (!fileExtractVisible.value)
    fileExtractContainer.value = undefined
}

function closeContainerExtraction() {
  if (fileExtractBusy.value)
    return
  if (fileExtractPreparing.value) {
    fileExtractPreparing.value = false
    resetContainerExtraction()
    return
  }
  fileExtractVisible.value = false
}

async function submitContainerExtraction() {
  const container = fileExtractContainer.value
  const destination = fileExtractDestination.value[0]
  if (!container || !destination || fileExtractBusy.value)
    return false
  fileExtractBusy.value = true
  fileExtractError.value = ''
  try {
    const response = await fetch(`/api/v1/docker/containers/${encodeURIComponent(container.id)}/files/extract`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ destination }),
    })
    if (!response.ok)
      throw new Error((await response.json().catch(() => null))?.error ?? '无法提交提取任务')
    fileExtractVisible.value = false
    Message.success('提取已排队，可在后台任务中查看')
    return true
  }
  catch (cause) {
    fileExtractError.value = cause instanceof Error
      ? cause.message
      : '无法提交提取任务'
    return false
  }
  finally {
    fileExtractBusy.value = false
  }
}

function closeContainerDetail() {
  closeContainerExtraction()
  fileTransferOpen.value = false
  rawConfigOpen.value = false
  logContainer.value = ''
  containerDetailSnapshot.value = undefined
  detailRequest?.abort()
}

async function openDetail(id: string) {
  detailRequest?.abort()
  const controller = new AbortController()
  detailRequest = controller
  detailLoading.value = true
  detailError.value = ''
  detail.value = ''
  containerConfig.value = undefined
  if (props.kind !== 'containers')
    detailOpen.value = true
  try {
    const response = await fetch(`/api/v1/docker/resources/${props.kind}/detail/${encodeURIComponent(id)}`, { signal: controller.signal })
    if (!response.ok)
      throw new Error((await response.json().catch(() => null))?.error ?? '无法读取资源详情')
    const resource = await response.json()
    if (!controller.signal.aborted) {
      detail.value = JSON.stringify(resource, null, 2)
      if (props.kind === 'containers')
        containerConfig.value = resource
    }
  }
  catch (cause) {
    if (!controller.signal.aborted)
      detailError.value = (cause as Error).message
  }
  finally {
    if (!controller.signal.aborted)
      detailLoading.value = false
  }
}

function openPackage(next: 'install' | 'uninstall') {
  packageError.value = ''
  packageAction.value = next
  packageOpen.value = true
}

async function submitPackage() {
  if (packageBusy.value)
    return false
  packageBusy.value = true
  packageError.value = ''
  try {
    const response = await fetch(`/api/v1/docker/settings/tasks/${packageAction.value}`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
    })
    if (!response.ok)
      throw new Error((await response.json().catch(() => null))?.error ?? '无法提交 Docker 软件包任务')
    const task: { id: string } = await response.json()
    window.dispatchEvent(new CustomEvent('easy-deploy:open-task', { detail: task.id }))
    return true
  }
  catch (cause) {
    packageError.value = (cause as Error).message
    return false
  }
  finally {
    packageBusy.value = false
  }
}

function openAction(next: keyof typeof actionLabels, target = '') {
  batchTargets.value = []
  actionTarget.value = target
  actionName.value = ''
  actionError.value = ''
  operation.value = next
}

function openBatch(next: typeof containerActions[number]) {
  openAction(next)
  batchTargets.value = selectedContainers.value.map(String)
}

function commonContainerActions(state: Resource[string] | undefined): (typeof containerActions)[number][] {
  switch (state) {
    case 'running': return ['stop', 'restart']
    case 'restarting': return ['stop']
    case 'paused': return ['unpause']
    case 'created':
    case 'exited': return ['start']
    default: return []
  }
}

async function submitAction() {
  const next = operation.value
  if (!next || actionBusy.value)
    return false
  actionBusy.value = true
  actionError.value = ''
  try {
    const path = next === 'import'
      ? `compose/projects/${encodeURIComponent(actionTarget.value)}/import`
      : `resources/${props.kind}/actions`
    const response = await fetch(`/api/v1/docker/${path}`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        action: next,
        targets: batchTargets.value,
        target: next === 'create'
          ? actionName.value.trim()
          : actionTarget.value,
        name: next === 'tag' || next === 'rename'
          ? actionName.value.trim()
          : '',
      }),
    })
    if (!response.ok)
      throw new Error((await response.json().catch(() => null))?.error ?? 'Docker 操作失败')
    if (response.status === 202) {
      const task: { id: string } = await response.json()
      window.dispatchEvent(new CustomEvent('easy-deploy:open-task', { detail: task.id }))
    }
    else {
      Message.success(`${actionLabels[next]}成功`)
    }
    operation.value = undefined
    if (props.kind === 'containers' && ((next === 'rm' && (actionTarget.value === logContainer.value || batchTargets.value.includes(logContainer.value))) || next === 'prune'))
      closeContainerDetail()
    selectedContainers.value = []
    if (response.status !== 202)
      void load()
    return true
  }
  catch (cause) {
    actionError.value = cause instanceof Error
      ? cause.message
      : 'Docker 操作失败'
    return false
  }
  finally {
    actionBusy.value = false
  }
}

function openImage(operation: 'pull' | 'push', value = '') {
  action.value = operation
  reference.value = value
  formError.value = ''
  imageOpen.value = true
}

async function submitImage() {
  submitting.value = true
  formError.value = ''
  try {
    const response = await fetch(`/api/v1/docker/images/${action.value}`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        reference: reference.value.trim(),
      }),
    })
    if (!response.ok)
      throw new Error((await response.json().catch(() => null))?.error ?? '无法提交镜像任务')
    const task: { id: string } = await response.json()
    window.dispatchEvent(new CustomEvent('easy-deploy:open-task', { detail: task.id }))
    return true
  }
  catch (cause) {
    formError.value = cause instanceof Error
      ? cause.message
      : '无法提交镜像任务'
    return false
  }
  finally {
    submitting.value = false
  }
}

watch(() => props.kind, () => {
  containerPage.value = 1
  containerPageLoaded.value = false
  containerPaging.value = false
  networkAddressing.value = {}
  resetContainerStats()
  selectedContainers.value = []
  closeContainerDetail()
  request?.abort()
  rows.value = []
  error.value = ''
  loading.value = false
  if (columns.value.length || props.kind === 'settings')
    void load()
}, { immediate: true })

watch([
  () => props.kind,
  containerRefresh,
  loading,
], ([kind, seconds, busy], _previous, onCleanup) => {
  refreshCountdown.value = seconds
  if (kind !== 'containers' || !seconds || busy)
    return
  const deadline = Date.now() + seconds * 1000
  const timer = setInterval(() => {
    refreshCountdown.value = Math.max(0, Math.ceil((deadline - Date.now()) / 1000))
    if (!refreshCountdown.value && !loading.value)
      void load()
  }, 250)
  onCleanup(() => clearInterval(timer))
})

function refreshAfterTask(event: Event) {
  const kind = (event as CustomEvent<string>).detail
  if ((props.kind === 'settings' && /^(?:docker-package-|docker-service-|docker-cleanup)/.test(kind))
    || (props.kind === 'containers' && kind.startsWith('docker-container-'))
    || (props.kind === 'images' && kind.startsWith('docker-image-'))
    || (props.kind === 'networks' && kind === 'docker-network-action')
    || (props.kind === 'volumes' && kind === 'docker-volume-action')
    || (props.kind === 'compose' && kind.startsWith('docker-compose-'))) {
    void load()
  }
}

onMounted(() => window.addEventListener('easy-deploy:docker-updated', refreshAfterTask))
onUnmounted(() => {
  detailRequest?.abort()
  resetContainerStats()
  request?.abort()
  window.removeEventListener('easy-deploy:docker-updated', refreshAfterTask)
})
</script>
