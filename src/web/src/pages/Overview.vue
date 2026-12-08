<script setup>
import { ref, onMounted, onUnmounted, inject } from "vue";
import { api, state } from "../api";
import PageHeader from "../components/PageHeader.vue";

const data = ref(null);
const error = ref("");
let stop;
let timer;
let debounce;
async function load() {
  try {
    data.value = await api("overview");
    state.cursor = Math.max(state.cursor, data.value.cursor);
    error.value = "";
  } catch (e) {
    error.value = e.message;
  }
}
onMounted(() => {
  load();
  stop = injectEvents((event) => {
    if (event.type === "log") return;
    clearTimeout(debounce);
    debounce = setTimeout(load, 150);
  });
  timer = setInterval(load, 30000);
});
const injectEvents = inject("events");
onUnmounted(() => {
  stop?.();
  clearInterval(timer);
  clearTimeout(debounce);
});
const colors = {
  running: "blue",
  queued: "orange",
  succeeded: "green",
  failed: "red",
};
</script>

<template>
  <PageHeader title="概览" description="本机服务、部署与工作流的实时状态">
    <a-button @click="load"
      ><template #icon><icon-refresh /></template>刷新</a-button
    >
  </PageHeader>
  <a-alert v-if="error" type="error" class="mb">{{ error }}</a-alert>
  <template v-if="data">
    <div class="metric-grid">
      <a-card
        ><a-statistic title="项目 / 服务" :value="data.services"
          ><template #prefix><icon-apps /></template
          ><template #suffix
            ><span class="muted">{{ data.projects }} 个项目</span></template
          ></a-statistic
        ></a-card
      >
      <a-card
        ><a-statistic title="进行中的部署" :value="data.active.length"
          ><template #prefix><icon-cloud /></template></a-statistic
      ></a-card>
      <a-card
        ><a-statistic title="24 小时部署成功" :value="data.succeeded"
          ><template #prefix><icon-check-circle /></template></a-statistic
      ></a-card>
      <a-card
        ><a-statistic title="24 小时部署失败" :value="data.failed"
          ><template #prefix><icon-close-circle /></template></a-statistic
      ></a-card>
    </div>
    <div class="two-col">
      <a-card title="当前部署" :bordered="false">
        <div v-for="run in data.active" :key="run.id" class="run-row">
          <div class="kv">
            <router-link :to="'/services/' + run.service_id">{{
              run.name
            }}</router-link
            ><a-tag :color="colors[run.status]">{{ run.status }}</a-tag>
          </div>
          <p class="muted mt">
            {{ run.version }} ·
            {{ run.trigger === "manual" ? "手动" : "自动" }} ·
            {{ run.phase || "等待并发名额" }}
          </p>
        </div>
        <a-empty v-if="!data.active.length" description="没有正在进行的部署" />
      </a-card>
      <a-card title="Gitea 工作流" :bordered="false">
        <div
          v-for="run in data.workflows.filter((x) =>
            ['queued', 'waiting', 'in_progress', 'running'].includes(x.state),
          )"
          :key="run.id"
          class="run-row"
        >
          <div class="kv">
            <a :href="run.html_url" target="_blank" rel="noopener"
              >{{ run.repository }} · {{ run.name }}</a
            ><a-tag color="blue">{{ run.state }}</a-tag>
          </div>
          <p class="muted">
            {{ run.head_branch }} · 第 {{ run.run_attempt || 1 }} 次运行
          </p>
        </div>
        <a-empty
          v-if="
            !data.workflows.some((x) =>
              ['queued', 'waiting', 'in_progress', 'running'].includes(x.state),
            )
          "
          description="已订阅范围内没有活跃工作流"
        />
      </a-card>
    </div>
  </template>
  <a-spin v-else />
</template>
