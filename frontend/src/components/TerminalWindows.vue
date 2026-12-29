<template>
  <teleport to="#app-terminal-layer">
    <transition-group name="zoom-modal" @after-enter="allowTerminalMount" @before-leave="forgetTerminalMount">
      <terminal-window
        v-for="(item, index) in terminal.windows"
        :key="item.session.id"
        :session="item.session"
        :layout="item.layout"
        :minimized="item.layout.minimized"
        :layer="200 + index"
        :entered="entered.has(item.session.id)"
        @end="ending = item.session"
      />
    </transition-group>
    <terminal-end-dialog :session="ending" @close="ending = undefined" />
  </teleport>
</template>

<script setup lang="ts">
import type { TerminalSession } from '@/stores/terminal'
import { defineAsyncComponent, onBeforeUnmount, ref, watch } from 'vue'
import { useTerminalStore } from '@/stores/terminal'

const props = defineProps<{ userId: number }>()
const terminal = useTerminalStore()
const TerminalWindow = defineAsyncComponent(() => import('./TerminalWindow.vue'))
const ending = ref<TerminalSession>()
const entered = ref(new Set<string>())

function allowTerminalMount(element: Element) {
  const id = element.getAttribute('data-terminal-session')
  if (id)
    entered.value.add(id)
}

function forgetTerminalMount(element: Element) {
  const id = element.getAttribute('data-terminal-session')
  if (id)
    entered.value.delete(id)
}

watch(() => props.userId, (id) => {
  terminal.initialize(id).catch(() => {
    // 暂时无法读取会话时，保留本地布局以便下次读取。
  })
}, { immediate: true })
onBeforeUnmount(terminal.reset)
</script>

<style>
@media (prefers-reduced-motion: reduce) {
  .terminal-floating-window.zoom-modal-enter-active,
  .terminal-floating-window.zoom-modal-leave-active {
    transition: none;
  }
}
</style>
