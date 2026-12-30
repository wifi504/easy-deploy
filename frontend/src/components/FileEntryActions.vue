<template>
  <div class="inline-flex items-center gap-1.5 whitespace-nowrap">
    <a-button v-if="!container" type="secondary" size="mini" :disabled="kind !== 'file'" @click="emit('download')">
      <template #icon>
        <icon-download />
      </template>
      下载
    </a-button>
    <a-button type="secondary" size="mini" @click="emit('details')">
      <template #icon>
        <icon-file />
      </template>
      属性
    </a-button>
    <a-dropdown trigger="click" :popup-max-height="440" @select="select">
      <a-button type="secondary" size="mini">
        <template #icon>
          <icon-more />
        </template>
        更多
      </a-button>
      <template #content>
        <a-doption value="copy" :disabled="!canManage || stagingDisabled">
          复制
        </a-doption>
        <a-doption value="copyPath">
          复制路径
        </a-doption>
        <a-doption value="cut" :disabled="!canManage || stagingDisabled">
          剪切
        </a-doption>
        <a-doption value="paste" :disabled="!canPaste || kind !== 'directory'">
          粘贴
        </a-doption>
        <a-doption value="move" :disabled="!canManage">
          移动
        </a-doption>
        <a-divider v-if="!container" class="my-1!" />
        <a-doption v-if="!container" value="openTerminal" :disabled="!canManage">
          打开终端
        </a-doption>
        <a-doption v-if="!container" value="runScript" :disabled="kind !== 'file' || !/\.(sh|py)$/i.test(name)">
          终端执行
        </a-doption>
        <a-divider class="my-1!" />
        <a-doption value="rename" :disabled="!canManage">
          重命名
        </a-doption>
        <a-doption value="delete" :disabled="!canManage && kind !== 'symlink'" class="text-[rgb(var(--danger-6))]">
          删除
        </a-doption>
        <a-divider v-if="!container" class="my-1!" />
        <a-doption v-if="!container" value="compress" :disabled="!canManage">
          压缩
        </a-doption>
        <a-doption v-if="!container" value="extract" :disabled="kind !== 'file' || !archiveFormat(name)">
          解压
        </a-doption>
      </template>
    </a-dropdown>
  </div>
</template>

<script setup lang="ts">
import { IconDownload, IconFile, IconMore } from '@arco-design/web-vue/es/icon'
import { computed } from 'vue'
import { archiveFormat } from '@/utils/fileArchives'

const props = defineProps<{ name: string, kind: string, canPaste: boolean, stagingDisabled: boolean, container?: boolean }>()
const emit = defineEmits<{ action: [action: 'rename' | 'move' | 'delete'], details: [], download: [], copyPath: [], stage: [mode: 'copy' | 'cut'], paste: [], archive: [action: 'compress' | 'extract'], terminal: [action: 'openTerminal' | 'runScript'] }>()
const canManage = computed(() => props.kind === 'file' || props.kind === 'directory')

function select(value: unknown) {
  if (value === 'copyPath')
    emit('copyPath')
  else if (value === 'copy' || value === 'cut')
    emit('stage', value)
  else if (value === 'paste')
    emit('paste')
  else if (value === 'openTerminal' || value === 'runScript')
    emit('terminal', value)
  else if (value === 'compress' || value === 'extract')
    emit('archive', value)
  else if (value === 'rename' || value === 'move' || value === 'delete')
    emit('action', value)
}
</script>
