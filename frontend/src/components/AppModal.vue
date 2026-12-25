<template>
  <a-modal
    v-bind="$attrs"
    :fullscreen="fullscreen || expanded"
    :modal-class="['app-modal', { 'app-modal-expandable': expandable }]"
    body-class="app-modal-body"
    @close="expanded = false"
  >
    <a-scrollbar outer-class="app-modal-scroll flex min-h-0 flex-col overflow-hidden" class="min-h-0 overflow-auto overscroll-contain" disable-horizontal>
      <div class="app-modal-content">
        <slot />
      </div>
    </a-scrollbar>
    <template v-if="$slots.title || expandable" #title>
      <slot name="title">
        {{ $attrs.title }}
      </slot>
      <a-tooltip v-if="expandable" :content="fullscreenLabel">
        <a-button class="app-modal-fullscreen-toggle" type="text" size="mini" :aria-label="fullscreenLabel" @click="expanded = !expanded">
          <template #icon>
            <icon-fullscreen-exit v-if="expanded" />
            <icon-fullscreen v-else />
          </template>
        </a-button>
      </a-tooltip>
    </template>
    <template v-if="$slots.footer" #footer>
      <slot name="footer" />
    </template>
  </a-modal>
</template>

<script setup lang="ts">
import { IconFullscreen, IconFullscreenExit } from '@arco-design/web-vue/es/icon'
import { computed, ref } from 'vue'

defineOptions({ inheritAttrs: false })
defineProps<{ expandable?: boolean, fullscreen?: boolean }>()

const expanded = ref(false)
const fullscreenLabel = computed(() => expanded.value ? '退出全屏' : '全屏')
</script>

<style>
.arco-modal-wrapper > .app-modal:not(.arco-modal-fullscreen) {
  box-sizing: border-box;
  display: inline-flex;
  flex-direction: column;
  max-width: calc(100% - 2rem);
  max-height: calc(100dvh - 2rem);
}

.arco-modal-wrapper > .app-modal:not(.arco-modal-simple, .arco-modal-fullscreen) {
  width: 42rem;
}

.app-modal .arco-modal-header {
  flex-shrink: 0;
  height: auto;
  min-height: 3rem;
}

.app-modal .arco-modal-title {
  min-width: 0;
  overflow-wrap: anywhere;
}

.app-modal-expandable .arco-modal-header {
  position: relative;
}

.app-modal-expandable .arco-modal-title {
  padding-inline: 1.5rem;
}

.app-modal-expandable .app-modal-fullscreen-toggle {
  position: absolute;
  inset-inline-end: 0.75rem;
  top: 50%;
  transform: translateY(-50%);
  color: var(--color-text-1);
}

.app-modal-expandable .arco-modal-header:has(.arco-modal-close-btn) .app-modal-fullscreen-toggle {
  inset-inline-end: 2.5rem;
}

.app-modal.arco-modal-fullscreen {
  border-radius: 0;
}

.app-modal.arco-modal-fullscreen .app-modal-body,
.app-modal.arco-modal-fullscreen .app-modal-scroll,
.app-modal.arco-modal-fullscreen .app-modal-scroll > .arco-scrollbar-container {
  flex: 1;
}

.app-modal.arco-modal-fullscreen .app-modal-content {
  display: flex;
  flex-direction: column;
  height: 100%;
  box-sizing: border-box;
}

.app-modal.arco-modal-fullscreen .app-modal-content > .app-modal-expand,
.app-modal.arco-modal-fullscreen .app-modal-expand > .app-modal-expand {
  display: flex;
  flex: 1;
  flex-direction: column;
  height: auto;
  max-height: none;
  min-height: 10rem;
}

.app-modal.arco-modal-fullscreen .app-modal-expand > .monaco-editor-surface {
  flex: 1;
  height: auto !important;
}

.app-modal.arco-modal-fullscreen .arco-modal-footer {
  flex-shrink: 0;
}

.app-modal .arco-modal-body {
  min-height: 0;
  overscroll-behavior: contain;
  overflow-wrap: anywhere;
}

.app-modal .arco-modal-body.app-modal-body {
  display: flex;
  flex-direction: column;
  overflow: hidden;
  padding: 0;
}

.app-modal-content {
  min-width: 0;
  padding: 24px 20px;
}

.app-modal .arco-modal-footer {
  display: flex;
  flex-wrap: wrap;
  justify-content: flex-end;
  gap: 0.5rem 0.75rem;
}

.app-modal.arco-modal-simple .arco-modal-footer {
  justify-content: center;
}

.arco-modal-wrapper .app-modal .arco-modal-footer > .arco-btn {
  margin-left: 0;
  max-width: 100%;
  height: auto;
  min-height: 2rem;
  white-space: normal;
}

@media (max-width: 480px), (max-height: 480px) {
  .arco-modal-wrapper > .app-modal:not(.arco-modal-fullscreen) {
    max-width: calc(100% - 1rem);
    max-height: calc(100dvh - 1rem);
  }

  .app-modal:not(.arco-modal-simple) > .arco-modal-footer {
    padding: 0.75rem 1rem;
  }

  .app-modal-content {
    padding: 0.75rem 1rem;
  }

  .app-modal.arco-modal-simple {
    padding: 1rem;
  }

  .app-modal.arco-modal-simple .arco-modal-header {
    margin-bottom: 0.75rem;
  }

  .app-modal.arco-modal-simple .arco-modal-footer {
    margin-top: 0.75rem;
  }
}
</style>
