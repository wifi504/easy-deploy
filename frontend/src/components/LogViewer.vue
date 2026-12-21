<template>
  <div class="flex min-h-0 min-w-0 flex-col">
    <header class="mb-2 flex shrink-0 flex-wrap items-center justify-between gap-2">
      <slot name="title" />
      <div class="ml-auto flex flex-wrap items-center gap-2">
        <slot name="actions" />
      </div>
    </header>
    <slot name="notice" />
    <a-scrollbar
      outer-class="min-h-0 flex-1 overflow-hidden rounded-md border border-solid border-divider bg-[var(--log-background)]"
      class="h-full overscroll-contain text-xs text-[var(--color-text-1)] [overflow-anchor:none]"
      :class="follow ? 'overflow-hidden' : 'overflow-auto'"
      :hide="follow"
      :disable-horizontal="true"
      role="region"
      :aria-label="label"
      :tabindex="follow ? undefined : 0"
      @wheel.passive="handleWheel"
      @scroll="requestEarlier"
    >
      <div ref="content" class="relative" :style="entries.length ? { height: `${virtualizer.getTotalSize()}px` } : undefined">
        <p v-if="!entries.length && emptyText" class="m-0 p-3 text-[var(--color-text-2)]">
          {{ emptyText }}
        </p>
        <div
          v-for="row in virtualizer.getVirtualItems()"
          :key="String(row.key)"
          :ref="measureRow"
          :data-index="row.index"
          class="absolute inset-x-0 top-0 px-3 py-px whitespace-pre-wrap font-mono leading-relaxed [overflow-wrap:anywhere]"
          :style="{ transform: `translateY(${row.start}px)` }"
        >
          <slot name="prefix" :entry="entries[row.index]" /><template v-for="(part, index) in highlight(entries[row.index]!)" :key="index">
            <span v-if="part.tone" class="font-semibold" :style="{ color: `var(--log-${part.tone})` }">{{ part.text }}</span><template v-else>
              {{ part.text }}
            </template>
          </template>
        </div>
      </div>
    </a-scrollbar>
  </div>
</template>

<script setup lang="ts" generic="Entry extends { cursor: string, message: string, priority?: string }">
import type { ComponentPublicInstance } from 'vue'
import { useVirtualizer } from '@tanstack/vue-virtual'
import { computed, useTemplateRef, watch } from 'vue'

const props = withDefaults(defineProps<{ entries: readonly Entry[], label: string, follow?: boolean, emptyText?: string }>(), {
  emptyText: '暂无日志',
})

const emit = defineEmits<{ 'update:follow': [follow: boolean], 'reachStart': [] }>()

const content = useTemplateRef<HTMLDivElement>('content')
const virtualizer = useVirtualizer(computed(() => {
  const entries = props.entries
  return {
    count: entries.length,
    getScrollElement: () => content.value?.parentElement ?? null,
    getItemKey: (index: number) => entries[index]!.cursor,
    estimateSize: () => 22,
    overscan: 8,
    anchorTo: 'end',
    followOnAppend: props.follow,
    scrollEndThreshold: 16,
  }
}))

watch(() => props.follow, (follow) => {
  if (follow)
    virtualizer.value.scrollToEnd()
}, { flush: 'post' })

const levels = /\[(TRACE|DEBUG|INFO|NOTICE|WARN(?:ING)?|ERR(?:OR)?|FATAL|CRIT(?:ICAL)?|ALERT|EMERG(?:ENCY)?)\]|^(TRACE|DEBUG|INFO|NOTICE|WARN(?:ING)?|ERR(?:OR)?|FATAL|CRIT(?:ICAL)?|ALERT|EMERG(?:ENCY)?)(?=[\s:])/gi

function highlight(entry: Entry) {
  const parts: { text: string, tone?: string }[] = []
  let offset = 0
  for (const match of entry.message.matchAll(levels)) {
    const level = (match[1] ?? match[2])!.toUpperCase()
    const tone = level.startsWith('WARN')
      ? 'warning'
      : /^(?:TRACE|DEBUG)$/.test(level)
        ? 'muted'
        : /^(?:INFO|NOTICE)$/.test(level)
          ? 'info'
          : 'error'
    parts.push({
      text: entry.message.slice(offset, match.index),
    }, { text: match[0], tone })
    offset = match.index + match[0].length
  }
  if (!offset && /^[0-4]$/.test(entry.priority ?? '')) {
    const priority = Number(entry.priority)
    parts.push({
      text: priority === 4
        ? 'WARN '
        : 'ERROR ',
      tone: priority === 4
        ? 'warning'
        : 'error',
    })
  }
  parts.push({
    text: entry.message.slice(offset),
  })
  return parts
}

function requestEarlier() {
  const scrollElement = content.value?.parentElement
  if (!props.follow && scrollElement && scrollElement.scrollTop <= 16)
    emit('reachStart')
}

function handleWheel(event: WheelEvent) {
  if (event.deltaY >= 0 || event.ctrlKey)
    return
  if (props.follow)
    emit('update:follow', false)
  else
    requestEarlier()
}

function measureRow(element: Element | ComponentPublicInstance | null) {
  virtualizer.value.measureElement(element instanceof HTMLElement
    ? element
    : null)
}
</script>
