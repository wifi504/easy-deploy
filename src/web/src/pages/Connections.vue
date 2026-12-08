<script setup>
import { ref, onMounted } from "vue";
import { Message, Modal } from "@arco-design/web-vue";
import { api } from "../api";
import PageHeader from "../components/PageHeader.vue";
import LogPanel from "../components/LogPanel.vue";
const tab = ref("connections"),
  connections = ref([]),
  workflows = ref([]),
  visible = ref(false),
  form = ref({}),
  type = ref("connections"),
  busy = ref(false),
  logOwner = ref(""),
  logVisible = ref(false);
async function load() {
  try {
    [connections.value, workflows.value] = await Promise.all([
      api("connections"),
      api("workflows"),
    ]);
  } catch (e) {
    Message.error(e.message);
  }
}
function edit(kind, row) {
  type.value = kind;
  form.value = row
    ? { ...row }
    : {
        name: "",
        revision: 0,
        ...(kind === "connections"
          ? { url: "", token: "" }
          : {
              connection_id: "",
              owner: "",
              repository: "",
              workflow: "",
              branch: "",
              enabled: true,
              interval: 10,
            }),
      };
  visible.value = true;
}
async function save() {
  busy.value = true;
  try {
    await api(
      type.value + (form.value.id ? "/" + form.value.id : ""),
      form.value.id ? "PUT" : "POST",
      form.value,
    );
    visible.value = false;
    await load();
    Message.success("已保存");
  } catch (e) {
    Message.error(e.message);
  } finally {
    busy.value = false;
  }
}
async function test(kind, row) {
  try {
    await api(`${kind}/${row.id}/test`, "POST", {});
    Message.success("连接验证成功");
  } catch (e) {
    Message.error(e.message);
  }
}
async function logs(id) {
  logOwner.value = id;
  logVisible.value = true;
}
function remove(row) {
  Modal.warning({
    title: "删除此配置？",
    content:
      "仍被服务或工作流引用的配置不能删除。删除工作流订阅会清空其观察历史和日志。",
    hideCancel: false,
    onOk: async () => {
      try {
        await api(`${tab.value}/${row.id}`, "DELETE");
        await load();
      } catch (error) {
        Message.error(error.message);
      }
    },
  });
}
onMounted(load);
</script>
<template>
  <PageHeader
    title="连接与工作流"
    description="Gitea 连接全实例复用；工作流观察与项目部署独立"
  />
  <a-card
    ><a-tabs v-model:active-key="tab"
      ><a-tab-pane key="connections" title="Gitea 实例" /><a-tab-pane
        key="workflows"
        title="Gitea 工作流观察"
    /></a-tabs>
    <div class="toolbar">
      <p class="muted">
        {{
          tab === "connections"
            ? "只配置一次 URL 和 Token，各服务单独设置检查周期"
            : "仅观察排队到结束，不查询制品、不触发部署"
        }}
      </p>
      <a-button type="primary" @click="edit(tab)"
        >添加{{ tab === "connections" ? "实例" : "工作流订阅" }}</a-button
      >
    </div>
    <a-table
      :data="tab === 'connections' ? connections : workflows"
      :pagination="false"
      ><template #columns
        ><a-table-column title="名称" data-index="name" /><a-table-column
          title="配置"
          ><template #cell="{ record }">{{
            record.url || record.repository || record.target_id
          }}</template></a-table-column
        ><a-table-column title="状态"
          ><template #cell="{ record }"
            ><span class="muted">{{
              record.last_error ||
              (record.enabled === false ? "已暂停" : "已配置")
            }}</span></template
          ></a-table-column
        ><a-table-column title="操作"
          ><template #cell="{ record }"
            ><a-space
              ><a-button type="text" @click="edit(tab, record)">编辑</a-button
              ><a-button
                v-if="tab === 'connections'"
                type="text"
                @click="test(tab, record)"
                >验证连接</a-button
              ><a-button type="text" @click="logs(record.id)">日志</a-button
              ><a-button type="text" status="danger" @click="remove(record)"
                >删除</a-button
              ></a-space
            ></template
          ></a-table-column
        ></template
      ></a-table
    >
  </a-card>
  <a-modal
    v-model:visible="visible"
    :title="'配置' + (type === 'connections' ? ' Gitea' : '工作流观察')"
    :footer="false"
    :width="640"
    ><a-form layout="vertical" @submit-success="save"
      ><a-form-item label="名称" required
        ><a-input v-model="form.name"
      /></a-form-item>
      <template v-if="type === 'connections'"
        ><a-form-item label="Gitea URL" required
          ><a-input
            v-model="form.url"
            placeholder="https://gitea.example.com" /></a-form-item
        ><a-form-item label="Token" required
          ><a-input-password
            v-model="form.token"
            :placeholder="
              form.has_token
                ? '已保存，留空保留'
                : '有权读取包和所需工作流的 Token'
            " /></a-form-item
      ></template>
      <template v-if="type === 'workflows'"
        ><a-form-item label="Gitea 连接"
          ><a-select v-model="form.connection_id"
            ><a-option v-for="c in connections" :key="c.id" :value="c.id">{{
              c.name
            }}</a-option></a-select
          ></a-form-item
        >
        <div class="form-grid">
          <a-form-item label="Owner"
            ><a-input v-model="form.owner" /></a-form-item
          ><a-form-item label="仓库名"
            ><a-input v-model="form.repository" /></a-form-item
          ><a-form-item label="工作流名称 / ID（空为全部）"
            ><a-input v-model="form.workflow" /></a-form-item
          ><a-form-item label="分支（空为全部）"
            ><a-input v-model="form.branch"
          /></a-form-item>
        </div>
        <a-form-item label="启用观察"
          ><a-switch v-model="form.enabled" /></a-form-item
        ><a-form-item label="检查周期（秒）">
          <a-input-number
            v-model="form.interval"
            :min="5"
            :max="86400"
          /> </a-form-item
      ></template>
      <a-button type="primary" html-type="submit" :loading="busy"
        >保存</a-button
      ></a-form
    ></a-modal
  >
  <a-drawer
    v-model:visible="logVisible"
    title="诊断与观察日志"
    :width="780"
    :footer="false"
    ><LogPanel :owner="logOwner"
  /></a-drawer>
</template>
