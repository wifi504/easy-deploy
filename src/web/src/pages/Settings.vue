<script setup>
import { ref, onMounted } from "vue";
import { Message, Modal } from "@arco-design/web-vue";
import { api } from "../api";
import PageHeader from "../components/PageHeader.vue";
import LogPanel from "../components/LogPanel.vue";
const settings = ref(null),
  runtime = ref(null),
  command = ref(""),
  result = ref(""),
  busy = ref(false),
  docker = ref(null),
  insecure = ref(""),
  mirrors = ref(""),
  dockerError = ref("");
async function load() {
  try {
    settings.value = await api("settings");
    runtime.value = await api("system/status");
    command.value = JSON.stringify(settings.value.nginx_reload || [], null, 2);
  } catch (e) {
    Message.error(e.message);
  }
}
async function save() {
  busy.value = true;
  try {
    settings.value.nginx_reload = JSON.parse(command.value || "[]");
    if (
      !Array.isArray(settings.value.nginx_reload) ||
      !settings.value.nginx_reload.every((s) => typeof s === "string")
    )
      throw new Error("命令必须是 JSON 字符串数组");
    settings.value = await api("settings", "PUT", settings.value);
    Message.success("已保存，端口重启后生效");
  } catch (e) {
    Message.error(e.message);
  } finally {
    busy.value = false;
  }
}
async function test() {
  try {
    const data = await api("settings/nginx-test", "POST", {
      command: JSON.parse(command.value),
    });
    result.value = `${data.ok ? "成功" : "失败"} · 退出码 ${data.result.exit_code}\n${data.result.output}`;
  } catch (e) {
    result.value = e.message;
  }
}
async function loadDocker() {
  try {
    docker.value = await api("docker/settings");
    insecure.value = (docker.value.insecure_registries || []).join("\n");
    mirrors.value = (docker.value.registry_mirrors || []).join("\n");
    dockerError.value = "";
  } catch (e) {
    dockerError.value = e.message;
  }
}
function applyDocker() {
  Modal.warning({
    title: "应用配置并重启 Docker？",
    content: "可能影响本机所有容器及业务入口。请确认当前没有部署任务。",
    hideCancel: false,
    onOk: async () => {
      try {
        const data = await api("docker/settings", "POST", {
          insecure_registries: insecure.value
            .split("\n")
            .map((s) => s.trim())
            .filter(Boolean),
          registry_mirrors: mirrors.value
            .split("\n")
            .map((s) => s.trim())
            .filter(Boolean),
          original_hash: docker.value.original_hash,
          apply: true,
        });
        Message.success("Docker 配置已应用");
        await loadDocker();
      } catch (e) {
        Message.error(e.message);
      }
    },
  });
}
async function backup() {
  try {
    const r = await api("system/backup", "POST", {});
    Message.success("备份完成：" + r.file);
    const download = document.createElement("a");
    download.href =
      "/api/v1/system/backup-download?file=" + encodeURIComponent(r.file);
    download.download = r.file;
    download.click();
  } catch (e) {
    Message.error(e.message);
  }
}
function resetIdentity() {
  Modal.warning({
    title: "将克隆数据初始化为新实例？",
    content:
      "仅用于数据复制到另一台机器：生成新实例 ID，关闭所有自动部署和工作流订阅，取消旧队列，清空工作流观察及自动尝试记录。保留历史记录，不接管旧容器。",
    hideCancel: false,
    onOk: async () => {
      try {
        settings.value = await api("system/reset-identity", "POST", {
          confirmed: true,
        });
        Message.success("已生成新实例身份，请核对服务器名称和各服务配置");
      } catch (error) {
        Message.error(error.message);
      }
    },
  });
}
async function setMaintenance(enabled) {
  try {
    await api("system/maintenance", "POST", { enabled });
    runtime.value = await api("system/status");
  } catch (error) {
    Message.error(error.message);
  }
}
onMounted(load);
</script>
<template>
  <PageHeader title="系统设置" description="当前实例的配置、维护与执行日志" />
  <a-descriptions
    v-if="runtime"
    class="mb"
    :column="2"
    :data="[
      { label: '程序版本', value: runtime.version },
      { label: '当前访问地址', value: runtime.address },
      { label: '待清理目录', value: runtime.pending_cleanup },
    ]"
  />
  <a-tabs
    default-active-key="general"
    @change="
      (key) => {
        if (key === 'docker') loadDocker();
      }
    "
  >
    <a-tab-pane key="general" title="实例与部署"
      ><a-form v-if="settings" layout="vertical" @submit-success="save"
        ><a-card class="section" title="实例设置"
          ><div class="form-grid">
            <a-form-item label="服务器名称"
              ><a-input v-model="settings.server_name" /></a-form-item
            ><a-form-item label="实例 ID"
              ><a-input
                :model-value="settings.instance_id"
                readonly /></a-form-item
            ><a-form-item label="管理监听地址"
              ><a-input v-model="settings.host" /></a-form-item
            ><a-form-item label="管理端口" extra="占用时向后递增；重启后生效"
              ><a-input-number
                v-model="settings.port"
                :min="1"
                :max="65535" /></a-form-item
            ><a-form-item
              label="部署并发数"
              extra="所有项目服务共用，降低后不打断已有部署"
              ><a-input-number
                v-model="settings.concurrency"
                :min="1"
                :max="64" /></a-form-item
            ><a-form-item label="系统日志保留天数"
              ><a-input-number v-model="settings.retention_days" :min="1"
            /></a-form-item></div
        ></a-card>
        <a-card class="section" title="统一 Nginx reload 命令"
          ><p class="muted mb">
            输入可执行程序及参数的 JSON
            数组。所有前端服务复用。本机示例：["nginx", "-s",
            "reload"]；容器示例：["docker", "exec", "nginx", "nginx", "-s",
            "reload"]
          </p>
          <a-textarea
            v-model="command"
            :auto-size="{ minRows: 3, maxRows: 8 }"
          /><a-button class="mt" @click="test"
            >测试执行（会真实 reload）</a-button
          >
          <pre v-if="result" class="log-console mt">{{ result }}</pre></a-card
        ><a-button type="primary" html-type="submit" :loading="busy"
          >保存设置</a-button
        ></a-form
      ></a-tab-pane
    >
    <a-tab-pane key="docker" title="Docker 设置"
      ><a-alert v-if="dockerError" type="warning">{{ dockerError }}</a-alert
      ><a-card v-if="docker" title="镜像仓库与加速"
        ><div class="form-grid">
          <a-form-item
            label="insecure-registries（每行一项）"
            extra="允许 HTTP 或不受信任证书；不加协议头"
            ><a-textarea
              v-model="insecure"
              placeholder="127.0.0.1:3000"
              :auto-size="{ minRows: 5 }" /></a-form-item
          ><a-form-item label="registry-mirrors（每行一项）"
            ><a-textarea
              v-model="mirrors"
              placeholder="https://mirror.example.com"
              :auto-size="{ minRows: 5 }"
          /></a-form-item>
        </div>
        <a-button type="primary" status="warning" @click="applyDocker"
          >应用并重启 Docker</a-button
        ></a-card
      ></a-tab-pane
    >
    <a-tab-pane key="maintenance" title="备份与更新"
      ><a-card title="本机维护"
        ><a-space direction="vertical"
          ><a-button @click="backup">下载一致性备份包</a-button>
          <a-button
            v-if="runtime"
            @click="setMaintenance(!runtime.maintenance)"
            >{{
              runtime.maintenance
                ? "退出部署维护模式"
                : "暂停新部署，进入维护模式"
            }}</a-button
          >
          <a-button status="warning" @click="resetIdentity"
            >为克隆数据生成新实例身份</a-button
          >
          <a-alert type="warning"
            >备份包含凭据解密密钥，请妥善保管。恢复前停止管理服务，数据库和密钥必须成对恢复；业务容器、卷及静态文件需要单独备份。</a-alert
          >
          <p class="muted">
            备份包同时保存在本机 backups 目录。恢复流程见项目文档；不要把旧
            WAL/SHM 文件与恢复后的数据库混用。
          </p>
          <p>
            程序更新：<a-typography-text code
              >sudo easy-deploy update</a-typography-text
            >
          </p>
          <p class="muted">
            先完成当前部署再更新，管理页面短暂重连，业务容器不受程序管理。
          </p></a-space
        ></a-card
      ></a-tab-pane
    >
    <a-tab-pane key="logs" title="系统日志"
      ><LogPanel owner="system"
    /></a-tab-pane>
  </a-tabs>
</template>
