<script setup>
import { ref, onMounted, watch } from "vue";
import { useRoute, useRouter } from "vue-router";
import { Message, Modal } from "@arco-design/web-vue";
import { api } from "../api";
import PageHeader from "../components/PageHeader.vue";
import LogPanel from "../components/LogPanel.vue";

const route = useRoute(),
  router = useRouter();
const form = ref({
  project_id: route.query.project || "",
  name: "",
  environment: "",
  connection_id: "",
  owner: "",
  package_type: "generic",
  package: "",
  file: "",
  version_rule: "newest",
  version: "",
  automatic: false,
  interval: 10,
  variables: [],
  target: "",
  static_health_url: "",
  static_health_file: "",
  revision: 0,
});
const connections = ref([]),
  owners = ref([]),
  projects = ref([]),
  packages = ref([]),
  versions = ref([]),
  files = ref([]);
const busy = ref(false),
  error = ref(""),
  tab = ref(route.query.tab || "config");
const deployVisible = ref(false),
  selectedVersion = ref("");
const isNew = route.params.id === "new";
const packagePage = ref(1);
const packageQuery = ref("");
const hasMorePackages = ref(false);
const fileVersion = ref("");
let packageRequest = 0;
let fileRequest = 0;
async function load() {
  try {
    [connections.value, projects.value] = await Promise.all([
      api("connections"),
      api("projects"),
    ]);
    if (!isNew) {
      form.value = await api("services/" + route.params.id);
    }
  } catch (e) {
    error.value = e.message;
  }
}
async function loadPackages(append = false) {
  if (!form.value.connection_id || !form.value.owner) return;
  const request = ++packageRequest;
  const page = append ? packagePage.value + 1 : 1;
  try {
    const query = new URLSearchParams({
      owner: form.value.owner,
      type: form.value.package_type,
      q: packageQuery.value,
      page: String(page),
    });
    const result = await api(
      `connections/${form.value.connection_id}/packages?${query}`,
    );
    if (request !== packageRequest) return;
    packages.value = append ? [...packages.value, ...result] : result;
    packagePage.value = page;
    hasMorePackages.value = result.length === 50;
  } catch (e) {
    Message.error(e.message);
  }
}
async function loadOwners() {
  owners.value = [];
  if (!form.value.connection_id) return;
  try {
    const ownerList = await api(
      `connections/${form.value.connection_id}/owners`,
    );
    owners.value = [
      ...new Set(
        [
          ownerList.username,
          ...(ownerList.organizations || []).map(
            (organization) => organization.username || organization.name,
          ),
        ].filter(Boolean),
      ),
    ];
  } catch (error) {
    Message.error(error.message);
  }
}
async function loadPackageFiles() {
  if (form.value.package_type !== "generic" || !form.value.package) return;
  const request = ++fileRequest;
  try {
    const query = new URLSearchParams({
      owner: form.value.owner,
      type: form.value.package_type,
      package: form.value.package,
    });
    const availableVersions = await api(
      `connections/${form.value.connection_id}/versions?${query}`,
    );
    if (request !== fileRequest) return;
    versions.value = availableVersions;
    fileVersion.value =
      form.value.version_rule === "fixed"
        ? form.value.version
        : availableVersions[0]?.version;
    if (!fileVersion.value) {
      files.value = [];
      return;
    }
    query.set("version", fileVersion.value);
    const availableFiles = await api(
      `connections/${form.value.connection_id}/files?${query}`,
    );
    if (request !== fileRequest) return;
    files.value = availableFiles;
  } catch (e) {
    if (request === fileRequest) Message.error(e.message);
  }
}
watch(
  () => [form.value.connection_id, form.value.owner, form.value.package_type],
  () => {
    packageRequest++;
    fileRequest++;
    packages.value = [];
    files.value = [];
    hasMorePackages.value = false;
  },
);
async function save() {
  busy.value = true;
  try {
    const saved = await api(
      "services" + (isNew ? "" : "/" + form.value.id),
      isNew ? "POST" : "PUT",
      form.value,
    );
    form.value = saved;
    Message.success("已保存；不会立即触发部署");
    if (isNew) {
      await router.replace("/services/" + saved.id);
      location.reload();
    }
  } catch (e) {
    Message.error(e.message);
  } finally {
    busy.value = false;
  }
}
async function openDeploy() {
  try {
    versions.value = await api(`services/${form.value.id}/versions`);
    selectedVersion.value = versions.value[0]?.version || "";
    deployVisible.value = true;
  } catch (e) {
    Message.error(e.message);
  }
}
async function deploy() {
  busy.value = true;
  try {
    await api(`services/${form.value.id}/deploy`, "POST", {
      version: selectedVersion.value,
    });
    deployVisible.value = false;
    router.push({ path: "/runs", query: { service_id: form.value.id } });
    Message.success("已进入部署队列");
  } catch (e) {
    Message.error(e.message);
  } finally {
    busy.value = false;
  }
}
async function action(name) {
  try {
    await api(`services/${form.value.id}/${name}`, "POST", {});
    await load();
    Message.success("操作完成");
  } catch (e) {
    Message.error(e.message);
  }
}
function remove() {
  Modal.warning({
    title: "删除服务及其日志？",
    content: "所有部署历史和日志将被清空，不删除业务容器。",
    hideCancel: false,
    onOk: async () => {
      try {
        await api("services/" + form.value.id, "DELETE");
        router.push("/projects");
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
    :title="isNew ? '添加服务' : form.name"
    description="每个版本自动只尝试一次；修改配置不会触发重复部署"
  >
    <a-button @click="router.push('/projects')">返回项目</a-button>
    <a-button
      v-if="!isNew && form.package_type === 'generic'"
      type="primary"
      @click="openDeploy"
      >部署指定版本</a-button
    >
  </PageHeader>
  <a-alert v-if="error" type="error" class="mb">{{ error }}</a-alert>
  <a-alert v-if="form.needs_attention" type="warning" class="mb"
    >资源状态需要核对，请核对实际资源后解除阻断。<template #action
      ><a-button size="small" @click="action('acknowledge')"
        >已核对，解除阻断</a-button
      ></template
    ></a-alert
  >
  <a-tabs
    v-model:active-key="tab"
    @change="(v) => router.replace({ query: { ...route.query, tab: v } })"
  >
    <a-tab-pane key="config" title="配置">
      <a-form layout="vertical" @submit-success="save">
        <a-card title="服务与制品" class="section"
          ><div class="form-grid">
            <a-form-item label="所属项目" required
              ><a-select v-model="form.project_id"
                ><a-option v-for="p in projects" :key="p.id" :value="p.id">{{
                  p.name
                }}</a-option></a-select
              ></a-form-item
            >
            <a-form-item label="服务名称" required
              ><a-input v-model="form.name" placeholder="api-prod"
            /></a-form-item>
            <a-form-item label="环境标签"
              ><a-input
                v-model="form.environment"
                placeholder="生产 / 测试（仅用于归组展示）"
            /></a-form-item>
            <a-form-item label="Gitea 连接" required
              ><a-select v-model="form.connection_id" @change="loadOwners"
                ><a-option v-for="c in connections" :key="c.id" :value="c.id">{{
                  c.name
                }}</a-option></a-select
              ></a-form-item
            >
            <a-form-item label="包所属用户 / 组织" required
              ><a-select
                v-model="form.owner"
                allow-create
                allow-search
                @change="loadPackages()"
                @popup-visible-change="(visible) => visible && loadOwners()"
              >
                <a-option v-for="owner in owners" :key="owner" :value="owner">{{
                  owner
                }}</a-option>
              </a-select></a-form-item
            >
            <a-form-item label="制品类型"
              ><a-radio-group
                v-model="form.package_type"
                type="button"
                @change="loadPackages()"
                ><a-radio value="container">容器镜像</a-radio
                ><a-radio value="generic">前端归档包</a-radio></a-radio-group
              ></a-form-item
            >
            <a-form-item label="选择 Package" required
              ><a-input-group
                ><a-select
                  v-model="form.package"
                  allow-create
                  allow-search
                  placeholder="从已连接实例选择包"
                  style="width: 100%"
                  ><a-option
                    v-for="name in [...new Set(packages.map((p) => p.name))]"
                    :key="name"
                    >{{ name }}</a-option
                  ></a-select
                ><a-button @click="loadPackages()"
                  >获取</a-button
                ></a-input-group
              ></a-form-item
            >
            <a-form-item label="搜索 Package">
              <a-input-search
                v-model="packageQuery"
                placeholder="按包名搜索"
                @search="loadPackages()"
              />
              <a-button v-if="hasMorePackages" @click="loadPackages(true)"
                >加载更多</a-button
              >
            </a-form-item>
            <a-form-item label="自动版本选择"
              ><a-select v-model="form.version_rule"
                ><a-option value="newest">按创建时间最新版本</a-option
                ><a-option value="fixed">固定版本 / 标签</a-option></a-select
              ></a-form-item
            >
            <a-form-item
              v-if="form.version_rule === 'fixed'"
              label="固定版本 / 标签"
              ><a-input v-model="form.version"
            /></a-form-item>
            <a-form-item
              v-if="form.package_type === 'generic'"
              label="归档文件名"
              required
              ><a-input-group>
                <a-select
                  v-model="form.file"
                  allow-create
                  allow-search
                  placeholder="选择归档文件"
                  style="width: 100%"
                >
                  <a-option
                    v-for="file in files"
                    :key="file.name"
                    :value="file.name"
                    >{{ file.name }}</a-option
                  >
                </a-select>
                <a-button @click="loadPackageFiles">获取文件</a-button>
              </a-input-group>
              <template #extra
                >按{{
                  fileVersion || "最新或固定"
                }}版本读取文件列表，发布时沿用所选文件名。</template
              >
            </a-form-item>
          </div></a-card
        >
        <a-alert v-if="form.package_type === 'container'" class="section"
          >容器包仅保留制品目录查看，当前版本不提供容器部署。</a-alert
        >
        <a-card
          v-if="form.package_type === 'generic'"
          title="前端静态发布"
          class="section"
          ><div class="form-grid">
            <a-form-item label="部署目标绝对路径" required
              ><a-input
                v-model="form.target"
                placeholder="/data/nginx/web/app" /></a-form-item
            ><a-form-item
              label="验证文件（可选）"
              extra="相对部署目录，例如 index.html；不存在时恢复旧目录"
            >
              <a-input
                v-model="form.static_health_file"
                placeholder="index.html"
              />
            </a-form-item>
            <a-form-item
              label="HTTP 验证（可选）"
              extra="reload 后请求，需返回 2xx；失败时恢复旧目录"
            >
              <a-input
                v-model="form.static_health_url"
                placeholder="http://127.0.0.1/"
              />
            </a-form-item>
            <a-alert
              >发布后自动执行系统设置中的 Nginx
              reload。失败恢复旧文件，不要求宿主安装 Nginx。</a-alert
            >
          </div></a-card
        >
        <a-card title="环境变量" class="section"
          ><a-space direction="vertical" fill
            ><div
              v-for="(variable, i) in form.variables"
              :key="i"
              class="toolbar"
            >
              <a-input
                v-model="variable.name"
                placeholder="NAME"
              /><a-input-password
                v-if="variable.secret"
                v-model="variable.value"
                :placeholder="variable.has_value ? '已设置，留空保留' : '值'"
              /><a-input
                v-else
                v-model="variable.value"
                placeholder="值"
              /><a-checkbox v-model="variable.secret">密钥</a-checkbox
              ><a-button status="danger" @click="form.variables.splice(i, 1)"
                >删除</a-button
              >
            </div>
            <a-button
              @click="
                form.variables.push({ name: '', value: '', secret: false })
              "
              >添加变量</a-button
            ></a-space
          ></a-card
        >
        <a-card
          v-if="form.package_type === 'generic'"
          title="自动部署"
          class="section"
          ><div class="form-grid">
            <a-form-item label="定时拉取部署"
              ><a-switch v-model="form.automatic" /><span
                class="muted"
                style="margin-left: 12px"
                >关闭后仍可手动选版部署</span
              ></a-form-item
            >
            <a-form-item label="检查间隔（秒）"
              ><a-input-number v-model="form.interval" :min="1" :max="86400"
            /></a-form-item>
          </div>
          <a-alert type="info"
            >自动部署按版本号 / 标签只尝试一次，失败不会循环。同标签更新 digest
            不触发；网络不可达时静默重试。</a-alert
          >
          <p v-if="form.check_error" class="muted mt">
            最近检查：{{ form.check_error }}
          </p></a-card
        >
        <a-space
          ><a-button type="primary" html-type="submit" :loading="busy"
            >保存配置</a-button
          ><a-button v-if="!isNew" status="danger" @click="remove"
            >删除服务</a-button
          ></a-space
        >
      </a-form>
    </a-tab-pane>
    <a-tab-pane v-if="!isNew" key="logs" title="执行日志"
      ><LogPanel :owner="form.id"
    /></a-tab-pane>
    <a-tab-pane v-if="!isNew" key="history" title="版本与历史"
      ><a-descriptions
        :data="[
          { label: '当前版本', value: form.current?.version || '未部署' },
          { label: '镜像/文件摘要', value: form.current?.digest || '—' },
        ]"
        :column="1"
      /><a-button
        class="mt"
        @click="router.push({ path: '/runs', query: { service_id: form.id } })"
        >查看部署历史</a-button
      ></a-tab-pane
    >
  </a-tabs>
  <a-modal
    v-model:visible="deployVisible"
    title="指定版本部署一次"
    :footer="false"
    ><a-alert v-if="form.automatic" type="warning" class="mb"
      >自动部署仍开启，下次检查可能重新部署自动规则指向的版本。需要停留旧版请先关闭自动部署。</a-alert
    ><a-select
      v-model="selectedVersion"
      allow-search
      placeholder="选择 Gitea Package 版本"
      ><a-option v-for="v in versions" :key="v.version" :value="v.version">{{
        v.version
      }}</a-option></a-select
    ><a-button
      class="mt"
      type="primary"
      :loading="busy"
      :disabled="!selectedVersion"
      @click="deploy"
      >确认部署一次</a-button
    ></a-modal
  >
</template>
