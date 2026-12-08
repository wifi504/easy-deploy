<script setup>
import { ref, onMounted } from "vue";
import { useRouter } from "vue-router";
import { Message, Modal } from "@arco-design/web-vue";
import { api } from "../api";
import PageHeader from "../components/PageHeader.vue";

const projects = ref([]);
const services = ref([]);
const visible = ref(false);
const form = ref({});
const busy = ref(false);
const router = useRouter();
async function load() {
  try {
    [projects.value, services.value] = await Promise.all([
      api("projects"),
      api("services"),
    ]);
  } catch (e) {
    Message.error(e.message);
  }
}
function edit(project) {
  form.value = project
    ? { ...project }
    : { name: "", description: "", revision: 0 };
  visible.value = true;
}
async function save() {
  busy.value = true;
  try {
    await api(
      "projects" + (form.value.id ? "/" + form.value.id : ""),
      form.value.id ? "PUT" : "POST",
      form.value,
    );
    visible.value = false;
    await load();
  } catch (e) {
    Message.error(e.message);
  } finally {
    busy.value = false;
  }
}
function remove(project) {
  Modal.warning({
    title: "删除项目及全部服务？",
    content:
      "下属服务的配置、历史和日志将不可恢复。正在部署或未停用转发入口时会阻止删除。线上容器不会被隐式删除。",
    hideCancel: false,
    onOk: async () => {
      try {
        await api("projects/" + project.id, "DELETE");
        await load();
      } catch (e) {
        Message.error(e.message);
      }
    },
  });
}
onMounted(load);
</script>

<template>
  <PageHeader
    title="项目管理"
    description="将前后端、多环境归组，每个服务独立部署"
  >
    <a-button type="primary" @click="edit()"
      ><template #icon><icon-plus /></template>新建项目</a-button
    >
  </PageHeader>
  <a-empty v-if="!projects.length" description="先创建一个项目，再添加服务" />
  <a-card
    v-for="project in projects"
    :key="project.id"
    class="section"
    :title="project.name"
  >
    <template #extra
      ><a-space
        ><a-button type="text" @click="edit(project)">编辑</a-button
        ><a-button type="text" status="danger" @click="remove(project)"
          >删除</a-button
        ></a-space
      ></template
    >
    <p v-if="project.description" class="muted mb">{{ project.description }}</p>
    <a-table
      :data="services.filter((s) => s.project_id === project.id)"
      :pagination="false"
      row-key="id"
    >
      <template #columns>
        <a-table-column title="服务" data-index="name"
          ><template #cell="{ record }"
            ><router-link :to="'/services/' + record.id">{{
              record.name
            }}</router-link></template
          ></a-table-column
        >
        <a-table-column title="环境" data-index="environment" />
        <a-table-column title="制品" data-index="package" />
        <a-table-column title="当前版本"
          ><template #cell="{ record }">{{
            record.current?.version || "尚未部署"
          }}</template></a-table-column
        >
        <a-table-column title="自动部署"
          ><template #cell="{ record }"
            ><a-tag :color="record.automatic ? 'blue' : 'gray'">{{
              record.automatic ? record.interval + " 秒" : "已关闭"
            }}</a-tag></template
          ></a-table-column
        >
        <a-table-column title="入口"
          ><template #cell="{ record }">{{
            record.entry_port || "—"
          }}</template></a-table-column
        >
      </template>
    </a-table>
    <a-button
      class="mt"
      @click="
        router.push({ path: '/services/new', query: { project: project.id } })
      "
      ><template #icon><icon-plus /></template>添加服务</a-button
    >
  </a-card>
  <a-modal
    v-model:visible="visible"
    :footer="false"
    :title="form.id ? '编辑项目' : '新建项目'"
  >
    <a-form layout="vertical" @submit-success="save"
      ><a-form-item label="项目名称" required
        ><a-input v-model="form.name" /></a-form-item
      ><a-form-item label="说明"
        ><a-textarea v-model="form.description" /></a-form-item
      ><a-button type="primary" html-type="submit" :loading="busy"
        >保存</a-button
      ></a-form
    >
  </a-modal>
</template>
