<template>
  <section class="grid min-w-0 grid-cols-1 gap-5">
    <header class="flex items-center justify-between gap-3">
      <h1 class="m-0 text-2xl font-semibold">
        磁盘管理
      </h1>
      <a-button :loading="loading" @click="refresh">
        <template #icon>
          <icon-refresh />
        </template>
        刷新
      </a-button>
    </header>
    <a-alert v-if="error" type="error">
      {{ error }}
    </a-alert>
    <a-card title="挂载列表">
      <a-alert v-if="mountListError" class="mb-3" type="warning">
        {{ mountListError }}
      </a-alert>
      <a-alert v-if="inventory?.configError" class="mb-3" type="warning">
        {{ inventory.configError }}
      </a-alert>
      <responsive-management-list
        :page="mountPage.page"
        :page-size="mountPage.pageSize"
        :total="mountPage.total"
        :total-pages="mountPage.totalPages"
        :has-next="mountPage.hasNext"
        :loading="mountLoading"
        :initial-loading="mountInitialLoading"
        @page-change="loadMountPage"
        @page-size-change="loadMountPage(1, $event)"
      >
        <template #table>
          <a-table :data="mountPage.items" :loading="mountLoading" :pagination="false" :scroll="{ x: 860 }" :row-key="mountKey">
            <template #columns>
              <a-table-column title="挂载点" :width="180">
                <template #cell="{ record }">
                  <router-link :to="filesAt(record.path)" class="break-all text-[rgb(var(--link-6))]">{{ record.path }}</router-link>
                </template>
              </a-table-column>
              <a-table-column title="来源" :width="136">
                <template #cell="{ record }">
                  <a-tooltip :content="record.source">
                    <span class="block min-w-0 truncate" tabindex="0">{{ record.source }}</span>
                  </a-tooltip>
                </template>
              </a-table-column>
              <a-table-column title="文件系统" data-index="type" :width="105" />
              <a-table-column title="已用 / 总计">
                <template #cell="{ record }">
                  <template v-if="record.pending">
                    —
                  </template>
                  <template v-else>
                    <div class="flex flex-wrap gap-x-1">
                      <span class="whitespace-nowrap">{{ formatBytes(record.bytes ? record.used : undefined) }} / {{ formatBytes(record.bytes || undefined) }}</span>
                      <span v-if="record.available != null" class="whitespace-nowrap text-[var(--color-text-2)]">（可用 {{ formatBytes(record.available) }}）</span>
                    </div>
                    <a-progress v-if="record.bytes > 0" :percent="usage(record)" size="small" aria-label="已用空间比例">
                      <template #text>
                        {{ usagePercent.format(usage(record)) }}
                      </template>
                    </a-progress>
                  </template>
                </template>
              </a-table-column>
              <a-table-column title="状态" :width="125">
                <template #cell="{ record }">
                  <div>{{ mountStatus(record) }}</div>
                  <div v-if="mountBootStatus(record)" class="text-xs text-[var(--color-text-2)]">
                    {{ mountBootStatus(record) }}
                  </div>
                </template>
              </a-table-column>
              <a-table-column title="开机自动挂载" :width="132">
                <template #cell="{ record }">
                  <a-switch
                    size="small"
                    :aria-label="`${record.path} 开机自动挂载`"
                    :model-value="isAutomaticMount(record)"
                    :disabled="!canToggleAutomaticMount(record) || !!automaticMountPending"
                    :loading="automaticMountPending === mountKey(record)"
                    @change="toggleAutomaticMount(record, $event === true)"
                  />
                </template>
              </a-table-column>
              <a-table-column title="操作" :width="82">
                <template #cell="{ record }">
                  <a-button v-if="record.canUnmount" size="mini" status="warning" @click="openUnmount(record)">
                    卸载
                  </a-button>
                  <span v-else>—</span>
                </template>
              </a-table-column>
            </template>
          </a-table>
        </template>
        <template #cards>
          <div v-if="mountPage.items.length" class="grid gap-3 @min-[38rem]:grid-cols-2">
            <a-card v-for="entry in mountPage.items" :key="mountKey(entry)" size="small">
              <router-link :to="filesAt(entry.path)" class="break-all text-[rgb(var(--link-6))]">{{ entry.path }}</router-link>
              <a-tooltip :content="entry.source">
                <span class="mt-1 block truncate text-sm" tabindex="0">{{ entry.source }}</span>
              </a-tooltip>
              <div class="mt-1 text-sm text-[var(--color-text-2)]">
                {{ entry.type }} · {{ mountStatus(entry) }}
              </div>
              <template v-if="!entry.pending && entry.bytes > 0">
                <div class="mt-1 text-sm">
                  已用 {{ formatBytes(entry.used) }} / {{ formatBytes(entry.bytes) }}<span v-if="entry.available != null" class="text-[var(--color-text-2)]">（可用 {{ formatBytes(entry.available) }}）</span>
                </div>
                <a-progress :percent="usage(entry)" size="small" aria-label="已用空间比例">
                  <template #text>
                    {{ usagePercent.format(usage(entry)) }}
                  </template>
                </a-progress>
              </template>
              <div v-if="mountBootStatus(entry)" class="mt-1 text-xs text-[var(--color-text-2)]">
                {{ mountBootStatus(entry) }}
              </div>
              <div class="mt-2 flex flex-wrap items-center justify-between gap-2">
                <label class="flex items-center gap-2 text-xs">
                  开机自动挂载
                  <a-switch
                    size="small"
                    :model-value="isAutomaticMount(entry)"
                    :disabled="!canToggleAutomaticMount(entry) || !!automaticMountPending"
                    :loading="automaticMountPending === mountKey(entry)"
                    @change="toggleAutomaticMount(entry, $event === true)"
                  />
                </label>
                <a-button v-if="entry.canUnmount" size="mini" status="warning" @click="openUnmount(entry)">
                  卸载
                </a-button>
              </div>
            </a-card>
          </div>
          <a-empty v-else description="暂无挂载点" />
        </template>
      </responsive-management-list>
    </a-card>

    <a-card title="磁盘与分区">
      <a-skeleton v-if="loading && !inventory" animation>
        <a-skeleton-line :rows="4" />
      </a-skeleton>
      <template v-if="inventory">
        <a-alert v-if="inventory.diskError" class="mb-3" type="warning">
          {{ inventory.diskError }}
        </a-alert>
        <div class="grid min-w-0 gap-4 lg:min-h-[30rem] lg:grid-cols-[minmax(12rem,1fr)_minmax(0,3fr)]">
          <div v-if="tree.length" class="relative min-w-0 rounded border border-solid border-divider">
            <a-scrollbar outer-class="lg:absolute lg:inset-0" class="max-h-96 overflow-auto p-2 lg:h-full lg:max-h-none">
              <a-tree :data="tree" :selected-keys="selectedKey ? [selectedKey] : []" :default-expand-all="true" @select="selectNode" @expand="selectExpandedCategory" />
            </a-scrollbar>
          </div>
          <a-empty v-else description="暂无磁盘设备" />
          <section v-if="selected" class="min-w-0 rounded border border-solid border-divider p-4">
            <h2 class="mt-0 mb-3 text-base">
              {{ selected.title }}
            </h2>
            <div v-if="selected.key === 'devices'" class="flex flex-col gap-3 text-sm text-[var(--color-text-2)]">
              <p class="m-0">
                Device 按 Linux 识别到的块设备关系展示磁盘、分区和它们承载的设备。
              </p>
              <dl class="m-0 grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-2">
                <dt class="font-medium text-[var(--color-text-1)]">
                  设备命名
                </dt>
                <dd class="m-0">
                  <dl class="m-0 grid grid-cols-1 gap-x-3 gap-y-2 sm:grid-cols-[auto_minmax(0,1fr)]">
                    <dt><code>/dev/sda</code></dt>
                    <dd class="m-0">
                      SCSI 磁盘命名。SATA、SAS、USB 存储和虚拟 SCSI 磁盘也常用这个前缀。<code>a</code>、<code>b</code> 是设备编号。
                    </dd>
                    <dt><code>/dev/nvme0n1</code></dt>
                    <dd class="m-0">
                      NVMe 块设备。<code>nvme0</code> 是控制器编号，<code>n1</code> 是命名空间编号。
                    </dd>
                    <dt><code>/dev/mmcblk0</code></dt>
                    <dd class="m-0">
                      SD 卡或 eMMC。<code>0</code> 是块设备编号。通过 USB 读卡器接入时，也可能显示为 <code>sd*</code>。
                    </dd>
                    <dt><code>/dev/vda</code>、<code>/dev/xvda</code></dt>
                    <dd class="m-0">
                      分别用于 VirtIO 块设备和 Xen 虚拟磁盘。末尾字母是设备编号。
                    </dd>
                    <dt><code>/dev/loop0</code>、<code>/dev/sr0</code></dt>
                    <dd class="m-0">
                      <code>loop</code> 把镜像等文件作为块设备使用。<code>sr</code> 常见于光驱和虚拟光驱。末尾数字是设备编号。
                    </dd>
                    <dt><code>/dev/md0</code>、<code>/dev/dm-0</code></dt>
                    <dd class="m-0">
                      <code>md</code> 是 Linux 软件 RAID 设备。<code>dm</code> 是设备映射器，LVM 和加密卷常通过 <code>/dev/mapper/</code> 下的名称访问。
                    </dd>
                  </dl>
                </dd>
                <dt class="font-medium text-[var(--color-text-1)]">
                  分区
                </dt>
                <dd class="m-0">
                  <code>/dev/sda3</code> 是 <code>sda</code> 的第 3 个分区。设备名已经以数字结尾时，通常用 <code>p</code> 分隔，例如 <code>/dev/nvme0n1p1</code> 和 <code>/dev/mmcblk0p1</code>。
                </dd>
                <dt class="font-medium text-[var(--color-text-1)]">
                  设备与挂载点
                </dt>
                <dd class="m-0">
                  <code>/dev</code> 下的路径用于访问设备。设备上的文件系统挂载到 <code>/mnt/data</code> 等目录后，就能从该目录访问文件。
                </dd>
              </dl>
            </div>
            <div v-if="selected.key === 'lvm'" class="flex flex-col gap-3 text-sm text-[var(--color-text-2)]">
              <p class="m-0">
                LVM（逻辑卷管理）可以把一块或多块磁盘的容量汇集起来，再按需要分给不同的逻辑卷。
              </p>
              <dl class="m-0 grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-2">
                <dt class="font-medium text-[var(--color-text-1)]">
                  物理卷（PV）
                </dt>
                <dd class="m-0">
                  为 LVM 提供容量的磁盘或分区。在左侧设备树中选择对应设备进行管理。
                </dd>
                <dt class="font-medium text-[var(--color-text-1)]">
                  卷组（VG）
                </dt>
                <dd class="m-0">
                  由物理卷组成的容量池。选择卷组可查看成员和剩余容量，也可新建逻辑卷。
                </dd>
                <dt class="font-medium text-[var(--color-text-1)]">
                  逻辑卷（LV）
                </dt>
                <dd class="m-0">
                  <p class="m-0">
                    从卷组分配出来的虚拟块设备。选择逻辑卷可查看文件系统和挂载点。
                  </p>
                  <div class="mt-3 space-y-2">
                    <div class="font-medium text-[var(--color-text-1)]">
                      卷布局
                    </div>
                    <p class="m-0">
                      创建逻辑卷时选择布局。同一卷组可以容纳不同布局的逻辑卷。
                      <code>n</code> 表示参与的物理卷数量，<code>C</code> 表示各成员可分配容量中的最小值。公式未扣除 RAID 元数据和对齐开销。
                    </p>
                    <dl class="m-0 grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-2">
                      <template v-for="layout in lvLayouts" :key="layout.id">
                        <dt class="font-medium text-[var(--color-text-1)]">
                          {{ layout.label }}
                        </dt>
                        <dd class="m-0">
                          {{ layout.description }}
                        </dd>
                      </template>
                    </dl>
                    <p class="m-0">
                      面板当前按每种布局的表列最低成员数创建。同一块硬盘上的多个物理卷无法防护整盘故障。
                    </p>
                  </div>
                </dd>
              </dl>
            </div>
            <div v-if="segments.length" class="mb-4 flex" role="group" aria-label="分区容量示意">
              <div
                v-for="(segment, index) in segments"
                :key="segment.key"
                class="basis-0"
                :class="[
                  segment.device ? 'min-w-3' : 'min-w-0',
                  { 'ml-1.5': index > 0
                    && (index > 1 || segments[0]?.device || (segments[0]?.size ?? 0) >= 2 * mib)
                    && (index < segments.length - 1 || segment.device || segment.size >= 2 * mib) },
                ]"
                :style="{ flexGrow: segment.size }"
              >
                <disk-partition-block
                  v-if="segment.device"
                  :label="segment.label ?? segment.device.path"
                  :name="segment.name ?? segment.device.name"
                  :selected="segment.key === selectedKey"
                  :used-percent="segment.used === undefined ? undefined : Math.min(100, segment.used / segment.size * 100)"
                  :usage-text="segment.used === undefined ? undefined : `${segment.allocated ? '已分配' : '已用'} ${formatBytes(segment.used)}`"
                  @select="selectedKey = segment.key"
                />
                <disk-partition-block
                  v-else-if="segment.size >= 2 * mib && (selected.disk?.pttype || actionOptions.includes('initialize'))"
                  :label="`未分配空间 · ${formatBytes(segment.size)}`"
                  name="未分配"
                  :selected="false"
                  @select="selected.disk?.pttype ? createInGap(segment.start, segment.size) : openDiskAction('initialize')"
                />
                <span v-else class="block h-11 rounded bg-[var(--color-fill-2)]" aria-hidden="true" />
              </div>
            </div>
            <div v-else-if="groupCapacityBlocks.length" class="mb-4 flex gap-1.5" role="group" aria-label="卷组物理卷容量示意">
              <div
                v-for="block in groupCapacityBlocks"
                :key="block.path"
                class="min-w-3 basis-0"
                :style="{ flexGrow: block.bytes }"
              >
                <disk-partition-block
                  :label="block.label"
                  :name="block.path"
                  :selected="false"
                  :used-percent="block.used / block.bytes * 100"
                  :usage-text="`已分配 ${formatBytes(block.used)}`"
                  @select="selectPhysicalVolume(block.path)"
                />
              </div>
            </div>
            <dl class="m-0 grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-2 text-sm">
              <template v-if="selected.device || selected.volume">
                <dt>设备路径</dt>
                <dd class="m-0 break-all font-mono">
                  {{ selected.volume?.path || selected.device?.path }}
                </dd>
                <dt>容量</dt>
                <dd class="m-0">
                  {{ formatBytes(selected.volume?.bytes ?? selected.device?.size) }}
                </dd>
                <dt>文件系统</dt>
                <dd class="m-0">
                  {{ selected.volume?.type || selectedBlock?.fstype || '—' }}
                </dd>
                <template v-if="selectedBlock?.type === 'disk'">
                  <dt>型号</dt><dd class="m-0 break-all">
                    {{ selectedBlock.model?.trim() || '—' }}
                  </dd>
                  <dt>序列号</dt><dd class="m-0 break-all">
                    {{ selectedBlock.serial || '—' }}
                  </dd>
                  <dt>接口</dt><dd class="m-0">
                    {{ selectedBlock.tran || '—' }}
                  </dd>
                  <dt>介质</dt><dd class="m-0">
                    {{ typeof selectedBlock.rota === 'boolean' ? (selectedBlock.rota ? '旋转设备' : '非旋转设备') : '—' }}
                  </dd>
                  <dt>分区表</dt><dd class="m-0">
                    {{ selectedBlock.pttype?.toUpperCase() || '未识别到分区表' }}
                  </dd>
                </template>
                <template v-if="selectedBlock?.label || selectedBlock?.uuid || selectedBlock?.partuuid">
                  <template v-for="[label, value] in [['卷标', selectedBlock.label], ['文件系统 UUID', selectedBlock.uuid], ['分区 UUID', selectedBlock.partuuid]]" :key="label">
                    <template v-if="value">
                      <dt>{{ label }}</dt><dd class="m-0 break-all">
                        {{ value }}
                      </dd>
                    </template>
                  </template>
                </template>
                <dt>挂载点</dt>
                <dd class="m-0 flex flex-wrap gap-2">
                  <router-link v-for="entry in selectedMounts" :key="entry.path" :to="filesAt(entry.path)" class="break-all text-[rgb(var(--link-6))]">{{ entry.path }}</router-link>
                  <span v-if="!selectedMounts.length">未挂载</span>
                </dd>
                <template v-if="selectedPendingMounts.length">
                  <dt>开机自动挂载</dt>
                  <dd class="m-0 flex flex-wrap gap-2">
                    <router-link v-for="path in selectedPendingMounts" :key="path" :to="filesAt(path)" class="break-all text-[rgb(var(--link-6))]">
                      {{ path }}
                    </router-link>
                  </dd>
                </template>
                <template v-for="entry in selectedMounts.filter(item => item.bytes > 0)" :key="entry.path">
                  <dt>{{ entry.path }} 已用</dt>
                  <dd class="m-0">
                    <a-progress :percent="usage(entry)">
                      <template #text>
                        {{ formatBytes(entry.used) }} / {{ formatBytes(entry.bytes) }}
                      </template>
                    </a-progress>
                  </dd>
                </template>
              </template>
              <template v-if="selected.group || selectedVolume">
                <template v-if="selectedVolume?.layout">
                  <dt>卷布局</dt><dd class="m-0">
                    {{ volumeLayoutLabel(selectedVolume.layout) }}
                  </dd>
                </template>
                <dt>卷组</dt><dd class="m-0">
                  <a-link v-if="selectedVolume && !selected.group" @click="selectedKey = `vg:${selectedVolume.group}`">
                    {{ selectedVolume.group }}
                  </a-link>
                  <template v-else>
                    {{ selected.group }}
                  </template>
                </dd>
                <dt>卷组容量</dt><dd class="m-0">
                  {{ formatBytes(groupInfo?.bytes ?? groupVolume?.groupBytes) }}
                </dd>
                <dt>卷组空闲</dt><dd class="m-0">
                  {{ formatBytes(groupInfo?.free ?? groupVolume?.free) }}
                </dd>
                <dt>物理卷</dt><dd class="m-0 break-all">
                  {{ groupMembers.join('、') || '—' }}
                </dd>
              </template>
              <template v-if="selected.device && memberGroup">
                <dt>所属卷组</dt>
                <dd class="m-0">
                  <a-link @click="selectedKey = `vg:${memberGroup}`">
                    {{ memberGroup }}
                  </a-link>
                </dd>
              </template>
            </dl>
            <div v-if="actionOptions.length || selectedBlock" class="mt-4 flex flex-wrap gap-2">
              <a-button v-if="selectedBlock?.type === 'disk'" size="small" @click="smartDevice = selectedBlock">
                SMART 信息
              </a-button>
              <a-button v-for="action in actionOptions" :key="action" size="small" :status="diskActionStatus(action)" @click="openDiskAction(action)">
                {{ diskActionLabels[action] }}
              </a-button>
              <a-button v-if="selectedBlock && supportedFilesystem && !selectedMounts.length && !inventory.mountError" type="primary" size="small" @click="openMount(selectedBlock)">
                挂载
              </a-button>
              <a-button v-for="entry in selectedMounts.filter(item => item.canUnmount)" :key="entry.path" size="small" status="warning" @click="openUnmount(entry)">
                {{ selectedMounts.length > 1 ? `卸载 ${entry.path}` : '卸载' }}
              </a-button>
            </div>
            <p v-if="selectedMounts.some(item => item.path === '/')" class="mt-3 mb-0 text-sm text-[var(--color-text-2)]">
              此设备承载正在运行的根文件系统，无法卸载或缩容。
            </p>
            <p v-else-if="selectedMounts.length" class="mt-3 mb-0 text-sm text-[var(--color-text-2)]">
              设备已挂载。格式化、删除和调整容量需要先卸载。
            </p>
          </section>
        </div>
        <a-alert v-if="inventory.error" class="mt-3" type="warning">
          {{ inventory.error }}
        </a-alert>
      </template>
    </a-card>
    <app-modal v-if="smartDevice" :visible="true" :title="`SMART 信息 · ${smartDevice.path}`" width="min(60rem, 94vw)" @cancel="smartDevice = undefined">
      <a-spin v-if="smartLoading" />
      <a-alert v-else-if="smartError" type="error">
        {{ smartError }}
      </a-alert>
      <template v-else-if="smart">
        <div class="mb-3 flex flex-wrap items-center gap-x-4 gap-y-2 text-sm">
          <a-tag v-if="smart.passed !== undefined" :color="smart.passed ? 'green' : 'red'">
            {{ smart.passed ? '健康检查通过' : '设备报告异常' }}
          </a-tag>
          <span v-if="smart.temperature !== undefined">温度 {{ smart.temperature }} °C</span>
          <span v-if="smart.powerOnHours !== undefined">通电 {{ smart.powerOnHours }} 小时</span>
          <span v-if="smart.powerCycles !== undefined">通电 {{ smart.powerCycles }} 次</span>
          <span v-if="smart.wear !== undefined">已消耗寿命 {{ smart.wear }}%</span>
          <span v-if="smart.mediaErrors !== undefined">介质错误 {{ smart.mediaErrors }}</span>
        </div>
        <a-alert v-if="smart.diagnostic" class="mb-3" type="info">
          {{ smart.diagnostic }}
        </a-alert>
        <log-viewer v-if="smartEntries.length" :entries="smartEntries" class="h-[55dvh]" label="完整 SMART 报告" />
      </template>
      <template #footer>
        <app-modal-footer>
          <a-button @click="smartDevice = undefined">
            关闭
          </a-button>
        </app-modal-footer>
      </template>
    </app-modal>
    <app-modal v-if="mountChange" :visible="true" :title="mountChange.unmount ? '卸载文件系统' : '挂载文件系统'" :width="mountChange.unmount ? undefined : 1024" :mask-closable="false" :ok-loading="submitting" :ok-button-props="{ disabled: !mountChange.target }" :on-before-ok="submitMount" @cancel="closeMount">
      <a-form :model="mountChange" layout="vertical">
        <p class="mt-0 break-all">
          {{ mountChange.unmount ? `卸载 ${mountChange.target} 上的 ${mountChange.device}？` : `设备 ${mountChange.device}` }}
        </p>
        <a-form-item v-if="!mountChange.unmount" label="挂载目录" required>
          <div class="w-full min-w-0">
            <server-file-browser
              :selection="mountChange.target ? [mountChange.target] : []"
              mode="picker"
              :selectable-kinds="['directory']"
              follow-directory
              :picker-disabled="submitting"
              @update:selection="mountChange.target = $event[0] ?? ''"
            />
            <p v-if="mountChange.target" class="mb-0 break-all">
              挂载目录 {{ mountChange.target }}
            </p>
          </div>
          <template #extra>
            请选择一个空目录。
          </template>
        </a-form-item>
        <a-checkbox v-if="!mountChange.unmount" v-model="mountChange.readOnly" :disabled="submitting || !!selectedBlock?.ro">
          只读挂载
        </a-checkbox>
        <a-checkbox v-if="showAutomatic" v-model="mountChange.automatic" :disabled="submitting">
          {{ mountChange.unmount ? '同时取消开机自动挂载' : '开机自动挂载' }}
        </a-checkbox>
      </a-form>
      <a-alert v-if="operationError" class="mt-3" type="error">
        {{ operationError }}
      </a-alert>
    </app-modal>
    <app-modal v-if="diskAction" :visible="true" :title="diskActionLabels[diskAction.operation]" :ok-text="diskPlan ? '执行操作' : '预检'" :mask-closable="false" :closable="!submitting" :esc-to-close="!submitting" :ok-loading="submitting" :ok-button-props="{ disabled: !!onlineGrowthPartial || (isOnlineGrowth && diskSizeLimit < diskSizeMinimum && !allFreeAvailable) }" :on-before-ok="submitDiskAction" @cancel="closeDiskAction">
      <a-form :model="diskAction" layout="vertical">
        <p class="mt-0 break-all">
          {{ diskPlan?.target || diskAction.device || diskAction.group }}
        </p>
        <a-form-item v-if="diskAction.operation === 'vg-extend'" label="物理卷" required>
          <a-select :model-value="diskAction.device" :disabled="!!diskPlan" @change="pickPhysicalVolume">
            <a-option v-for="pv in availablePVs" :key="pv.path" :value="pv.path">
              {{ pv.path }}
            </a-option>
          </a-select>
        </a-form-item>
        <a-form-item v-if="diskAction.operation === 'vg-create'" label="卷组名称" required>
          <a-input v-model="diskAction.group" :disabled="!!diskPlan" />
        </a-form-item>
        <a-form-item v-if="diskAction.operation === 'lv-create' || diskAction.operation === 'format'" :label="diskAction.operation === 'format' ? '卷标（可选）' : '逻辑卷名称'" :required="diskAction.operation === 'lv-create'">
          <a-input v-model="diskAction.name" :disabled="!!diskPlan" />
        </a-form-item>
        <a-form-item v-if="diskAction.operation === 'lv-create'" label="卷布局" required>
          <a-select :model-value="diskAction.layout" :disabled="!!diskPlan || submitting" @change="selectLVLayout($event)">
            <a-option
              v-for="layout in lvLayouts"
              :key="layout.id"
              :value="layout.id"
              :disabled="layout.id !== 'linear' && !lvCapacityLimit(layout.id)"
            >
              {{ layout.label }}<template v-if="layout.id !== 'linear' && !lvCapacityLimit(layout.id)">
                · 需 {{ layout.members }} 个有足够可分配空间的物理卷
              </template>
            </a-option>
          </a-select>
          <template #extra>
            {{ lvLayouts.find(layout => layout.id === diskAction?.layout)?.description }}
            <template v-if="diskAction.layout !== 'linear'">
              本次使用 {{ lvLayouts.find(layout => layout.id === diskAction?.layout)?.members }} 个物理卷。
            </template>
          </template>
        </a-form-item>
        <a-form-item v-if="sizedActions.has(diskAction.operation)" label="目标容量" required>
          <div class="w-full min-w-0">
            <div class="flex gap-2">
              <a-input-number v-model="diskSize" class="min-w-0 flex-1" :min="diskSizeMinimum / diskSizeUnits[diskSizeUnit]" :max="Math.max(diskSizeMinimum, diskSizeLimit) / diskSizeUnits[diskSizeUnit]" :disabled="!!diskPlan || submitting || !!diskAction.useAllFree || diskSizeLimit < diskSizeMinimum" />
              <a-select :model-value="diskSizeUnit" class="!w-24 shrink-0" aria-label="容量单位" :disabled="!!diskPlan || submitting" @change="changeDiskSizeUnit">
                <a-option v-for="(_, unit) in diskSizeUnits" :key="unit" :value="unit">
                  {{ unit }}
                </a-option>
              </a-select>
            </div>
            <a-slider
              v-if="diskSizeLimit > diskSizeMinimum"
              class="mt-2 w-full"
              aria-label="目标容量"
              :model-value="Math.max(diskSizeMinimum, Math.round(diskSizeMiB / diskSizeStep) * diskSizeStep)"
              :min="diskSizeMinimum"
              :max="diskSizeLimit"
              :step="diskSizeStep"
              :disabled="!!diskPlan || submitting || !!diskAction.useAllFree"
              :show-tooltip="false"
              @update:model-value="updateDiskSizeFromSlider"
            />
            <a-checkbox v-if="isOnlineGrowth && allFreeAvailable" v-model="diskAction.useAllFree" class="mt-2" :disabled="!!diskPlan || submitting">
              用尽卷组空闲
            </a-checkbox>
          </div>
          <template #extra>
            <div v-if="isOnlineGrowth && !allFreeAvailable">
              卷组没有可分配空间
            </div>
            <div v-else-if="diskAction.useAllFree">
              将使用卷组剩余的 {{ formatBytes(groupInfo?.free) }}
            </div>
            <div v-else-if="diskSizeLimit >= diskSizeMinimum">
              最大 {{ formatBytes(diskSizeLimit * mib) }}<template v-if="diskSizeMiB >= 1 && !Number.isInteger(diskSizeMiB)">
                · 按 {{ Math.round(diskSizeMiB) }} MiB 预检
              </template>
            </div>
            <div v-else>
              没有可用容量
            </div>
          </template>
        </a-form-item>
        <a-form-item v-if="diskAction.operation === 'format'" label="文件系统" required>
          <a-select v-model="diskAction.filesystem" :disabled="!!diskPlan">
            <a-option value="ext4">
              ext4
            </a-option>
            <a-option value="xfs">
              XFS
            </a-option>
            <a-option value="vfat">
              FAT32
            </a-option>
          </a-select>
        </a-form-item>
        <a-alert v-if="diskPlan?.destructive" class="mb-3" type="warning">
          此操作会移除目标上的分区、文件系统或存储配置，请确认目标设备。
        </a-alert>
        <p v-if="diskPlan && diskPlan.before !== diskPlan.after">
          容量 {{ formatBytes(diskPlan.before) }} → {{ formatBytes(diskPlan.after) }}
        </p>
        <p v-if="diskPlan?.members?.length" class="break-all">
          参与的物理卷 {{ diskPlan.members.join('、') }}
        </p>
        <a-alert v-if="operationError" type="error">
          {{ operationError }}
        </a-alert>
      </a-form>
      <a-alert v-if="onlineGrowthPartial" class="mt-3" type="warning">
        {{ onlineGrowthPartial }}
        <a-button class="ml-2" size="mini" @click="openDiskAction('lv-grow-filesystem')">
          单独扩展文件系统
        </a-button>
      </a-alert>
    </app-modal>
  </section>
</template>

<script setup lang="ts">
import type { BlockDevice, DiskAction, DiskInventory, DiskPlan, DiskSmart, Mount, MountChange, Volume } from '@/utils/hostSettings'
import type { ManagementPageSize } from '@/utils/managementPage'
import { Message } from '@arco-design/web-vue'
import { IconRefresh } from '@arco-design/web-vue/es/icon'
import { computed, onMounted, ref, shallowRef, watch } from 'vue'
import { AuthResponseError } from '@/utils/auth'
import { hostSettings, SettingsError } from '@/utils/hostSettings'
import { useManagementPage } from '@/utils/managementPage'

interface Node {
  key: string
  title: string
  device?: BlockDevice
  disk?: BlockDevice
  volume?: Volume
  group?: string
  children?: Node[]
}

const emit = defineEmits<{ sessionChanged: [] }>()
const inventory = shallowRef<DiskInventory>()
const mountListError = ref('')
const { result: mountPage, loading: mountLoading, initialLoading: mountInitialLoading, loadPage } = useManagementPage<Mount>(hostSettings.mounts)
const selectedKey = ref('')
const loading = ref(false)
const error = ref('')
const operationError = ref('')
const submitting = ref(false)
const mountChange = ref<MountChange>()
const automaticMountPending = ref('')
const diskAction = ref<(DiskAction & { operation: DiskOperation })>()
const diskSizeUnits = { MiB: 1, GiB: 1024, TiB: 1024 ** 2 } as const
const diskSizeUnit = ref<keyof typeof diskSizeUnits>('MiB')
const diskSize = ref<number>()
const diskSizeMiB = computed(() => (diskSize.value ?? 0) * diskSizeUnits[diskSizeUnit.value])
const diskSizeLimit = ref(0)
const diskSizeStep = ref(1)
const diskSizeMinimum = ref(1)
const onlineGrowthPartial = ref('')
const isOnlineGrowth = computed(() => diskAction.value?.operation === 'lv-grow-online')
const diskPlan = shallowRef<DiskPlan>()
const smartDevice = shallowRef<BlockDevice>()
const smart = shallowRef<DiskSmart>()
const smartEntries = computed(() => (smart.value?.output ?? []).map((message, index) => ({
  message,
  cursor: String(index),
})))
const smartLoading = ref(false)
const smartError = ref('')
const mib = 1024 ** 2
const lvLayouts = [
  {
    id: 'linear',
    label: '线性',
    members: 1,
    description: 'n ≥ 1，容量为各成员可分配容量之和。',
  },
  {
    id: 'raid0',
    label: 'RAID 0',
    members: 2,
    description: 'n ≥ 2，条带布局，容量约为 n × C，无故障冗余。',
  },
  {
    id: 'raid1',
    label: 'RAID 1',
    members: 2,
    description: 'n ≥ 2，每个成员保存一份镜像，容量约为 C。',
  },
  {
    id: 'raid4',
    label: 'RAID 4',
    members: 3,
    description: 'n ≥ 3，专用校验成员，容量约为 (n − 1) × C。',
  },
  {
    id: 'raid5',
    label: 'RAID 5',
    members: 3,
    description: 'n ≥ 3，分布式单校验，容量约为 (n − 1) × C。',
  },
  {
    id: 'raid6',
    label: 'RAID 6',
    members: 5,
    description: 'LVM 要求 n ≥ 5，分布式双校验，容量约为 (n − 2) × C。',
  },
  {
    id: 'raid10',
    label: 'RAID 10',
    members: 4,
    description: '两盘一组做镜像时，n ≥ 4 且为偶数，容量约为 (n ÷ 2) × C。',
  },
] as const
const usagePercent = new Intl.NumberFormat('zh-CN', { style: 'percent', maximumFractionDigits: 2 })
const diskActionLabels = {
  'initialize': '初始化 GPT 分区表',
  'clear-gpt': '清除 GPT 分区表',
  'create': '新建分区',
  'delete': '删除分区',
  'resize': '调整分区大小',
  'format': '格式化',
  'pv-create': '初始化 LVM 物理卷',
  'pv-remove': '移除物理卷标记',
  'vg-create': '创建卷组',
  'vg-extend': '添加物理卷',
  'vg-reduce': '从卷组移除物理卷',
  'vg-remove': '删除卷组',
  'lv-create': '新建逻辑卷',
  'lv-remove': '删除逻辑卷',
  'lv-resize': '调整逻辑卷大小',
  'lv-grow-online': '在线扩容',
  'lv-grow-filesystem': '扩展文件系统',
} as const
type DiskOperation = keyof typeof diskActionLabels
const sizedActions = new Set<DiskOperation>([
  'create',
  'resize',
  'lv-create',
  'lv-resize',
  'lv-grow-online',
])
function deviceNode(device: BlockDevice, disk: BlockDevice, parent: string): Node {
  const key = `${parent}/${device.name}`
  return {
    key,
    title: `${device.name} · ${formatBytes(device.size)}`,
    device,
    disk,
    children: device.children?.map(child => deviceNode(child, disk, key)),
  }
}

const deviceNodes = computed(() => (inventory.value?.devices ?? []).map(device => deviceNode(device, device, 'disk')))

const tree = computed<Node[]>(() => {
  const groups = new Map<string, Node>()
  for (const group of new Set([
    ...Object.keys(inventory.value?.groups ?? {}),
    ...Object.keys(inventory.value?.physicalVolumes ?? {}),
  ])) {
    groups.set(group, {
      key: `vg:${group}`,
      title: group,
      group,
      children: [],
    })
  }
  for (const volume of inventory.value?.volumes ?? []) {
    if (!groups.has(volume.group)) {
      groups.set(volume.group, {
        key: `vg:${volume.group}`,
        title: volume.group,
        group: volume.group,
        children: [],
      })
    }
    groups.get(volume.group)?.children?.push({ key: `lv:${volume.id}`, title: volume.name, volume })
  }
  return [
    { key: 'devices', title: 'Device', children: deviceNodes.value },
    {
      key: 'lvm',
      title: 'LVM',
      children: [
        ...groups.values(),
      ],
    },
  ]
})

function findNode(nodes: Node[], key: string): Node | undefined {
  for (const node of nodes) {
    if (node.key === key)
      return node
    const found = findNode(node.children ?? [], key)
    if (found)
      return found
  }
}

function findDevice(nodes: Node[], identity: string): BlockDevice | undefined {
  for (const node of nodes) {
    if (node.device?.['maj:min'] === identity)
      return node.device
    const found = findDevice(node.children ?? [], identity)
    if (found)
      return found
  }
}

const selected = computed(() => findNode(tree.value, selectedKey.value))
const selectedBlock = computed(() => selected.value?.device ?? findDevice(tree.value, selected.value?.volume?.device ?? ''))
const showAutomatic = computed(() => !!mountChange.value && (mountChange.value.unmount
  ? inventory.value?.automatic[mountChange.value.target]
  : selectedBlock.value?.uuid && !inventory.value?.configError))
const selectedVolume = computed(() => selected.value?.volume ?? inventory.value?.volumes.find(item => item.device === selectedBlock.value?.['maj:min']))
const selectedMounts = computed(() => {
  const id = selectedBlock.value?.['maj:min'] ?? selected.value?.volume?.device
  return id
    ? inventory.value?.mounts.filter(item => item['maj:min'] === id) ?? []
    : []
})
const selectedPendingMounts = computed(() => {
  const id = selectedBlock.value?.['maj:min'] ?? selected.value?.volume?.device
  const targets = id
    ? inventory.value?.automaticTargets?.[id] ?? []
    : []
  return [
    ...new Set(targets),
  ].filter(path => !selectedMounts.value.some(mount => mount.path === path))
})
const compatibleFilesystems = [
  'ext2',
  'ext3',
  'ext4',
  'xfs',
  'btrfs',
  'f2fs',
  'vfat',
  'exfat',
  'ntfs',
]
const supportedFilesystem = computed(() => compatibleFilesystems.includes(selectedBlock.value?.fstype ?? ''))
const groupName = computed(() => selected.value?.group ?? selectedVolume.value?.group ?? '')
const groupInfo = computed(() => inventory.value?.groups[groupName.value])
const allFreeAvailable = computed(() => !!groupInfo.value?.extent && groupInfo.value.free >= groupInfo.value.extent)
const groupVolume = computed(() => inventory.value?.volumes.find(volume => volume.group === groupName.value))
const groupMembers = computed(() => inventory.value?.physicalVolumes[groupName.value] ?? [])
const groupCapacityBlocks = computed(() => groupMembers.value.flatMap((path) => {
  const capacity = inventory.value?.physicalUsage?.[path]
  if (!capacity?.bytes)
    return []
  const used = Math.max(0, Math.min(capacity.bytes, capacity.bytes - capacity.free))
  return [
    {
      path,
      bytes: capacity.bytes,
      used,
      label: `${path} · ${formatBytes(capacity.bytes)} · 已分配 ${formatBytes(used)} · 空闲 ${formatBytes(capacity.free)}`,
    },
  ]
}))

function selectPhysicalVolume(path: string, nodes = tree.value) {
  for (const node of nodes) {
    if (node.device?.path === path) {
      selectedKey.value = node.key
      return true
    }
    if (node.children && selectPhysicalVolume(path, node.children))
      return true
  }
  return false
}

function volumeLayoutLabel(layout: string) {
  return layout.split(',').map((part) => {
    const name = part.trim()
    if (name === 'linear')
      return '线性'
    if (name === 'striped')
      return '条带'
    return name.startsWith('raid')
      ? name.toUpperCase()
      : name
  }).join(' · ')
}
function partitionUsed(device: BlockDevice) {
  const mounts = inventory.value?.mounts ?? []
  const direct = mounts.find(mount => mount['maj:min'] === device['maj:min'] && mount.bytes > 0)
  if (direct)
    return direct.used
  const group = Object.entries(inventory.value?.physicalVolumes ?? {}).find(([, members]) => members.length === 1 && members[0] === device.path)?.[0]
  if (!group)
    return undefined
  const volumes = inventory.value?.volumes.filter(volume => volume.group === group) ?? []
  if (volumes.length === 1)
    return mounts.find(mount => mount['maj:min'] === volumes[0]?.device && mount.bytes > 0)?.used
}

const memberGroup = computed(() => Object.entries(inventory.value?.physicalVolumes ?? {}).find(([, members]) => members.includes(selected.value?.device?.path ?? ''))?.[0])
const segments = computed(() => {
  const node = selected.value
  const disk = node?.disk
  if (!disk || !disk.size)
    return []
  const rootNode = deviceNodes.value.find(entry => entry.disk === disk)
  const parts = (rootNode?.children ?? []).filter(item => item.device?.type === 'part').sort((a, b) => (a.device?.start ?? 0) - (b.device?.start ?? 0))
  const result: { key: string, start: number, size: number, device?: BlockDevice, used?: number, label?: string, name?: string, allocated?: boolean }[] = []
  if (!parts.length && rootNode && disk.fstype) {
    const allocated = disk.fstype === 'LVM2_member'
    const group = Object.entries(inventory.value?.physicalVolumes ?? {}).find(([, members]) => members.includes(disk.path))
    const fallback = group?.[1].length === 1
      ? inventory.value?.groups[group[0]]
      : undefined
    const physicalUsage = inventory.value?.physicalUsage?.[disk.path] ?? fallback
    const used = allocated
      ? (physicalUsage
          ? Math.max(0, physicalUsage.bytes - physicalUsage.free)
          : undefined)
      : partitionUsed(disk)
    const name = allocated
      ? ['LVM 物理卷', group?.[0]].filter(Boolean).join(' · ')
      : (disk.label || disk.fstype)
    const label = [
      disk.path,
      name,
      formatBytes(disk.size),
    ]
    if (used !== undefined)
      label.push(`${allocated ? '已分配' : '已用'} ${formatBytes(used)}`)
    return [
      {
        key: rootNode.key,
        start: 0,
        size: disk.size,
        device: disk,
        name,
        label: label.join(' · '),
        used,
        allocated,
      },
    ]
  }
  let end = 0
  for (const { key, device } of parts) {
    if (!device || device.start === null)
      return []
    const start = device.start * 512
    if (start < end || start + device.size > disk.size)
      return []
    if (start > end)
      result.push({ key: `gap:${end}`, start: end, size: start - end })
    const used = partitionUsed(device)
    const label = [
      device.path,
      formatBytes(device.size),
    ]
    if (used !== undefined)
      label.push(`已用 ${formatBytes(used)}`)
    result.push({
      key,
      start,
      size: device.size,
      device,
      used,
      label: label.join(' · '),
    })
    end = start + device.size
  }
  if (end < disk.size)
    result.push({ key: `gap:${end}`, start: end, size: disk.size - end })
  return result
})

function flattenDevices(devices: BlockDevice[]): BlockDevice[] {
  return devices.flatMap(device => [
    device,
    ...flattenDevices(device.children ?? []),
  ])
}

const availablePVs = computed(() => {
  const assigned = new Set(Object.values(inventory.value?.physicalVolumes ?? {}).flat())
  return flattenDevices(inventory.value?.devices ?? [])
    .filter(device => device.fstype === 'LVM2_member' && !assigned.has(device.path) && !device.children?.length && !device.ro)
})

const actionOptions = computed<DiskOperation[]>(() => {
  const node = selected.value
  const block = selectedBlock.value
  if (node?.group) {
    const actions: DiskOperation[] = ['lv-create', 'vg-remove']
    if (availablePVs.value.length)
      actions.splice(1, 0, 'vg-extend')
    return actions
  }
  if (block?.type === 'lvm' && (block.fstype === 'ext4' || block.fstype === 'xfs') && !block.ro && !block.children?.length
    && selectedMounts.value.some(mount => mount.type === block.fstype && mount.options.split(',').includes('rw'))) {
    return ['lv-grow-online', 'lv-grow-filesystem']
  }
  if (!block || block.ro || selectedMounts.value.length)
    return []
  if (block.fstype === 'LVM2_member') {
    return memberGroup.value
      ? ['vg-reduce']
      : ['vg-create', 'pv-remove']
  }
  if (block.type === 'lvm') {
    return !block.fstype || block.fstype === 'ext4'
      ? ['format', 'lv-resize', 'lv-remove']
      : ['format', 'lv-remove']
  }
  if (block.children?.length && block.type !== 'disk')
    return []
  if (block.type === 'disk') {
    if (block.pttype === 'gpt' && !block.fstype && !block.children?.length)
      return ['create', 'clear-gpt']
    if (block.pttype && segments.value.some(segment => !segment.device && segment.size >= 2 * mib))
      return ['create']
    if (!block.pttype && !block.fstype && !block.children?.length)
      return ['initialize', 'pv-create']
  }
  if (block.type === 'part') {
    const actions: DiskOperation[] = ['format', 'delete']
    if (!block.fstype || block.fstype === 'ext4')
      actions.splice(1, 0, 'resize')
    if (!block.fstype)
      actions.push('pv-create')
    return actions
  }
  return []
})

watch(smartDevice, (device, _, onCleanup) => {
  smart.value = undefined
  smartError.value = ''
  smartLoading.value = false
  if (device?.type !== 'disk')
    return
  const controller = new AbortController()
  onCleanup(() => controller.abort())
  smartLoading.value = true
  hostSettings.smart(device.path, device['maj:min'], controller.signal)
    .then((report) => {
      if (!controller.signal.aborted)
        smart.value = report
    })
    .catch((cause) => {
      if (!controller.signal.aborted)
        smartError.value = describe(cause)
    })
    .finally(() => {
      if (!controller.signal.aborted)
        smartLoading.value = false
    })
})

function diskActionStatus(action: DiskOperation) {
  if ([
    'delete',
    'lv-remove',
    'clear-gpt',
    'vg-remove',
    'format',
  ].includes(action)) {
    return 'danger'
  }
  if ([
    'initialize',
    'pv-create',
    'pv-remove',
    'vg-reduce',
    'resize',
    'lv-resize',
  ].includes(action)) {
    return 'warning'
  }
  return 'normal'
}

function openDiskAction(value: unknown) {
  if (typeof value !== 'string' || !Object.hasOwn(diskActionLabels, value))
    return
  const operation = value as DiskOperation
  const block = selectedBlock.value
  operationError.value = ''
  onlineGrowthPartial.value = ''
  diskPlan.value = undefined
  const gap = operation === 'create'
    ? segments.value.find(item => !item.device && item.size >= 2 * mib)
    : undefined
  diskAction.value = {
    operation,
    device: block?.path ?? '',
    identity: block?.['maj:min'] ?? '',
    group: memberGroup.value ?? groupName.value,
    name: '',
    layout: operation === 'lv-create'
      ? 'linear'
      : undefined,
    sizeMiB: gap
      ? Math.max(1, Math.min(1024, Math.floor(gap.size / mib) - 1))
      : Math.max(1, Math.ceil((block?.size ?? 256 * mib) / mib)),
    startBytes: gap?.start ?? 0,
    filesystem: 'ext4',
  }
  diskSizeUnit.value = 'MiB'
  diskSizeStep.value = 1
  if (operation === 'lv-create') {
    selectLVLayout('linear', diskAction.value.sizeMiB)
    return
  }
  let available = 0
  if (operation === 'lv-resize' || operation === 'lv-grow-online') {
    const group = inventory.value?.groups[diskAction.value.group]
    available = (group?.free ?? 0) + (block?.size ?? 0)
    diskSizeStep.value = extentStepMiB(group?.extent)
  }
  else if (operation === 'create' && gap) {
    available = partitionGapCapacity(gap.start, gap.size)
  }
  else if (operation === 'resize' && block) {
    const index = segments.value.findIndex(segment => segment.device === block)
    const next = index < 0
      ? undefined
      : segments.value[index + 1]
    const trailingSpace = next && !next.device
      ? partitionGapCapacity(next.start, next.size, false)
      : 0
    available = block.size + trailingSpace
  }
  diskSizeMinimum.value = operation === 'lv-grow-online'
    ? (Math.floor((block?.size ?? 0) / mib / diskSizeStep.value) + 1) * diskSizeStep.value
    : diskSizeStep.value
  diskSizeLimit.value = Math.floor(available / mib / diskSizeStep.value) * diskSizeStep.value
  diskSize.value = diskSizeLimit.value >= diskSizeMinimum.value
    ? Math.min(diskSizeLimit.value, Math.max(diskSizeMinimum.value, Math.round(diskAction.value.sizeMiB / diskSizeStep.value) * diskSizeStep.value))
    : undefined
}

function extentStepMiB(unit = mib) {
  let divisor = mib
  let remainder = unit % divisor
  while (remainder)
    [divisor, remainder] = [remainder, divisor % remainder]
  return unit / divisor
}

function lvCapacityLimit(layout: string) {
  const group = inventory.value?.groups[diskAction.value?.group ?? '']
  const raid = group?.raid?.[layout]
  const step = extentStepMiB(layout === 'linear'
    ? group?.extent
    : raid?.unit || undefined)
  const available = layout === 'linear'
    ? group?.free ?? 0
    : raid?.limit ?? 0
  return Math.floor(available / mib / step) * step
}

function selectLVLayout(value: unknown, sizeMiB = diskSizeMiB.value) {
  const action = diskAction.value
  const layout = lvLayouts.find(item => item.id === value)?.id
  if (!action || !layout)
    return
  action.layout = layout
  const group = inventory.value?.groups[action.group]
  const unit = layout === 'linear'
    ? group?.extent
    : group?.raid?.[layout]?.unit
  const step = extentStepMiB(unit || undefined)
  const limit = lvCapacityLimit(layout)
  diskSizeMinimum.value = step
  diskSizeStep.value = step
  diskSizeLimit.value = limit
  diskSize.value = limit >= step
    ? Math.min(limit, Math.max(step, Math.round(sizeMiB / step) * step)) / diskSizeUnits[diskSizeUnit.value]
    : undefined
}

function partitionGapCapacity(start: number, size: number, alignStart = true) {
  const end = start + size
  const first = alignStart
    ? Math.max(mib, Math.ceil(start / mib) * mib)
    : start
  // 磁盘示意图包含尾部 GPT 元数据，最终可用扇区由服务端预检核对。
  const last = end === selected.value?.disk?.size && selected.value.disk.pttype === 'gpt'
    ? end - mib
    : end
  return Math.max(0, last - first)
}

function createInGap(start: number, size: number) {
  const disk = selected.value?.disk
  if (!disk)
    return
  openDiskAction('create')
  if (diskAction.value) {
    diskAction.value.device = disk.path
    diskAction.value.identity = disk['maj:min']
    diskAction.value.startBytes = start
    diskSizeLimit.value = Math.floor(partitionGapCapacity(start, size) / mib)
    diskSize.value = diskSizeLimit.value
      ? Math.min(1024, diskSizeLimit.value)
      : undefined
  }
}

function changeDiskSizeUnit(value: unknown) {
  if (value !== 'MiB' && value !== 'GiB' && value !== 'TiB')
    return
  if (diskSize.value !== undefined)
    diskSize.value = diskSizeMiB.value / diskSizeUnits[value]
  diskSizeUnit.value = value
}

function updateDiskSizeFromSlider(value: number | [number, number]) {
  if (typeof value === 'number')
    diskSize.value = value / diskSizeUnits[diskSizeUnit.value]
}

function pickPhysicalVolume(value: unknown) {
  const device = availablePVs.value.find(item => item.path === value)
  if (device && diskAction.value) {
    diskAction.value.device = device.path
    diskAction.value.identity = device['maj:min']
  }
}

function closeDiskAction() {
  if (!submitting.value)
    diskAction.value = undefined
}

async function submitDiskAction() {
  const request = diskAction.value
  if (!request || submitting.value)
    return false
  if (request.operation === 'lv-create' && !request.name.trim()) {
    operationError.value = '请输入逻辑卷名称'
    return false
  }
  if (sizedActions.has(request.operation) && !request.useAllFree) {
    const sizeMiB = Math.round(diskSizeMiB.value)
    if (!Number.isSafeInteger(sizeMiB) || sizeMiB < diskSizeMinimum.value || sizeMiB > diskSizeLimit.value) {
      operationError.value = '目标容量超出可用范围'
      return false
    }
    if (sizeMiB % diskSizeStep.value) {
      operationError.value = `目标容量必须为 ${diskSizeStep.value} MiB 的整数倍`
      return false
    }
    request.sizeMiB = sizeMiB
  }
  submitting.value = true
  operationError.value = ''
  try {
    if (!diskPlan.value) {
      diskPlan.value = await hostSettings.diskAction('preview', request) ?? undefined
      return false
    }
    await hostSettings.diskAction('apply', { ...request, token: diskPlan.value.token })
    Message.success(`${diskActionLabels[request.operation]}已完成`)
    diskAction.value = undefined
    await refresh()
    return true
  }
  catch (cause) {
    const detail = describe(cause)
    if (request.operation === 'lv-grow-online' && cause instanceof SettingsError && cause.partial)
      onlineGrowthPartial.value = detail
    else
      operationError.value = detail
    const applying = !!diskPlan.value
    diskPlan.value = undefined
    if (applying)
      await refresh()
    return false
  }
  finally {
    submitting.value = false
  }
}

function filesAt(path: string) {
  return {
    name: 'files',
    query: { path },
  }
}

function selectExpandedCategory(_keys: (string | number)[], { expanded, node }: { expanded?: boolean, node?: { key?: string | number } }) {
  if (expanded && (node?.key === 'devices' || node?.key === 'lvm'))
    selectedKey.value = node.key
}

function selectNode(keys: (string | number)[]) {
  if (keys.length)
    selectedKey.value = String(keys[0])
}

function formatBytes(bytes?: number) {
  if (bytes === undefined)
    return '—'
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB', 'PiB']
  const index = bytes > 0
    ? Math.min(Math.floor(Math.log2(bytes) / 10), units.length - 1)
    : 0
  return `${(bytes / 1024 ** index).toLocaleString(undefined, { maximumFractionDigits: 2 })} ${units[index]}`
}

function usage(mount: Mount) {
  return Math.min(1, mount.used / mount.bytes)
}

function describe(cause: unknown) {
  if (cause instanceof AuthResponseError && cause.status === 401)
    emit('sessionChanged')
  return cause instanceof Error
    ? cause.message
    : '请求失败，请重试'
}

function mountKey(item: Mount) {
  return `${item.path}:${item.source}:${item['maj:min']}`
}

function mountStatus(item: Mount) {
  if (item.pending)
    return '未挂载'
  return item.options.split(',').includes('ro')
    ? '只读'
    : '读写'
}

function mountBootStatus(item: Mount) {
  if (isAutomaticMount(item))
    return '开机自动挂载'
  if (item.canUnmount && inventory.value && !inventory.value.configError)
    return '重启自动卸载'
}

function isAutomaticMount(item: Mount) {
  return !!(item.pending || inventory.value?.automatic[item.path])
}

function canToggleAutomaticMount(item: Mount) {
  if (!inventory.value || inventory.value.configError)
    return false
  return item.pending
    ? !!item.canCancelAutomatic
    : item.canUnmount && !item.source.includes('[')
}

async function loadMountPage(page?: number, size?: ManagementPageSize) {
  mountListError.value = ''
  try {
    await loadPage(page, size)
  }
  catch (cause) {
    mountListError.value = describe(cause)
  }
}

async function refresh() {
  if (loading.value)
    return
  loading.value = true
  error.value = ''
  try {
    const [disks] = await Promise.all([
      hostSettings.disks(),
      loadMountPage(),
    ])
    inventory.value = disks
    if (!selected.value)
      selectedKey.value = tree.value[0]?.key ?? ''
  }
  catch (cause) {
    error.value = describe(cause)
  }
  finally {
    loading.value = false
  }
}

function openMount(block: BlockDevice) {
  operationError.value = ''
  mountChange.value = {
    target: '',
    device: block.path,
    identity: block['maj:min'],
    readOnly: block.ro,
    automatic: false,
    unmount: false,
  }
}

function openUnmount(mount: Mount) {
  operationError.value = ''
  mountChange.value = {
    target: mount.path,
    device: mount.source,
    identity: mount['maj:min'],
    automatic: !!inventory.value?.automatic[mount.path],
    unmount: true,
  }
}

async function toggleAutomaticMount(mount: Mount, enabled: boolean) {
  if (automaticMountPending.value || !canToggleAutomaticMount(mount) || enabled === isAutomaticMount(mount))
    return
  automaticMountPending.value = mountKey(mount)
  mountListError.value = ''
  try {
    await hostSettings.changeMount({
      target: mount.path,
      device: mount.source,
      identity: mount.pending ? '' : mount['maj:min'],
      automatic: false,
      unmount: false,
      enableAutomatic: enabled,
      cancelAutomatic: !enabled,
    })
    Message.success(enabled ? '已开启开机自动挂载' : '已取消开机自动挂载')
    await refresh()
  }
  catch (cause) {
    mountListError.value = describe(cause)
  }
  finally {
    automaticMountPending.value = ''
  }
}

function closeMount() {
  if (!submitting.value)
    mountChange.value = undefined
}

async function submitMount() {
  const change = mountChange.value
  if (!change || submitting.value)
    return false
  submitting.value = true
  operationError.value = ''
  try {
    await hostSettings.changeMount({
      ...change,
      target: change.target.trim(),
    })
    Message.success(change.unmount ? '已卸载' : '已挂载')
    mountChange.value = undefined
    await refresh()
    return true
  }
  catch (cause) {
    operationError.value = describe(cause)
    if (cause instanceof SettingsError && cause.partial) {
      const detail = operationError.value
      mountChange.value = undefined
      await refresh()
      error.value = detail
    }
    return false
  }
  finally {
    submitting.value = false
  }
}

onMounted(refresh)
</script>
