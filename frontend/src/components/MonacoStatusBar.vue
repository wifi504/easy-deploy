<template>
  <a-scrollbar class="overflow-x-auto" outer-class="border-0 border-t border-solid border-divider">
    <div class="flex min-w-max items-center gap-2 px-2 py-1 text-xs whitespace-nowrap" role="group" aria-label="编辑器状态栏">
      <span v-if="position" class="tabular-nums">行 {{ position.lineNumber }}，列 {{ position.column }}</span>
      <div class="ml-auto flex items-center gap-2">
        <div class="w-32">
          <a-select :model-value="language" :options="languages" :disabled="busy" size="mini" allow-search aria-label="语法高亮语言" @change="emit('language', String($event))" />
        </div>
        <div class="w-[4.5rem]">
          <a-select :model-value="eol" :disabled="busy || readonly" size="mini" aria-label="换行符" @change="emit('eol', $event === 'CRLF' ? 'CRLF' : 'LF')">
            <a-option value="LF" label="LF" />
            <a-option value="CRLF" label="CRLF" />
          </a-select>
        </div>
        <label class="flex items-center gap-2">
          自动换行
          <a-switch :model-value="wrap" :disabled="busy" size="small" aria-label="自动换行" @change="emit('wrap', $event === true)" />
        </label>
        <slot />
      </div>
    </div>
  </a-scrollbar>
</template>

<script setup lang="ts">
defineProps<{
  language: string
  languages: { value: string, label: string }[]
  eol: 'LF' | 'CRLF'
  wrap: boolean
  position?: { lineNumber: number, column: number }
  busy?: boolean
  readonly?: boolean
}>()
const emit = defineEmits<{ language: [string], eol: ['LF' | 'CRLF'], wrap: [boolean] }>()
</script>
