<script setup>
import { ref, onMounted, computed } from "vue";
import { useRoute, useRouter } from "vue-router";
import { Message, Modal } from "@arco-design/web-vue";
import { api } from "../api";
import PageHeader from "../components/PageHeader.vue";
const route = useRoute(),
  router = useRouter();
const tab = ref(route.query.tab || "containers"),
  rows = ref([]),
  busy = ref(false),
  error = ref(""),
  output = ref(""),
  visible = ref(false);
const tabs = [
  ["containers", "容器"],
  ["compose", "编排"],
  ["images", "镜像"],
  ["networks", "网络"],
  ["volumes", "卷"],
];
const composeProject = ref("");
function projectLabel(row) {
  const label = String(row.Labels || "")
    .split(",")
    .find((value) => value.startsWith("com.docker.compose.project="));
  return label?.slice("com.docker.compose.project=".length) || "";
}
const composeProjects = computed(() => [
  ...new Set(rows.value.map(projectLabel).filter(Boolean)),
]);
const visibleRows = computed(() => {
  if (tab.value !== "compose") return rows.value;
  return rows.value.filter(
    (row) =>
      projectLabel(row) &&
      (!composeProject.value || projectLabel(row) === composeProject.value),
  );
});
async function load() {
  busy.value = true;
  try {
    rows.value = await api("docker/" + tab.value);
    error.value = "";
  } catch (e) {
    error.value = e.message;
    rows.value = [];
  } finally {
    busy.value = false;
  }
}
function identifier(row) {
  return row.ID || row.Name || row.Names;
}
async function execute(row, action, confirm = false) {
  try {
    const result = await api(
      "docker/" + (tab.value === "compose" ? "containers" : tab.value),
      "POST",
      { id: identifier(row), action, confirm },
    );
    output.value =
      result.result.output || (result.ok ? "操作完成" : "操作失败");
    visible.value = true;
    await load();
  } catch (e) {
    Message.error(e.message);
  }
}
function remove(row) {
  Modal.warning({
    title: "确认删除该资源？",
    content: "删除不可恢复；正在部署、使用中或受保护的资源将拒绝删除。",
    hideCancel: false,
    onOk: () => execute(row, "remove", true),
  });
}
onMounted(load);
</script>
<template>
  <PageHeader
    title="容器管理"
    description="操作本机 Docker，部署中资源受互斥保护"
    ><a-button :loading="busy" @click="load">刷新</a-button></PageHeader
  >
  <a-alert v-if="error" type="warning" class="mb">{{ error }}</a-alert>
  <a-card
    ><a-tabs
      v-model:active-key="tab"
      @change="
        (v) => {
          router.replace({ query: { tab: v } });
          load();
        }
      "
      ><a-tab-pane v-for="[key, label] in tabs" :key="key" :title="label"
    /></a-tabs>
    <a-alert v-if="tab === 'compose'" class="mb"
      >已有 Compose 容器分组仅用于观察，不提供 Compose 发布或配置导入。</a-alert
    >
    <a-select
      v-if="tab === 'compose'"
      v-model="composeProject"
      allow-clear
      placeholder="按编排项目筛选成员"
      class="mb"
      style="width: 280px"
    >
      <a-option
        v-for="project in composeProjects"
        :key="project"
        :value="project"
        >{{ project }}</a-option
      >
    </a-select>
    <a-table :data="visibleRows" :loading="busy" :pagination="{ pageSize: 20 }"
      ><template #columns>
        <a-table-column title="名称 / 标识"
          ><template #cell="{ record }"
            >{{ record.Names || record.Repository || record.Name || record.ID }}
            <p class="muted">{{ record.ID }}</p></template
          ></a-table-column
        >
        <a-table-column title="状态 / 类型"
          ><template #cell="{ record }">{{
            record.Status || record.Driver || record.Tag || "—"
          }}</template></a-table-column
        >
        <a-table-column title="端口 / 大小"
          ><template #cell="{ record }">{{
            record.Ports || record.Size || record.Scope || "—"
          }}</template></a-table-column
        >
        <a-table-column title="操作" :width="330"
          ><template #cell="{ record }"
            ><a-space wrap
              ><a-button size="small" @click="execute(record, 'inspect')"
                >详情</a-button
              ><template v-if="['containers', 'compose'].includes(tab)"
                ><a-button size="small" @click="execute(record, 'start')"
                  >启动</a-button
                ><a-button size="small" @click="execute(record, 'stop')"
                  >停止</a-button
                ><a-button size="small" @click="execute(record, 'restart')"
                  >重启</a-button
                ><a-button size="small" @click="execute(record, 'logs')"
                  >日志</a-button
                ><a-button
                  size="small"
                  @click="
                    execute(
                      record,
                      record.State === 'paused' ? 'unpause' : 'pause',
                    )
                  "
                  >{{ record.State === "paused" ? "恢复" : "暂停" }}</a-button
                ></template
              ><a-button
                v-if="tab !== 'compose'"
                size="small"
                status="danger"
                @click="remove(record)"
                >删除</a-button
              ></a-space
            ></template
          ></a-table-column
        >
      </template></a-table
    >
  </a-card>
  <a-modal
    v-model:visible="visible"
    title="Docker 操作结果"
    :footer="false"
    :width="760"
  >
    <pre class="log-console">{{ output }}</pre>
  </a-modal>
</template>
