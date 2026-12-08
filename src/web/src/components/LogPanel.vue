<script setup>
import { ref, watch, onUnmounted, inject } from "vue";
import { api } from "../api";
const props = defineProps({ owner: String, run: String });
const logs = ref([]),
  error = ref(""),
  hasOlder = ref(false),
  loading = ref(false);
const truncated = ref(false);
const level = ref("");
const phase = ref("");
let generation = 0;
let timer;
const subscribe = inject("events");
const unsubscribe = subscribe?.((event) => {
  if (
    event.type === "reset" ||
    (event.type === "log" && event.entity_id === props.owner)
  ) {
    clearTimeout(timer);
    timer = setTimeout(load, 100);
  }
});
async function load(older = false) {
  if (!props.owner) return;
  const requestGeneration = generation;
  loading.value = true;
  try {
    const before = older ? logs.value.at(-1)?.id : 0;
    const page = await api(
      "logs?owner=" +
        encodeURIComponent(props.owner) +
        (props.run ? "&run=" + encodeURIComponent(props.run) : "") +
        "&level=" +
        encodeURIComponent(level.value) +
        "&phase=" +
        encodeURIComponent(phase.value) +
        (before ? "&before=" + before : ""),
    );
    if (requestGeneration !== generation) return;
    if (older) {
      logs.value = [...logs.value, ...page];
      hasOlder.value = page.length === 200;
    } else {
      const merged = new Map(logs.value.map((line) => [line.id, line]));
      page.forEach((line) => merged.set(line.id, line));
      logs.value = [...merged.values()].sort(
        (left, right) => right.id - left.id,
      );
      if (logs.value.length <= 200) hasOlder.value = page.length === 200;
    }
    if (logs.value.length > 2000) {
      logs.value = older ? logs.value.slice(-2000) : logs.value.slice(0, 2000);
      truncated.value = true;
    }
    error.value = "";
  } catch (e) {
    if (requestGeneration === generation) error.value = e.message;
  } finally {
    if (requestGeneration === generation) loading.value = false;
  }
}
watch(
  () => [props.owner, props.run, level.value, phase.value],
  () => {
    generation++;
    logs.value = [];
    hasOlder.value = false;
    truncated.value = false;
    load();
  },
  { immediate: true },
);
onUnmounted(() => {
  clearTimeout(timer);
  unsubscribe?.();
});
</script>
<template>
  <a-space class="mb">
    <a-select
      v-model="level"
      allow-clear
      placeholder="全部级别"
      style="width: 140px"
    >
      <a-option value="info">信息</a-option>
      <a-option value="warn">警告</a-option>
      <a-option value="error">错误</a-option>
    </a-select>
    <a-input
      v-model="phase"
      allow-clear
      placeholder="按阶段筛选，例如 verifying"
      style="width: 260px"
    />
  </a-space>
  <a-alert v-if="error" type="error">{{ error }}</a-alert>
  <a-alert v-if="truncated" type="info"
    >当前窗口最多展示 2000
    条日志，可继续加载更早记录或刷新页面查看最新日志。</a-alert
  >
  <a-button v-if="hasOlder" :loading="loading" @click="load(true)"
    >加载更早日志</a-button
  >
  <div class="log-console">
    <div v-for="line in [...logs].reverse()" :key="line.id">
      <span class="log-time">{{
        new Date(line.at).toLocaleString("zh-CN")
      }}</span>
      <span :class="line.level">[{{ line.level }}] {{ line.phase }}</span>
      <pre>{{ line.message }}</pre>
    </div>
    <a-empty v-if="!logs.length" description="暂无日志" />
  </div>
</template>
