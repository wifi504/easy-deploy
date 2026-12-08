<script setup>
import { ref, onMounted, onUnmounted, inject, computed } from "vue";
import { useRoute } from "vue-router";
import { Message } from "@arco-design/web-vue";
import { api } from "../api";
import PageHeader from "../components/PageHeader.vue";
import LogPanel from "../components/LogPanel.vue";
const route = useRoute(),
  runs = ref([]),
  selected = ref(null),
  visible = ref(false);
const subscribe = inject("events");
let stop;
async function load() {
  try {
    runs.value = (
      await api(
        "deployment-runs" +
          (route.query.service_id
            ? "?service_id=" + route.query.service_id
            : ""),
      )
    ).reverse();
  } catch (e) {
    Message.error(e.message);
  }
}
onMounted(() => {
  load();
  stop = subscribe((e) => {
    if (e.type === "run" || e.type === "reset") load();
  });
});
onUnmounted(() => stop?.());
</script>
<template>
  <PageHeader title="运行记录" description="手动、自动部署的阶段与最终结果"
    ><a-button @click="load">刷新</a-button></PageHeader
  >
  <a-card
    ><a-table :data="runs" row-key="id" :pagination="{ pageSize: 20 }"
      ><template #columns>
        <a-table-column title="服务"
          ><template #cell="{ record }"
            ><router-link :to="'/services/' + record.service_id">{{
              record.name
            }}</router-link></template
          ></a-table-column
        >
        <a-table-column title="版本" data-index="version" />
        <a-table-column title="触发"
          ><template #cell="{ record }">{{
            record.trigger === "manual" ? "手动" : "自动"
          }}</template></a-table-column
        >
        <a-table-column title="状态"
          ><template #cell="{ record }"
            ><a-tag
              :color="
                record.status === 'failed'
                  ? 'red'
                  : record.status === 'succeeded'
                    ? 'green'
                    : 'blue'
              "
              >{{ record.status }}</a-tag
            ></template
          ></a-table-column
        >
        <a-table-column title="阶段" data-index="phase" />
        <a-table-column title="时间"
          ><template #cell="{ record }">{{
            new Date(record.created).toLocaleString("zh-CN")
          }}</template></a-table-column
        >
        <a-table-column title="操作"
          ><template #cell="{ record }"
            ><a-space
              ><a-button
                type="text"
                @click="
                  selected = record;
                  visible = true;
                "
                >详情与日志</a-button
              ></a-space
            ></template
          ></a-table-column
        >
      </template></a-table
    ></a-card
  >
  <a-drawer
    v-model:visible="visible"
    :width="820"
    title="部署详情"
    :footer="false"
    ><template v-if="selected"
      ><a-descriptions
        :column="2"
        :data="[
          { label: '服务', value: selected.name },
          { label: '版本', value: selected.version },
          { label: '状态', value: selected.status },
          { label: '阶段', value: selected.phase },
          { label: '来源服务器', value: selected.server_name },
          { label: '摘要', value: selected.digest || '—' },
        ]"
      /><a-alert v-if="selected.error" type="error" class="mt mb">{{
        selected.error
      }}</a-alert
      ><a-alert v-if="selected.warning" type="warning" class="mt mb">{{
        selected.warning
      }}</a-alert
      ><LogPanel
        class="mt"
        :owner="selected.service_id"
        :run="selected.id"
      /> </template
  ></a-drawer>
</template>
