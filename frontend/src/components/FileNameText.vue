<template>
  <a-tooltip :content="name" :disabled="displayName === name" content-class="wrap-anywhere">
    <span class="grid min-w-0 flex-1 grid-cols-[minmax(0,1fr)]">
      <span v-if="naturalWidth" ref="naturalLabel" class="invisible col-start-1 row-start-1 w-max whitespace-nowrap" aria-hidden="true">{{ name }}</span>
      <span ref="label" class="col-start-1 row-start-1 truncate">{{ displayName }}</span>
    </span>
  </a-tooltip>
</template>

<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, useTemplateRef, watch } from 'vue'

const props = defineProps<{ name: string, naturalWidth?: boolean }>()
const label = useTemplateRef('label')
const naturalLabel = useTemplateRef('naturalLabel')
const displayName = ref(props.name)
const segmenter = new Intl.Segmenter(undefined, { granularity: 'grapheme' })
let observer: ResizeObserver | undefined
let measure: CanvasRenderingContext2D | null

function fitName() {
  const element = label.value
  if (!element || !measure)
    return

  const width = element.getBoundingClientRect().width
  const style = getComputedStyle(element)
  measure.font = `${style.fontWeight} ${style.fontSize} ${style.fontFamily}`
  const fullWidth = naturalLabel.value?.getBoundingClientRect().width ?? measure.measureText(props.name).width
  if (fullWidth <= width) {
    displayName.value = props.name
    return
  }

  const characters = Array.from(segmenter.segment(props.name), part => part.segment)
  let low = 1
  let high = characters.length - 1
  let shortened = '...'
  while (low <= high) {
    const keep = Math.floor((low + high) / 2)
    const tail = Math.floor(keep / 2)
    const start = characters.slice(0, keep - tail).join('')
    const end = characters.slice(characters.length - tail).join('')
    const candidate = `${start}...${end}`
    if (measure.measureText(candidate).width <= width) {
      shortened = candidate
      low = keep + 1
    }
    else {
      high = keep - 1
    }
  }
  displayName.value = shortened
}

onMounted(() => {
  measure = document.createElement('canvas').getContext('2d')
  observer = new ResizeObserver(fitName)
  if (label.value)
    observer.observe(label.value)
  fitName()
  void document.fonts.ready.then(fitName)
})
watch(() => props.name, fitName, { flush: 'post' })
onBeforeUnmount(() => observer?.disconnect())
</script>
