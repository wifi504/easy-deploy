<template>
  <section ref="fileManagerSection" class="min-w-0">
    <div v-if="!isPicker" class="mb-6 flex flex-wrap items-center justify-between gap-3">
      <h1 class="m-0 text-2xl font-semibold">
        文件管理
      </h1>
      <div class="flex items-center gap-2">
        <a-button @click="searchDirectory = directory">
          <template #icon>
            <icon-search />
          </template>
          搜索
        </a-button>
        <a-button :loading="loading" @click="refresh()">
          <template #icon>
            <icon-refresh />
          </template>
          刷新
        </a-button>
      </div>
    </div>
    <a-card :title="isPicker ? '选择目标位置' : '服务器文件'">
      <template #extra>
        <a-button v-if="isPicker" type="primary" size="small" :disabled="pickerDisabled || loading || !!listError" @click="openAction('mkdir')">
          <template #icon>
            <icon-plus />
          </template>
          创建文件夹
        </a-button>
        <div v-else class="flex flex-wrap items-center gap-2">
          <div v-if="pendingFiles.size" class="inline-flex items-center gap-1">
            <a-button size="small" :loading="pasting" :disabled="!canPasteInto(directory)" @click="pasteFiles(directory)">
              <template #icon>
                <icon-paste />
              </template>
              粘贴 ({{ pendingFiles.size }})
            </a-button>
            <a-tooltip content="取消待粘贴操作">
              <span class="inline-flex [&>button:disabled]:pointer-events-none">
                <a-button type="text" size="small" :disabled="pasting" aria-label="取消待粘贴操作" @click="pendingFiles.clear()">
                  <template #icon>
                    <icon-close />
                  </template>
                </a-button>
              </span>
            </a-tooltip>
          </div>
          <a-dropdown trigger="click" @select="selectCreateAction">
            <a-button type="primary" size="small">
              <template #icon>
                <icon-plus />
              </template>
              添加
              <icon-down class="ml-1" />
            </a-button>
            <template #content>
              <a-doption value="create">
                创建文件
              </a-doption>
              <a-doption value="mkdir">
                创建文件夹
              </a-doption>
              <a-doption value="upload">
                上传文件
              </a-doption>
              <a-doption value="upload-directory">
                上传文件夹
              </a-doption>
              <a-doption value="resume-upload">
                继续上传
              </a-doption>
            </template>
          </a-dropdown>
        </div>
      </template>
      <div class="mb-4 flex items-center gap-2">
        <div class="flex shrink-0 items-center gap-1">
          <a-tooltip content="后退">
            <span class="inline-flex [&>button:disabled]:pointer-events-none">
              <a-button :disabled="historyIndex === 0" aria-label="后退" @click="stepHistory(-1)">
                <template #icon>
                  <icon-arrow-left />
                </template>
              </a-button>
            </span>
          </a-tooltip>
          <a-tooltip content="前进">
            <span class="inline-flex [&>button:disabled]:pointer-events-none">
              <a-button :disabled="historyIndex >= directoryHistory.length - 1" aria-label="前进" @click="stepHistory(1)">
                <template #icon>
                  <icon-arrow-right />
                </template>
              </a-button>
            </span>
          </a-tooltip>
          <a-tooltip content="上一级目录">
            <span class="inline-flex [&>button:disabled]:pointer-events-none">
              <a-button :disabled="directory === '/'" aria-label="上一级目录" @click="navigate(parentDirectory)">
                <template #icon>
                  <icon-arrow-up />
                </template>
              </a-button>
            </span>
          </a-tooltip>
        </div>
        <a-input v-if="editingPath" ref="pathField" v-model="pathInput" aria-label="路径" @press-enter="navigate(pathInput)" @paste="pastePath" @keydown.esc.stop="editingPath = false" @blur="editingPath = false" />
        <div v-else class="flex min-h-8 min-w-0 flex-1 cursor-text items-center rounded border border-solid border-divider bg-[var(--color-fill-2)] px-2" @click="editPath">
          <a-scrollbar ref="pathScrollbar" hide outer-class="min-w-0 flex-1" class="overflow-x-auto overflow-y-hidden" @wheel="scrollPath">
            <div ref="pathContent" class="flex w-max min-w-full items-center whitespace-nowrap">
              <a-breadcrumb aria-label="当前目录" class="shrink-0 text-sm! [&_.arco-breadcrumb-item]:px-0! [&_.arco-breadcrumb-item-separator]:mx-1.5!">
                <a-breadcrumb-item v-for="crumb in breadcrumbs" :key="crumb.path">
                  <button v-if="crumb.path !== directory" type="button" class="cursor-pointer border-0 bg-transparent p-0 text-sm text-[rgb(var(--link-6))] hover:underline" @click.stop="navigate(crumb.path)">
                    {{ crumb.name }}
                  </button>
                  <span v-else aria-current="location">{{ crumb.name }}</span>
                </a-breadcrumb-item>
              </a-breadcrumb>
              <a-tooltip content="编辑目录路径">
                <button type="button" class="min-h-8 min-w-4 flex-1 cursor-text border-0 bg-transparent" aria-label="编辑目录路径" />
              </a-tooltip>
            </div>
          </a-scrollbar>
          <a-tooltip content="复制路径">
            <a-button type="text" size="mini" class="shrink-0" aria-label="复制路径" @click.stop="copyText(directory, '已复制路径')">
              <template #icon>
                <icon-copy />
              </template>
            </a-button>
          </a-tooltip>
        </div>
      </div>
      <file-quick-access :directory="directory" :disabled="loading || initialLoading || (isPicker && pickerDisabled)" @navigate="navigate" />
      <a-alert v-if="listError" class="mb-3" type="error">
        {{ listError }}
      </a-alert>
      <div v-if="isPicker && (selectableKinds.includes('directory') || selection.length)" class="mb-3 flex flex-wrap items-center gap-2">
        <a-button v-if="selectableKinds.includes('directory')" :disabled="pickerDisabled || loading || !!listError" @click="selectLocation(directory)">
          {{ selection.includes(directory) ? '已选当前目录' : '选择当前目录' }}
        </a-button>
        <span v-if="selection.length" class="text-sm text-[var(--color-text-2)]">已选 {{ selection.length }} 项</span>
        <a-button v-if="selection.length" type="text" size="small" :disabled="pickerDisabled" @click="selection = []">
          清空选择
        </a-button>
      </div>
      <div v-if="!isPicker" class="mb-3 flex flex-wrap items-center gap-2">
        <a-checkbox :model-value="allPageSelected" :indeterminate="somePageSelected && !allPageSelected" :disabled="loading || busy || !selectablePageEntries.length" @change="togglePage(!!$event)">
          全选本页
        </a-checkbox>
        <a-button size="small" :disabled="!canTransferSelection || busy || pasting" @click="stageSelection('copy')">
          复制
        </a-button>
        <a-button size="small" :disabled="!canTransferSelection || busy || pasting" @click="stageSelection('cut')">
          剪切
        </a-button>
        <a-button size="small" :disabled="!canTransferSelection || busy" @click="openBatchAction('move')">
          移动
        </a-button>
        <a-button size="small" status="danger" :disabled="!selectedEntries.size || busy" @click="openBatchAction('delete')">
          删除
        </a-button>
        <a-button size="small" :disabled="!canTransferSelection || busy" @click="openArchive('compress')">
          压缩
        </a-button>
        <a-button size="small" :loading="batchSizeLoading" :disabled="!canTransferSelection || busy || !selectedDirectories.length" @click="calculateSelectedSizes">
          计算
        </a-button>
        <span v-if="selectedEntries.size" class="text-sm text-[var(--color-text-2)]">已选 {{ selectedEntries.size }} 项</span>
      </div>
      <responsive-management-list
        :loading="loading"
        :initial-loading="initialLoading"
        :page="result.page"
        :page-size="pageSize"
        :total="result.total"
        :total-pages="result.totalPages"
        :has-next="result.page < result.totalPages"
        @page-change="refresh"
        @page-size-change="refresh(1, $event)"
      >
        <template #table>
          <a-table :data="result.items" :columns="visibleColumns" :loading="loading || initialLoading" :pagination="false" :row-class="highlightedRow" table-layout-fixed row-key="name">
            <template #name-title>
              <file-sort-menu v-model="nameSort" label="名称" />
            </template>
            <template #kind-title>
              <file-sort-menu v-model="typeSort" label="类型" />
            </template>
            <template #name="{ record }">
              <div class="flex min-w-0 items-center gap-3" :data-focused-file="record.name === focusedFile ? '' : undefined">
                <a-checkbox v-if="isPicker && canSelectKind(record.kind)" class="shrink-0" :model-value="selection.includes(entryPath(record.name))" :disabled="pickerDisabled" :aria-label="`选择 ${record.name}`" @change="selectLocation(entryPath(record.name))" />
                <a-checkbox v-else-if="!isPicker && canBatchSelect(record)" class="shrink-0" :model-value="selectedEntries.has(record.name)" :disabled="busy" :aria-label="`选择 ${record.name}`" @change="toggleEntry(record, !!$event)" />
                <button v-if="canOpen(record)" type="button" class="flex min-w-0 cursor-pointer items-center gap-1.5 border-0 bg-transparent p-0 text-left text-sm text-[rgb(var(--link-6))] hover:underline" :class="record.linkTarget ? 'max-w-[50%] shrink-0' : 'flex-1'" :aria-label="record.name" @click="openEntry(record)">
                  <component :is="record.kind === 'directory' ? IconFolder : IconFile" class="shrink-0" aria-hidden="true" />
                  <file-name-text :name="record.name" :natural-width="!!record.linkTarget" />
                </button>
                <file-name-text v-else :name="record.name" />
                <span v-if="record.linkTarget" class="flex min-w-0 flex-1 items-center gap-1 text-sm text-[var(--color-text-2)]">
                  <span class="shrink-0">-&gt;</span>
                  <file-name-text :name="linkTargetLabel(record)" />
                </span>
              </div>
            </template>
            <template #kind="{ record }">
              {{ kindLabels[record.kind as EntryKind] }}
            </template>
            <template #size="{ record }">
              <button v-if="!isPicker && record.kind === 'directory'" type="button" :class="sizeActionClass" :disabled="sizeLoading[entryPath(record.name)]" @click="calculateSize(entryPath(record.name))">
                {{ sizeLabel(entryPath(record.name)) }}
              </button>
              <template v-else>
                {{ record.kind === 'file' ? formatSize(record.size) : '—' }}
              </template>
            </template>
            <template #modified="{ record }">
              {{ formatDate(record.modified) }}
            </template>
            <template #actions="{ record }">
              <file-entry-actions :name="record.name" :kind="record.kind" :can-paste="canPasteInto(entryPath(record.name))" :staging-disabled="pasting" @download="openDownload(record.name)" @details="showDetails(record)" @copy-path="copyText(entryPath(record.name), '已复制路径')" @action="openAction($event, record)" @stage="stageFile(record, $event)" @paste="pasteFiles(entryPath(record.name))" @archive="openArchive($event, record)" @terminal="openFileTerminal($event, record)" />
            </template>
          </a-table>
        </template>
        <template #cards>
          <div class="mb-3 flex items-center gap-3">
            <file-sort-menu v-model="nameSort" label="名称" />
            <file-sort-menu v-model="typeSort" label="类型" />
          </div>
          <div v-if="result.items.length" class="grid gap-3 sm:grid-cols-2">
            <a-card v-for="entry in result.items" :key="entry.name" size="small" class="min-w-0" :class="{ 'bg-[var(--color-primary-light-1)]!': entry.name === focusedFile }" :data-focused-file="entry.name === focusedFile ? '' : undefined">
              <div v-if="canOpen(entry)" class="flex min-w-0 items-center gap-2">
                <button type="button" class="flex min-w-0 cursor-pointer items-center gap-1.5 border-0 bg-transparent p-0 text-left text-sm text-[rgb(var(--link-6))] hover:underline" :class="entry.linkTarget ? 'max-w-[50%] shrink-0' : 'flex-1'" :aria-label="entry.name" @click="openEntry(entry)">
                  <component :is="entry.kind === 'directory' ? IconFolder : IconFile" class="shrink-0" aria-hidden="true" />
                  <file-name-text :name="entry.name" :natural-width="!!entry.linkTarget" />
                </button>
                <span v-if="entry.linkTarget" class="flex min-w-0 flex-1 items-center gap-1 text-sm text-[var(--color-text-2)]">
                  <span class="shrink-0">-&gt;</span>
                  <file-name-text :name="linkTargetLabel(entry)" />
                </span>
              </div>
              <div v-else class="flex min-w-0 font-semibold">
                <file-name-text :name="entry.name" />
              </div>
              <div class="my-2 flex flex-wrap gap-x-3 text-xs text-[var(--color-text-2)]">
                <span>{{ kindLabels[entry.kind] }}</span>
                <span v-if="entry.kind === 'file'">{{ formatSize(entry.size) }}</span>
                <button v-else-if="!isPicker && entry.kind === 'directory'" type="button" :class="sizeActionClass" :disabled="sizeLoading[entryPath(entry.name)]" @click="calculateSize(entryPath(entry.name))">
                  {{ sizeLabel(entryPath(entry.name)) }}
                </button>
                <time>{{ formatDate(entry.modified) }}</time>
              </div>
              <div v-if="isPicker && canSelectKind(entry.kind)" class="flex justify-end border-0 border-t border-solid border-divider pt-2">
                <a-checkbox :model-value="selection.includes(entryPath(entry.name))" :disabled="pickerDisabled" :aria-label="`选择 ${entry.name}`" @change="selectLocation(entryPath(entry.name))" />
              </div>
              <div v-else-if="!isPicker" class="flex items-center gap-2 border-0 border-t border-solid border-divider pt-2">
                <file-entry-actions :name="entry.name" :kind="entry.kind" :can-paste="canPasteInto(entryPath(entry.name))" :staging-disabled="pasting" @download="openDownload(entry.name)" @details="showDetails(entry)" @copy-path="copyText(entryPath(entry.name), '已复制路径')" @action="openAction($event, entry)" @stage="stageFile(entry, $event)" @paste="pasteFiles(entryPath(entry.name))" @archive="openArchive($event, entry)" @terminal="openFileTerminal($event, entry)" />
                <a-checkbox v-if="canBatchSelect(entry)" class="ml-auto" :model-value="selectedEntries.has(entry.name)" :disabled="busy" :aria-label="`选择 ${entry.name}`" @change="toggleEntry(entry, !!$event)" />
              </div>
            </a-card>
          </div>
          <a-empty v-else description="没有匹配的文件或目录" />
        </template>
      </responsive-management-list>
    </a-card>

    <file-search-history-drawer
      v-if="searchDirectory !== undefined"
      :directory="searchDirectory"
      @close="searchDirectory = undefined"
      @open="openSearchResult"
      @locate="locateSearchResult"
      @copy="copyText($event, '已复制路径')"
    />
    <file-archive-dialog
      v-if="archiveAction"
      :action="archiveAction.action"
      :paths="archiveAction.paths"
      :destination="archiveAction.destination"
      @close="archiveAction = undefined"
      @submitted="archiveSubmitted"
    />
    <app-modal
      :visible="!!fileTerminal && !fileTerminalSending"
      :title="fileTerminalTitle"
      :ok-text="fileTerminal?.mode === 'bash' || fileTerminal?.mode === 'python' ? '执行' : '打开'"
      :ok-loading="fileTerminalSending"
      :ok-button-props="{ disabled: fileTerminalLoading }"
      :closable="!fileTerminalSending"
      :esc-to-close="!fileTerminalSending"
      :mask-closable="false"
      @ok="submitFileTerminal"
      @cancel="cancelFileTerminal"
      @close="runFileTerminalAfterClose"
    >
      <div class="space-y-3">
        <a-alert v-if="fileTerminalError" type="error">
          {{ fileTerminalError }}
        </a-alert>
        <div class="flex flex-col gap-2">
          <span>执行终端</span>
          <a-select v-model="fileTerminalTarget" :loading="fileTerminalLoading" :disabled="fileTerminalLoading || fileTerminalSending" aria-label="执行终端">
            <a-option value="">
              新建终端
            </a-option>
            <a-option v-for="session in fileTerminalSessions" :key="session.id" :value="session.id">
              {{ session.name }}
            </a-option>
          </a-select>
        </div>
        <div v-if="fileTerminal?.mode === 'python'" class="flex flex-col gap-2">
          <span>Python 解释器</span>
          <a-select v-model="fileTerminalPython" aria-label="Python 解释器" :disabled="fileTerminalSending">
            <a-option value="python3">
              python3
            </a-option>
            <a-option value="python">
              python
            </a-option>
          </a-select>
        </div>
        <static-code-block v-if="fileTerminal" :text="fileTerminalCommand" label="待执行命令" language="shell" />
      </div>
    </app-modal>

    <app-modal :visible="!!detailsEntry" :title="editingPermissions ? '编辑权限' : '文件属性'" width="min(42rem, 94vw)" :mask-closable="false" @cancel="closeDetails">
      <card-skeleton v-if="detailsLoading" :widths="['54%', '83%', '45%']" />
      <a-alert v-else-if="detailsError" type="error">
        {{ detailsError }}
      </a-alert>
      <template v-else-if="detailsEntry && details">
        <a-descriptions :column="1" size="small" bordered class="wrap-anywhere">
          <a-descriptions-item label="名称">
            {{ detailsEntry.name }}
          </a-descriptions-item>
          <a-descriptions-item label="类型">
            {{ kindLabels[detailsEntry.kind] }}
          </a-descriptions-item>
          <a-descriptions-item label="位置">
            {{ detailsDirectory }}
          </a-descriptions-item>
          <a-descriptions-item v-if="detailsEntry.kind === 'file'" label="大小">
            {{ formatSize(details.size) }}（{{ details.size.toLocaleString() }} 字节）
          </a-descriptions-item>
          <a-descriptions-item v-else-if="detailsEntry.kind === 'directory'" label="大小">
            <button type="button" :class="sizeActionClass" :disabled="sizeLoading[detailsPath]" @click="calculateSize(detailsPath)">
              {{ sizeLabel(detailsPath) }}
            </button>
          </a-descriptions-item>
          <a-descriptions-item label="修改时间">
            {{ formatDate(details.modified) }}
          </a-descriptions-item>
          <a-descriptions-item label="所有者 (UID)">
            {{ ownershipLabel(details.ownership?.user, details.ownership?.uid) }}
          </a-descriptions-item>
          <a-descriptions-item label="用户组 (GID)">
            {{ ownershipLabel(details.ownership?.group, details.ownership?.gid) }}
          </a-descriptions-item>
          <a-descriptions-item label="权限（八进制）">
            {{ details.mode.toString(8).padStart(4, '0') }}
          </a-descriptions-item>
        </a-descriptions>
        <a-form v-if="editingPermissions" layout="vertical" class="mt-4" :model="permissionDraft">
          <div class="grid gap-x-3 sm:grid-cols-3">
            <a-form-item label="所有者 (UID)" required>
              <a-input v-model="permissionDraft.owner" :disabled="permissionsSaving" />
            </a-form-item>
            <a-form-item label="用户组 (GID)" required>
              <a-input v-model="permissionDraft.group" :disabled="permissionsSaving" />
            </a-form-item>
            <a-form-item label="权限（八进制）" required>
              <a-input v-model="permissionDraft.mode" :max-length="4" :disabled="permissionsSaving" />
            </a-form-item>
          </div>
          <a-checkbox v-if="detailsEntry.kind === 'directory'" v-model="permissionDraft.recursive" :disabled="permissionsSaving">
            同时应用到子文件和子目录
          </a-checkbox>
        </a-form>
        <h3 class="mb-2 mt-4 text-sm font-semibold">
          权限
        </h3>
        <div v-for="group in permissionGroups" :key="group.label" class="grid gap-1 border-0 border-t border-solid border-divider py-2 sm:grid-cols-[5rem_1fr]">
          <span>{{ group.label }}</span>
          <div class="flex flex-wrap items-center gap-x-3 gap-y-1">
            <a-checkbox v-for="permission in permissions" :key="permission.label" :model-value="Boolean(permissionBits & (permission.bit << group.shift))" :disabled="!editingPermissions || permissionsSaving" @change="setPermission(permission.bit << group.shift, $event === true)">
              {{ permission.label }}
            </a-checkbox>
            <a-checkbox :model-value="Boolean(permissionBits & group.specialBit)" :disabled="!editingPermissions || permissionsSaving" @change="setPermission(group.specialBit, $event === true)">
              {{ group.special }}
            </a-checkbox>
          </div>
        </div>
        <a-alert v-if="permissionError" type="error" class="mt-3">
          {{ permissionError }}
        </a-alert>
      </template>
      <template #footer>
        <div class="flex justify-end gap-2">
          <a-button v-if="editingPermissions" :disabled="permissionsSaving" @click="editingPermissions = false">
            取消编辑
          </a-button>
          <a-button v-if="editingPermissions" type="primary" :loading="permissionsSaving" @click="savePermissions">
            保存
          </a-button>
          <a-button v-else-if="details && detailsEntry && detailsEntry.kind !== 'symlink' && canOpen(detailsEntry)" type="primary" @click="editPermissions">
            编辑权限
          </a-button>
        </div>
      </template>
    </app-modal>

    <file-upload-dialog v-if="isUploadAction" :directory="directory" :mode="action === 'upload-directory' ? 'directory' : 'files'" :resume-saved="action === 'resume-upload'" @close="action = undefined" @changed="refresh()" />
    <file-download-dialog v-if="downloadTarget" v-bind="downloadTarget" @close="downloadTarget = undefined" />
    <app-modal
      :visible="!!action && !isUploadAction"
      :title="action ? actionTitles[action] : ''"
      :width="action === 'move' ? 'min(64rem, 94vw)' : undefined"
      :ok-button-props="{ disabled: action === 'move' && !moveSelection.length }"
      :ok-loading="busy"
      :mask-closable="false"
      @cancel="closeAction"
      @before-ok="submitAction"
    >
      <template v-if="action === 'move'">
        <server-file-browser v-model:selection="moveSelection" mode="picker" :start-directory="directory" :selectable-kinds="['directory']" follow-directory :picker-disabled="busy" />
        <p v-if="moveSelection[0]" class="mb-0 break-all">
          目标目录 {{ moveSelection[0] }}
        </p>
      </template>
      <a-form v-else-if="action !== 'delete'" layout="vertical" :model="{ destination }">
        <a-form-item label="名称" required>
          <a-input v-model="destination" :disabled="busy" />
        </a-form-item>
      </a-form>
      <div v-else class="space-y-3">
        <p class="m-0 break-all">
          删除{{ batchTargets.length ? `所选的 ${batchTargets.length} 项` : `「${target?.name}」` }}？删除后无法恢复。
        </p>
        <p class="m-0 text-sm text-[var(--color-text-2)]">
          {{ forceDelete ? '将递归删除目录及其中的所有内容。' : '普通删除只可删除空目录。' }}
        </p>
      </div>
      <a-alert v-if="actionError" class="mt-3" type="error">
        {{ actionError }}
      </a-alert>
      <template v-if="action === 'delete'" #footer>
        <app-modal-footer>
          <template #leading>
            <label class="flex items-center gap-2">
              <a-switch v-model="forceDelete" :disabled="busy" aria-label="强制删除" @change="actionError = ''" />
              强制删除
            </label>
          </template>
          <a-button :disabled="busy" @click="closeAction">
            取消
          </a-button>
          <a-button type="primary" status="danger" :loading="busy" @click="submitAction">
            {{ forceDelete ? '强制删除' : '删除' }}
          </a-button>
        </app-modal-footer>
      </template>
    </app-modal>

    <app-modal
      :visible="previewVisible"
      :expandable="preview?.kind === 'text' || preview?.kind === 'text-lines'"
      width="min(64rem, 94vw)"
      :footer="preview?.kind === 'text'"
      :ok-text="discardPrompt ? '放弃更改' : '保存'"
      :ok-button-props="{ status: discardPrompt ? 'danger' : undefined, disabled: !dirty }"
      :ok-loading="saving"
      :mask-closable="false"
      @cancel="closePreview"
      @close="clearClosedPreview"
      @before-ok="saveOrDiscard"
    >
      <template v-if="preview?.kind === 'text'" #footer>
        <app-modal-footer>
          <template #leading>
            <a-tooltip content="用临时文件替换原文件，适用于没有写权限的文件。只读文件系统仍无法写入。">
              <label class="inline-flex items-center gap-2">
                <a-switch v-model="forceWrite" size="small" :disabled="saving || discardPrompt" />
                强制写入
              </label>
            </a-tooltip>
          </template>
          <a-button :disabled="saving" @click="closePreview">
            取消
          </a-button>
          <a-button type="primary" :status="discardPrompt ? 'danger' : undefined" :disabled="!dirty" :loading="saving" @click="saveOrDiscard">
            {{ discardPrompt ? '放弃更改' : '保存' }}
          </a-button>
        </app-modal-footer>
      </template>
      <template #title>
        <div class="flex min-w-0 items-center gap-1">
          <a-tooltip :content="openedName" content-class="wrap-anywhere">
            <span class="truncate">{{ openedName }}</span>
          </a-tooltip>
          <a-tooltip content="复制文件名">
            <a-button type="text" size="mini" class="shrink-0" aria-label="复制文件名" @click="copyText(openedName, '已复制文件名')">
              <template #icon>
                <icon-copy />
              </template>
            </a-button>
          </a-tooltip>
        </div>
      </template>
      <card-skeleton v-if="previewLoading" :widths="['42%', '70%', '63%']" />
      <template v-else-if="preview?.kind === 'text'">
        <a-alert v-if="discardPrompt || previewError" class="mb-3" :type="discardPrompt ? 'warning' : 'error'">
          {{ discardPrompt ? '文件有未保存的更改。点击「放弃更改」关闭，或点击取消返回编辑。' : previewError }}
        </a-alert>
        <monaco-editor v-model="text" class="app-modal-expand" :language="language" :disabled="saving" :label="`编辑 ${openedPath}`" :initial-find="previewFind" height="min(34rem, 66dvh)" @save="saveText" />
      </template>
      <log-viewer
        v-else-if="preview?.kind === 'text-lines' && !previewError"
        v-model:follow="followTextEnd"
        class="app-modal-expand h-[min(34rem,66dvh)]"
        :entries="textLines"
        :label="openedName"
        empty-text="无文本内容"
        @reach-start="loadOlderTextLines"
      >
        <template #notice>
          <div class="mb-2 grid w-full grid-cols-[minmax(0,1fr)_auto] items-center gap-2">
            <span class="min-w-0 text-sm text-[var(--color-text-2)]">文件过大，将以日志方式流式预览，仅可查看！</span>
            <label class="flex items-center gap-2 whitespace-nowrap">
              实时跟随
              <a-switch v-model="followTextEnd" size="small" aria-label="实时跟随文件内容" />
            </label>
            <span v-if="textLinesError" class="col-span-full text-sm text-[rgb(var(--danger-6))]" role="alert">{{ textLinesError }}</span>
          </div>
        </template>
      </log-viewer>
      <a-alert v-else-if="previewError" type="error">
        {{ previewError }}
      </a-alert>
      <img v-else-if="preview?.kind === 'image'" class="mx-auto block max-h-[68dvh] max-w-full object-contain" :src="mediaURL" :alt="openedPath" @error="previewError = '无法预览此图片'">
      <video v-else-if="preview?.kind === 'video'" class="mx-auto block max-h-[68dvh] max-w-full" :src="mediaURL" :aria-label="openedPath" controls preload="metadata" @error="previewError = '浏览器无法播放此视频格式'" />
      <a-empty v-else description="此文件无法在线编辑或预览">
        <a-button type="text" @click="downloadTarget = { path: openedPath, filename: openedName }">
          下载文件
        </a-button>
      </a-empty>
    </app-modal>
  </section>
</template>

<script setup lang="ts">
import type { ManagementPage, ManagementPageSize } from '@/utils/managementPage'
import { Message } from '@arco-design/web-vue'
import { IconArrowLeft, IconArrowRight, IconArrowUp, IconClose, IconCopy, IconDown, IconFile, IconFolder, IconPaste, IconPlus, IconRefresh, IconSearch } from '@arco-design/web-vue/es/icon'
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, useTemplateRef, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import FileSearchHistoryDrawer from '@/components/FileSearchHistoryDrawer.vue'
import { useTerminalStore } from '@/stores/terminal'
import { archiveFormat } from '@/utils/fileArchives'
import { useManagementPage } from '@/utils/managementPage'

type EntryKind = 'directory' | 'file' | 'symlink' | 'special'
interface FileEntry {
  name: string
  kind: EntryKind
  size: number
  modified: string
  linkTarget?: string
  linkTargetKind?: 'file' | 'directory' | 'invalid'
}

const props = withDefaults(defineProps<{
  mode?: 'manager' | 'picker'
  startDirectory?: string
  selectableKinds?: ('file' | 'directory')[]
  multiple?: boolean
  pickerDisabled?: boolean
  followDirectory?: boolean
}>(), {
  mode: 'manager',
  startDirectory: '/',
  selectableKinds: () => ['directory', 'file'],
})
interface FileDetails {
  size: number
  modified: string
  mode: number
  ownership?: { user?: string, group?: string, uid: string, gid: string } | null
}
const permissionGroups = [
  {
    label: '所有者',
    shift: 6,
    specialBit: 0o4000,
    special: '设置用户 ID (SUID)',
  },
  {
    label: '用户组',
    shift: 3,
    specialBit: 0o2000,
    special: '设置组 ID (SGID)',
  },
  {
    label: '其他用户',
    shift: 0,
    specialBit: 0o1000,
    special: '粘滞位 (Sticky)',
  },
]
const permissions = [
  { label: '读取 (R)', bit: 4 },
  { label: '写入 (W)', bit: 2 },
  { label: '执行 (X)', bit: 1 },
]
const details = ref<FileDetails>()
const detailsEntry = ref<FileEntry>()
const detailsDirectory = ref('/')
const detailsPath = ref('')
const editingPermissions = ref(false)
const permissionsSaving = ref(false)
const permissionError = ref('')
const permissionDraft = reactive({
  owner: '',
  group: '',
  mode: '',
  recursive: false,
})
const permissionBits = computed(() => editingPermissions.value
  ? Number.parseInt(permissionDraft.mode, 8) || 0
  : details.value?.mode ?? 0)
const directorySizes = reactive<Record<string, number>>({})
const sizeLoading = reactive<Record<string, boolean>>({})
const batchSizeLoading = ref(false)
const detailsError = ref('')
const detailsLoading = ref(false)
let detailsRequest: AbortController | undefined
type EntryAction = 'rename' | 'move' | 'delete'
type FileAction = EntryAction | 'mkdir' | 'create' | 'upload' | 'upload-directory' | 'resume-upload'
type Preview = { kind: 'text', text: string, encoding: string, version: string } | { kind: 'image' | 'video' | 'binary' | 'text-lines' }
interface TextLine {
  cursor: string
  message: string
}

const route = useRoute()
const router = useRouter()
const selection = defineModel<string[]>('selection', {
  default: () => [],
})
const moveSelection = ref<string[]>([])
const fileTerminalStore = useTerminalStore()
const fileTerminal = ref<{ mode: 'directory' | 'stat' | 'bash' | 'python', cwd: string, name: string }>()
const fileTerminalPython = ref<'python3' | 'python'>('python3')
const fileTerminalTitle = computed(() => {
  if (fileTerminal.value?.mode === 'python')
    return 'Python 执行'
  if (fileTerminal.value?.mode === 'bash')
    return 'Bash 执行'
  return '打开终端'
})
const fileTerminalCommand = computed(() => {
  const target = fileTerminal.value
  if (!target)
    return ''
  const cd = `cd -- ${shellPath(target.cwd)}`
  if (target.mode === 'directory')
    return cd
  const path = shellPath(`./${target.name}`)
  if (target.mode === 'stat')
    return `${cd} && stat -- ${path}`
  const interpreter = target.mode === 'python'
    ? fileTerminalPython.value
    : 'bash'
  return `(${cd} && ${interpreter} -- ${path})`
})
const fileTerminalTarget = ref('')
const fileTerminalLoading = ref(false)
const fileTerminalSending = ref(false)
const fileTerminalError = ref('')
const fileTerminalSessions = computed(() => fileTerminalStore.sessions.filter(session => session.running))

const isPicker = computed(() => props.mode === 'picker')
const pickerDirectory = ref(props.startDirectory)
const routeDirectory = computed(() => typeof route.query.path === 'string'
  ? route.query.path
  : '/')
const directory = computed(() => isPicker.value ? pickerDirectory.value : routeDirectory.value)
const searchDirectory = ref<string>()
const parentDirectory = computed(() => directory.value.replace(/\/+$/, '').replace(/\/[^/]*$/, '') || '/')
const focusedFile = computed(() => !isPicker.value && typeof route.query.focus === 'string'
  ? route.query.focus
  : '')
const breadcrumbs = computed(() => {
  let location = ''
  return [
    { name: '根目录', path: '/' },
    ...directory.value.split('/').filter(Boolean).map((name) => {
      location += `/${name}`
      return { name, path: location }
    }),
  ]
})
const pathInput = ref('/')
const pathField = useTemplateRef<{ focus: () => void }>('pathField')
const pathScrollbar = useTemplateRef<{ scrollLeft: (left: number) => void }>('pathScrollbar')
const pathContent = useTemplateRef<HTMLDivElement>('pathContent')
const fileManagerSection = useTemplateRef<HTMLElement>('fileManagerSection')
const editingPath = ref(false)
const directoryHistory = ref([directory.value])
const historyIndex = ref(0)
const listError = ref('')
const action = ref<FileAction>()
const isUploadAction = computed(() => action.value === 'upload' || action.value === 'upload-directory' || action.value === 'resume-upload')
const downloadTarget = ref<{ path: string, filename: string }>()
const archiveAction = ref<{ action: 'compress' | 'extract', paths: string[], destination: string, batch: boolean }>()
const forceDelete = ref(false)
const pendingFiles = reactive(new Map<string, 'copy' | 'cut'>())
const pasting = ref(false)
const target = ref<FileEntry>()
const selectedEntries = reactive(new Map<string, FileEntry>())
const canTransferSelection = computed(() => selectedEntries.size > 0 && [
  ...selectedEntries.values(),
].every(entry => entry.kind !== 'symlink'))
const batchTargets = ref<FileEntry[]>([])
const selectedDirectories = computed(() => [
  ...selectedEntries.values(),
].filter(entry => entry.kind === 'directory'))
const destination = ref('')
const busy = ref(false)
const actionError = ref('')
const openedPath = ref('')
const previewVisible = ref(false)
const previewFind = ref<{ keywords: string[], matchCase: boolean }>()
const openedName = computed(() => openedPath.value.slice(openedPath.value.lastIndexOf('/') + 1))
const preview = ref<Preview>()
const previewLoading = ref(false)
const previewError = ref('')
const textLines = ref<TextLine[]>([])
const textLinesBefore = ref('')
const textLinesError = ref('')
const textLinesLoading = ref(false)
const followTextEnd = ref(true)
const text = ref('')
const saving = ref(false)
const forceWrite = ref(false)
const discardPrompt = ref(false)
let previewRequest: AbortController | undefined
const dirty = computed(() => preview.value?.kind === 'text' && text.value !== preview.value.text)
const language = ref('plaintext')
const mediaURL = computed(() => fileURL('content', openedPath.value, { preview: 'true' }))

watch([
  openedPath,
  () => preview.value?.kind,
  followTextEnd,
], ([location, kind, following], [, previousKind], onCleanup) => {
  if (kind !== 'text-lines' || !following)
    return

  const request = new AbortController()
  let timer: ReturnType<typeof setTimeout>
  onCleanup(() => {
    request.abort()
    clearTimeout(timer)
  })

  async function refreshTail() {
    try {
      const page = await readTextLines(location, request.signal)
      if (request.signal.aborted || !followTextEnd.value)
        return

      const first = page.entries[0]?.cursor
      const last = page.entries.at(-1)?.cursor
      const previousLast = textLines.value.at(-1)?.cursor
      const overlap = first === undefined || last === undefined
        || (previousLast !== undefined && Number(last) < Number(previousLast))
        ? -1
        : textLines.value.findIndex(line => line.cursor === first)
      if (overlap < 0) {
        textLines.value = page.entries
        textLinesBefore.value = page.before ?? ''
      }
      else {
        const retained = [
          ...textLines.value.slice(0, overlap),
          ...page.entries,
        ]
        const skipped = retained.length - 2000
        textLines.value = skipped > 0
          ? retained.slice(skipped)
          : retained
        if (skipped > 0)
          textLinesBefore.value = textLines.value[0]?.cursor ?? ''
      }
      textLinesError.value = ''
    }
    catch (error) {
      if (!request.signal.aborted)
        textLinesError.value = message(error)
    }
    finally {
      if (!request.signal.aborted)
        timer = setTimeout(refreshTail, 1000)
    }
  }

  if (previousKind === 'text-lines')
    void refreshTail()
  else
    timer = setTimeout(refreshTail, 1000)
})

const kindLabels = {
  directory: '目录',
  file: '文件',
  symlink: '符号链接',
  special: '特殊文件',
}

function linkTargetLabel(entry: FileEntry) {
  return entry.linkTargetKind
    ? `${entry.linkTarget} (${entry.linkTargetKind === 'invalid'
      ? '无效'
      : kindLabels[entry.linkTargetKind]})`
    : entry.linkTarget ?? ''
}
const actionTitles = {
  'rename': '重命名',
  'move': '移动',
  'delete': '删除',
  'mkdir': '新建目录',
  'create': '新建文件',
  'upload': '上传文件',
  'upload-directory': '上传文件夹',
  'resume-upload': '继续上传',
}
const nameSort = ref<'asc' | 'desc' | 'none'>('asc')
const typeSort = ref<'asc' | 'desc' | 'none'>('asc')
const columns = [
  { title: '名称', titleSlotName: 'name-title', slotName: 'name' },
  {
    title: '类型',
    titleSlotName: 'kind-title',
    slotName: 'kind',
    width: 90,
  },
  { title: '大小', slotName: 'size', width: 110 },
  { title: '修改时间', slotName: 'modified', width: 175 },
  { title: '操作', slotName: 'actions', width: 225 },
]
const visibleColumns = computed(() => isPicker.value
  ? columns.slice(0, -1)
  : columns)

function canSelectKind(kind: EntryKind) {
  return (kind === 'directory' || kind === 'file') && props.selectableKinds.includes(kind)
}

function selectLocation(location: string) {
  if (props.pickerDisabled)
    return
  if (!props.multiple) {
    selection.value = [location]
    return
  }
  selection.value = selection.value.includes(location)
    ? selection.value.filter(path => path !== location)
    : [...selection.value, location]
}

function fileURL(endpoint: string, location: string, params: Record<string, string> = {}) {
  return `/api/v1/files/${endpoint}?${new URLSearchParams({ path: location, ...params })}`
}

async function checked(response: Response) {
  if (!response.ok) {
    const body = await response.json().catch(() => null)
    throw new Error(body?.error || (response.status === 404
      ? '文件管理接口暂不可用'
      : '文件操作失败'))
  }
  return response
}

function ownershipLabel(name?: string, id?: string) {
  if (!id)
    return '—'
  return name
    ? `${name} (${id})`
    : id
}

async function showDetails(entry: FileEntry) {
  detailsRequest?.abort()
  const request = new AbortController()
  detailsRequest = request
  detailsEntry.value = entry
  detailsDirectory.value = directory.value
  detailsPath.value = entryPath(entry.name)
  editingPermissions.value = false
  permissionError.value = ''
  details.value = undefined
  detailsError.value = ''
  detailsLoading.value = true
  try {
    const response = await checked(await fetch(fileURL('details', detailsPath.value), { signal: request.signal }))
    const data = await response.json() as FileDetails
    if (!request.signal.aborted)
      details.value = data
  }
  catch (error) {
    if (!request.signal.aborted)
      detailsError.value = message(error)
  }
  finally {
    if (!request.signal.aborted)
      detailsLoading.value = false
  }
}

function closeDetails() {
  if (permissionsSaving.value)
    return
  detailsRequest?.abort()
  detailsEntry.value = undefined
}

function editPermissions() {
  if (!details.value)
    return
  const { ownership, mode } = details.value
  Object.assign(permissionDraft, {
    owner: ownership?.user || ownership?.uid || '',
    group: ownership?.group || ownership?.gid || '',
    mode: mode.toString(8).padStart(4, '0'),
    recursive: false,
  })
  permissionError.value = ''
  editingPermissions.value = true
}

function setPermission(bit: number, enabled: boolean) {
  const mode = enabled
    ? permissionBits.value | bit
    : permissionBits.value & ~bit
  permissionDraft.mode = mode.toString(8).padStart(4, '0')
}

async function savePermissions() {
  const entry = detailsEntry.value
  if (!entry || permissionsSaving.value)
    return
  permissionError.value = ''
  if (!permissionDraft.owner.trim() || !permissionDraft.group.trim() || !/^[0-7]{3,4}$/.test(permissionDraft.mode)) {
    permissionError.value = '请输入所有者、用户组和 3 或 4 位八进制权限'
    return
  }
  permissionsSaving.value = true
  try {
    await checked(await fetch(fileURL('permissions', detailsPath.value), {
      method: 'PATCH',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(permissionDraft),
    }))
    Message.success('权限已保存')
    await showDetails(entry)
  }
  catch (error) {
    permissionError.value = message(error)
  }
  finally {
    permissionsSaving.value = false
  }
}

const sizeActionClass = 'cursor-pointer border-0 bg-transparent p-0 text-left text-sm whitespace-nowrap text-[rgb(var(--link-6))] enabled:hover:underline disabled:cursor-wait'

function sizeLabel(location: string) {
  if (sizeLoading[location])
    return '计算中…'
  const size = directorySizes[location]
  return size === undefined
    ? '计算'
    : formatSize(size)
}

async function calculateSize(location: string) {
  if (sizeLoading[location])
    return
  sizeLoading[location] = true
  try {
    const response = await checked(await fetch(fileURL('size', location)))
    const { size } = await response.json() as { size: number }
    directorySizes[location] = size
  }
  catch (error) {
    Message.error(message(error))
  }
  finally {
    delete sizeLoading[location]
  }
}

async function calculateSelectedSizes() {
  if (batchSizeLoading.value || !canTransferSelection.value)
    return

  const paths = selectedDirectories.value.map(entry => entryPath(entry.name))
  batchSizeLoading.value = true
  try {
    for (const location of paths)
      await calculateSize(location)
  }
  finally {
    batchSizeLoading.value = false
  }
}

let locateFocusedFile = false
let linkRequest: AbortController | undefined
interface ResolvedFilePath {
  path: string
  directory: boolean
}

async function resolvePath(location: string, signal?: AbortSignal) {
  const response = await checked(await fetch(fileURL('resolve-path', location), { signal }))
  return await response.json() as ResolvedFilePath
}

function resolvedPathQuery(target: ResolvedFilePath) {
  if (target.directory)
    return { path: target.path }
  const slash = target.path.lastIndexOf('/')
  return {
    path: target.path.slice(0, slash) || '/',
    focus: target.path.slice(slash + 1),
  }
}

const { result, pageSize, loading, initialLoading, loadPage } = useManagementPage<FileEntry>(async (page, size): Promise<ManagementPage<FileEntry>> => {
  const params = {
    page: String(page),
    pageSize: String(size),
    nameSort: nameSort.value,
    typeSort: typeSort.value,
    ...(isPicker.value && !props.selectableKinds.includes('file')
      ? { directoriesOnly: 'true' }
      : {}),
  }
  const focus = locateFocusedFile ? focusedFile.value : ''
  locateFocusedFile = false
  const location = directory.value
  const currentRoute = route.fullPath
  const response = await fetch(fileURL('list', location, focus
    ? { ...params, focus }
    : params))
  if (!isPicker.value && page === 1 && response.status === 415 && route.fullPath === currentRoute) {
    const target = await resolvePath(location)
    if (target.path !== location || !target.directory) {
      const query = resolvedPathQuery(target)
      if (route.fullPath === currentRoute) {
        const index = historyIndex.value
        if (directoryHistory.value[index - 1] === query.path) {
          directoryHistory.value.splice(index, 1)
          historyIndex.value--
        }
        else {
          directoryHistory.value[index] = query.path
        }
        await router.replace({ name: 'files', query })
      }
      return result.value
    }
  }
  await checked(response)
  return await response.json() as ManagementPage<FileEntry>
})
const selectablePageEntries = computed(() => result.value.items.filter(canBatchSelect))
const somePageSelected = computed(() => selectablePageEntries.value.some(entry => selectedEntries.has(entry.name)))
const allPageSelected = computed(() => selectablePageEntries.value.length > 0 && selectablePageEntries.value.every(entry => selectedEntries.has(entry.name)))

watch(directory, () => selectedEntries.clear())
watch([nameSort, typeSort], () => {
  void refresh(1)
})

watch([directory, pathContent], ([, content]) => {
  if (content)
    pathScrollbar.value?.scrollLeft(content.offsetWidth)
}, { flush: 'post' })

watch([directory, focusedFile], ([value, focus], _, onCleanup) => {
  linkRequest?.abort()
  if (directoryHistory.value[historyIndex.value] !== value) {
    directoryHistory.value = [
      ...directoryHistory.value.slice(0, historyIndex.value + 1),
      value,
    ]
    historyIndex.value = directoryHistory.value.length - 1
  }
  editingPath.value = false
  pathInput.value = value
  result.value = {
    ...result.value,
    items: [],
    total: 0,
    totalPages: 0,
    page: 1,
    hasNext: false,
  }
  locateFocusedFile = !!focus
  if (!isPicker.value || !props.followDirectory) {
    void refresh(1)
    return
  }
  selection.value = []
  let current = true
  onCleanup(() => {
    current = false
  })
  void refresh(1).then((loaded) => {
    if (current && loaded)
      selection.value = [value]
  })
}, { immediate: true })

async function refresh(page?: number, size?: ManagementPageSize) {
  listError.value = ''
  const locate = locateFocusedFile
  try {
    const next = await loadPage(page, size)
    if (locate && next) {
      await nextTick()
      if (result.value === next)
        fileManagerSection.value?.querySelector('[data-focused-file]')?.scrollIntoView({ block: 'nearest', inline: 'nearest' })
    }
    return next
  }
  catch (error) {
    listError.value = message(error)
  }
}

function message(error: unknown) {
  return error instanceof Error
    ? error.message
    : '文件操作失败'
}

function navigate(location: string) {
  const normalized = location.trim().replace(/\/+$/, '') || '/'
  if (!normalized.startsWith('/')) {
    listError.value = '请输入以 / 开头的路径'
    return
  }
  if (normalized === directory.value) {
    editingPath.value = false
    void refresh(1)
    return
  }
  if (isPicker.value) {
    pickerDirectory.value = normalized
    return
  }
  void router.push({
    name: 'files',
    query: { path: normalized },
  })
}

function stepHistory(direction: -1 | 1) {
  const next = historyIndex.value + direction
  const location = directoryHistory.value[next]
  if (location === undefined)
    return
  historyIndex.value = next
  navigate(location)
}

async function pastePath(event: ClipboardEvent) {
  const location = event.clipboardData?.getData('text/plain').trim()
  if (isPicker.value || !location?.startsWith('/') || /[\r\n]/.test(location))
    return

  await nextTick()
  if (!editingPath.value || pathInput.value.trim() !== location)
    return

  linkRequest?.abort()
  const request = new AbortController()
  linkRequest = request
  const currentRoute = route.fullPath
  const target = await resolvePath(location, request.signal).catch(() => undefined)
  if (!target || target.directory || request.signal.aborted || currentRoute !== route.fullPath
    || !editingPath.value || pathInput.value.trim() !== location) {
    return
  }

  editingPath.value = false
  const query = resolvedPathQuery(target)
  if (query.path === directory.value && query.focus === focusedFile.value) {
    locateFocusedFile = true
    await refresh(1)
  }
  else {
    await router.push({ name: 'files', query })
  }
}

function scrollPath(event: WheelEvent) {
  const viewport = event.currentTarget as HTMLElement
  if (event.ctrlKey || event.shiftKey || event.deltaX || !event.deltaY)
    return

  const previousLeft = viewport.scrollLeft
  const unit = event.deltaMode === 1
    ? 16
    : event.deltaMode === 2
      ? viewport.clientWidth
      : 1
  viewport.scrollLeft += event.deltaY * unit
  if (viewport.scrollLeft !== previousLeft)
    event.preventDefault()
}

async function editPath() {
  pathInput.value = directory.value
  editingPath.value = true
  await nextTick()
  pathField.value?.focus()
}

async function copyText(value: string, successMessage: string) {
  try {
    await navigator.clipboard.writeText(value)
    Message.success(successMessage)
  }
  catch {
    Message.error('无法访问剪贴板')
  }
}

function shellPath(path: string) {
  if (/^[\w./-]+$/.test(path))
    return path
  // 用 Bash 的转义字符串传入路径，避免引号、换行等文件名字符被解释为输入。
  const escaped = Array.from(path, (character) => {
    const code = character.charCodeAt(0)
    if (code < 32 || code === 127)
      return `\\x${code.toString(16).padStart(2, '0')}`
    return character === '\'' || character === '\\'
      ? `\\${character}`
      : character
  }).join('')
  return `$'${escaped}'`
}

async function openFileTerminal(action: 'openTerminal' | 'runScript', entry: { kind: string, name: string }) {
  if (fileTerminalSending.value || (entry.kind !== 'file' && entry.kind !== 'directory')) {
    return
  }
  let mode: 'directory' | 'stat' | 'bash' | 'python'
  if (action === 'runScript') {
    if (entry.kind !== 'file' || !/\.(?:sh|py)$/i.test(entry.name)) {
      return
    }
    mode = /\.py$/i.test(entry.name)
      ? 'python'
      : 'bash'
  }
  else {
    mode = entry.kind === 'directory'
      ? 'directory'
      : 'stat'
  }
  fileTerminal.value = {
    mode,
    cwd: mode === 'directory'
      ? entryPath(entry.name)
      : directory.value,
    name: entry.name,
  }
  fileTerminalPython.value = 'python3'
  fileTerminalTarget.value = ''
  fileTerminalError.value = ''
  fileTerminalLoading.value = true
  try {
    await fileTerminalStore.refresh()
    const lastSession = fileTerminalStore.lastCommandSession
    if (lastSession && fileTerminalSessions.value.some(session => session.id === lastSession))
      fileTerminalTarget.value = lastSession
  }
  catch (cause) {
    fileTerminalError.value = cause instanceof Error
      ? cause.message
      : '无法读取终端会话'
  }
  finally {
    fileTerminalLoading.value = false
  }
}

function cancelFileTerminal() {
  if (!fileTerminalSending.value)
    fileTerminal.value = undefined
}

function submitFileTerminal() {
  if (!fileTerminal.value || fileTerminalLoading.value || fileTerminalSending.value)
    return
  fileTerminalSending.value = true
  fileTerminalError.value = ''
}

async function runFileTerminalAfterClose() {
  if (!fileTerminalSending.value || !fileTerminal.value)
    return
  try {
    await fileTerminalStore.runCommand(fileTerminalTarget.value || undefined, fileTerminalCommand.value)
    fileTerminal.value = undefined
  }
  catch (cause) {
    fileTerminalError.value = cause instanceof Error
      ? cause.message
      : '无法发送终端命令'
  }
  finally {
    fileTerminalSending.value = false
  }
}

function entryPath(name: string) {
  return `${directory.value.replace(/\/$/, '')}/${name}`
}

function canOpen(entry: FileEntry) {
  return entry.kind !== 'special'
}

function highlightedRow(entry: FileEntry) {
  return entry.name === focusedFile.value
    ? '[&>td]:bg-[var(--color-primary-light-1)]!'
    : ''
}

function formatDate(value: string) {
  return new Date(value).toLocaleString()
}

function formatSize(bytes: number) {
  if (bytes < 1024)
    return `${bytes} B`
  const units = ['KiB', 'MiB', 'GiB', 'TiB']
  const index = Math.min(units.length - 1, Math.floor(Math.log(bytes) / Math.log(1024)) - 1)
  return `${Number((bytes / 1024 ** (index + 1)).toFixed(2))} ${units[index]}`
}

function stageFile(entry: FileEntry, mode: 'copy' | 'cut') {
  if (!pasting.value)
    pendingFiles.set(entryPath(entry.name), mode)
}

function canBatchSelect(entry: FileEntry) {
  return entry.kind === 'file' || entry.kind === 'directory' || entry.kind === 'symlink'
}

function toggleEntry(entry: FileEntry, checked: boolean) {
  if (checked)
    selectedEntries.set(entry.name, entry)
  else
    selectedEntries.delete(entry.name)
}

function togglePage(checked: boolean) {
  for (const entry of selectablePageEntries.value)
    toggleEntry(entry, checked)
}

function stageSelection(mode: 'copy' | 'cut') {
  for (const entry of selectedEntries.values())
    stageFile(entry, mode)
  selectedEntries.clear()
}

function openBatchAction(operation: 'move' | 'delete') {
  openAction(operation)
  batchTargets.value = [
    ...selectedEntries.values(),
  ]
}

function openArchive(operation: 'compress' | 'extract', entry?: FileEntry) {
  const entries = entry
    ? [entry]
    : [
        ...selectedEntries.values(),
      ]
  archiveAction.value = {
    action: operation,
    paths: entries.map(item => entryPath(item.name)),
    destination: directory.value,
    batch: !entry,
  }
}

function archiveSubmitted() {
  if (archiveAction.value?.batch)
    selectedEntries.clear()
  archiveAction.value = undefined
}

function canPasteInto(targetDirectory: string) {
  const parent = targetDirectory.replace(/\/+$/, '')
  return !pasting.value && pendingFiles.size > 0 && [
    ...pendingFiles.keys(),
  ].every(source =>
    parent !== source && !parent.startsWith(`${source}/`),
  )
}

async function pasteFiles(targetDirectory: string) {
  if (!canPasteInto(targetDirectory))
    return

  pasting.value = true
  try {
    await enqueueFileBatch({
      action: 'paste',
      destination: targetDirectory,
      entries: [...pendingFiles].map(([path, mode]) => ({ path, mode })),
    })
    pendingFiles.clear()
    Message.success('粘贴已排队，可在后台任务中查看进度')
  }
  catch (error) {
    Message.error(message(error))
  }
  finally {
    pasting.value = false
  }
}

async function enqueueFileBatch(input: {
  action: 'paste' | 'move' | 'delete'
  destination?: string
  entries: { path: string, mode?: 'copy' | 'cut' }[]
}) {
  await checked(await fetch('/api/v1/files/batch-tasks', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(input),
  }))
}

function openAction(operation: FileAction, entry?: FileEntry) {
  forceDelete.value = false
  batchTargets.value = []
  moveSelection.value = []
  target.value = entry
  action.value = operation
  destination.value = operation === 'rename'
    ? entry?.name ?? ''
    : entry
      ? entryPath(entry.name)
      : ''
  actionError.value = ''
}

function closeAction() {
  if (!busy.value)
    action.value = undefined
}

function selectCreateAction(value: unknown) {
  if (value === 'create' || value === 'mkdir' || value === 'upload' || value === 'upload-directory' || value === 'resume-upload')
    openAction(value)
}

function canMoveInto(entry: FileEntry, location: string) {
  const source = entryPath(entry.name)
  return location !== directory.value && location !== source && !location.startsWith(`${source}/`)
}

async function submitAction() {
  if (!action.value || busy.value)
    return false
  const operation = action.value
  const entry = target.value
  const name = destination.value.trim()
  actionError.value = ''
  const moveDirectory = moveSelection.value[0]
  if (operation === 'delete' && forceDelete.value) {
    return submitForceDelete(batchTargets.value.length
      ? batchTargets.value
      : entry
        ? [entry]
        : [])
  }
  if (batchTargets.value.length && (operation === 'move' || operation === 'delete'))
    return submitBatchAction(operation, moveDirectory)
  if (operation === 'move' && (!entry || !moveDirectory || !canMoveInto(entry, moveDirectory))) {
    actionError.value = '请选择其他目录，目标不能是原目录或所选目录的子目录'
    return false
  }
  if ((!entry || operation === 'rename') && (!name || name.includes('/') || name.includes('\\'))) {
    actionError.value = '请输入单个文件或目录名称'
    return false
  }
  busy.value = true
  try {
    const location = entry
      ? entryPath(entry.name)
      : entryPath(name)
    await checked(await fetch(fileURL('change', location), {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        action: operation === 'move'
          ? 'rename'
          : operation,
        destination: operation === 'move' && moveDirectory && entry
          ? `${moveDirectory.replace(/\/$/, '')}/${entry.name}`
          : operation === 'rename'
            ? entryPath(name)
            : name,
      }),
    }))
    action.value = undefined
    Message.success(`${actionTitles[operation]}成功`)
    void refresh()
    return true
  }
  catch (error) {
    actionError.value = message(error)
    return false
  }
  finally {
    busy.value = false
  }
}

function openDownload(filename: string) {
  downloadTarget.value = {
    path: entryPath(filename),
    filename,
  }
}

async function submitForceDelete(entries: FileEntry[]) {
  if (!entries.length)
    return false
  busy.value = true
  try {
    await checked(await fetch('/api/v1/files/delete-tasks', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        paths: entries.map(entry => entryPath(entry.name)),
      }),
    }))
    for (const entry of entries)
      selectedEntries.delete(entry.name)
    action.value = undefined
    Message.success('强制删除已排队，可在后台任务中查看进度')
    return true
  }
  catch (error) {
    actionError.value = message(error)
    return false
  }
  finally {
    busy.value = false
  }
}

async function submitBatchAction(operation: 'move' | 'delete', moveDirectory?: string) {
  if (operation === 'move' && (!moveDirectory || batchTargets.value.some(entry => !canMoveInto(entry, moveDirectory)))) {
    actionError.value = '请选择其他目录，目标不能是原目录或所选目录的子目录'
    return false
  }
  busy.value = true
  try {
    const entries = batchTargets.value
    await enqueueFileBatch({
      action: operation,
      destination: moveDirectory,
      entries: entries.map(entry => ({
        path: entryPath(entry.name),
      })),
    })
    for (const entry of entries)
      selectedEntries.delete(entry.name)
    action.value = undefined
    Message.success(`${actionTitles[operation]}已排队，可在后台任务中查看进度`)
    return true
  }
  catch (error) {
    actionError.value = message(error)
    return false
  }
  finally {
    busy.value = false
  }
}

async function openEntry(entry: FileEntry) {
  const location = entryPath(entry.name)
  linkRequest?.abort()
  if (entry.kind === 'symlink') {
    const request = new AbortController()
    linkRequest = request
    try {
      const response = await checked(await fetch(fileURL('resolve-link', location), { signal: request.signal }))
      const target = await response.json() as ResolvedFilePath
      if (request.signal.aborted)
        return

      const query = resolvedPathQuery(target)
      if (query.path === directory.value && query.focus === focusedFile.value) {
        locateFocusedFile = true
        await refresh(1)
      }
      else {
        await router.push({ name: 'files', query })
      }
    }
    catch (error) {
      if (!request.signal.aborted)
        Message.error(message(error))
    }
    return
  }
  if (entry.kind === 'directory') {
    navigate(location)
    return
  }
  if (isPicker.value) {
    if (entry.kind === 'file' && props.selectableKinds.includes('file'))
      selectLocation(location)
    return
  }
  if (entry.kind === 'file' && archiveFormat(entry.name)) {
    openArchive('extract', entry)
    return
  }
  await openFilePreview(location)
}

async function locateSearchResult(location: string) {
  try {
    const target = await resolvePath(location)
    const query = resolvedPathQuery(target)
    searchDirectory.value = undefined
    if ('focus' in query && query.path === directory.value && query.focus === focusedFile.value) {
      locateFocusedFile = true
      await refresh(1)
    }
    else {
      await router.push({ name: 'files', query })
    }
  }
  catch (error) {
    Message.error(message(error))
  }
}

async function openSearchResult(location: string, keywords: string[], matchCase: boolean) {
  try {
    const target = await resolvePath(location)
    if (target.directory) {
      searchDirectory.value = undefined
      navigate(target.path)
    }
    else {
      await openFilePreview(target.path, { keywords, matchCase })
    }
  }
  catch (error) {
    Message.error(message(error))
  }
}

async function openFilePreview(location: string, find?: { keywords: string[], matchCase: boolean }) {
  previewRequest?.abort()
  const request = new AbortController()
  previewRequest = request
  openedPath.value = location
  previewVisible.value = true
  previewFind.value = find
  forceWrite.value = false
  preview.value = undefined
  previewError.value = ''
  textLines.value = []
  textLinesBefore.value = ''
  textLinesError.value = ''
  textLinesLoading.value = false
  followTextEnd.value = true
  discardPrompt.value = false
  previewLoading.value = true
  try {
    const response = await checked(await fetch(fileURL('inspect', location), { signal: request.signal }))
    const next = await response.json() as Preview
    const detectedLanguage = next.kind === 'text'
      ? await import('@/utils/fileLanguage')
          .then(({ fileLanguage }) => fileLanguage(location, next.text))
          .catch(() => 'plaintext')
      : 'plaintext'
    if (next.kind === 'text-lines') {
      const page = await readTextLines(location, request.signal)
      if (!request.signal.aborted) {
        textLines.value = page.entries
        textLinesBefore.value = page.before ?? ''
      }
    }
    if (!request.signal.aborted) {
      language.value = detectedLanguage
      preview.value = next
      if (next.kind === 'text')
        text.value = next.text
    }
  }
  catch (error) {
    if (!request.signal.aborted)
      previewError.value = message(error)
  }
  finally {
    if (!request.signal.aborted)
      previewLoading.value = false
  }
}

async function readTextLines(location: string, signal: AbortSignal, before?: string) {
  const response = await checked(await fetch(fileURL('text-lines', location, before
    ? { before }
    : {}), { signal }))
  return await response.json() as { entries: TextLine[], before?: string }
}

async function loadOlderTextLines() {
  const request = previewRequest
  if (!request || followTextEnd.value || !textLinesBefore.value || textLinesLoading.value)
    return
  textLinesLoading.value = true
  textLinesError.value = ''
  try {
    const page = await readTextLines(openedPath.value, request.signal, textLinesBefore.value)
    if (!request.signal.aborted && !followTextEnd.value) {
      textLines.value = [
        ...page.entries,
        ...textLines.value,
      ]
      textLinesBefore.value = page.before ?? ''
    }
  }
  catch (error) {
    if (!request.signal.aborted)
      textLinesError.value = message(error)
  }
  finally {
    if (!request.signal.aborted)
      textLinesLoading.value = false
  }
}

function closePreview() {
  if (!previewVisible.value || saving.value)
    return
  if (dirty.value) {
    discardPrompt.value = !discardPrompt.value
    return
  }
  previewRequest?.abort()
  previewVisible.value = false
}

function clearClosedPreview() {
  if (previewVisible.value)
    return
  openedPath.value = ''
  preview.value = undefined
}

async function saveText() {
  const current = preview.value
  if (current?.kind !== 'text' || !dirty.value || saving.value)
    return false
  saving.value = true
  previewError.value = ''
  try {
    const url = fileURL('change', openedPath.value)
    const response = await checked(await fetch(url, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        action: 'save',
        text: text.value,
        version: current.version,
        forceWrite: forceWrite.value,
      }),
    }))
    preview.value = { ...current, text: text.value, version: response.headers.get('X-File-Version') || current.version }
    Message.success('文件已保存')
    void refresh()
    return true
  }
  catch (error) {
    previewError.value = message(error)
    return false
  }
  finally {
    saving.value = false
  }
}

function saveOrDiscard() {
  if (discardPrompt.value) {
    if (preview.value?.kind === 'text')
      text.value = preview.value.text
    closePreview()
    return true
  }
  void saveText()
  return false
}

function refreshAfterDeleteTask() {
  if (!isPicker.value)
    void refresh()
}

onMounted(() => window.addEventListener('easy-deploy:files-updated', refreshAfterDeleteTask))
onBeforeUnmount(() => {
  window.removeEventListener('easy-deploy:files-updated', refreshAfterDeleteTask)
  linkRequest?.abort()
  previewRequest?.abort()
  detailsRequest?.abort()
})
</script>
