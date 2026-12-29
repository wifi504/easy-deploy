<template>
  <a-drawer v-bind="$attrs" popup-container="#app-drawer-layer" :placement="placement" :width="customWidth === undefined ? width : `min(${customWidth}px, 100%)`">
    <div
      v-if="placement === 'left' || placement === 'right'"
      role="separator"
      tabindex="0"
      aria-label="调整抽屉宽度"
      aria-orientation="vertical"
      :aria-valuenow="customWidth"
      class="absolute inset-y-0 z-10 w-3 cursor-ew-resize touch-none select-none outline-none after:absolute after:inset-y-0 after:left-0 after:w-0.5 hover:after:bg-[rgb(var(--primary-6))] focus-visible:after:bg-[rgb(var(--primary-6))]"
      :class="placement === 'left' ? 'right-0 after:left-auto after:right-0' : 'left-0'"
      @pointerdown="startResize"
      @pointermove="moveResize"
      @lostpointercapture="drag = undefined"
      @keydown.left.prevent="resizeByKey($event, -1)"
      @keydown.right.prevent="resizeByKey($event, 1)"
    />
    <slot />
    <template v-for="name in forwardedSlots" #[name]>
      <slot :name="name" />
    </template>
  </a-drawer>
</template>

<script setup lang="ts">
import { computed, ref, useSlots } from 'vue'

defineOptions({ inheritAttrs: false })
const props = withDefaults(defineProps<{
  placement?: 'left' | 'right' | 'top' | 'bottom'
  width?: string | number
}>(), { placement: 'right', width: 'min(42rem, 100vw)' })

const customWidth = ref<number>()
const slots = useSlots()
const forwardedSlots = computed(() => ['header', 'title', 'footer'].filter(name => slots[name]))
let drag: { id: number, x: number, width: number } | undefined

function drawerWidth(event: Event) {
  return (event.currentTarget as HTMLElement).closest('.arco-drawer')?.getBoundingClientRect().width
}

function resize(width: number) {
  const maxWidth = document.documentElement.clientWidth
  customWidth.value = Math.round(Math.max(Math.min(240, maxWidth), Math.min(width, maxWidth)))
}

function startResize(event: PointerEvent) {
  if (event.button !== 0)
    return
  const width = drawerWidth(event)
  if (width === undefined)
    return
  drag = { id: event.pointerId, x: event.clientX, width }
  const handle = event.currentTarget as HTMLElement
  handle.setPointerCapture(event.pointerId)
}

function moveResize(event: PointerEvent) {
  if (!drag || drag.id !== event.pointerId)
    return
  const delta = event.clientX - drag.x
  resize(drag.width + (props.placement === 'right'
    ? -delta
    : delta))
}

function resizeByKey(event: KeyboardEvent, direction: number) {
  const width = drawerWidth(event)
  if (width !== undefined) {
    resize(width + (props.placement === 'right'
      ? -direction
      : direction) * 24)
  }
}
</script>
