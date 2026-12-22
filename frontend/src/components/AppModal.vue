<template>
  <a-modal v-bind="$attrs" modal-class="app-modal" body-class="app-modal-body">
    <a-scrollbar outer-class="flex min-h-0 flex-col overflow-hidden" class="min-h-0 overflow-auto overscroll-contain" disable-horizontal>
      <div class="app-modal-content">
        <slot />
      </div>
    </a-scrollbar>
    <template v-if="$slots.title" #title>
      <slot name="title" />
    </template>
    <template v-if="$slots.footer" #footer>
      <slot name="footer" />
    </template>
  </a-modal>
</template>

<script setup lang="ts">
defineOptions({ inheritAttrs: false })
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
