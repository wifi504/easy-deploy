<script setup>
import { ref, onMounted, onUnmounted, provide } from "vue";
import { useRoute, useRouter } from "vue-router";
import { Message } from "@arco-design/web-vue";
import { api, state, session, connectEvents } from "./api";
const route = useRoute(),
  router = useRouter(),
  password = ref(""),
  token = ref(""),
  serverName = ref(""),
  server = ref("Easy Deploy"),
  busy = ref(false),
  error = ref(""),
  theme = ref(localStorage.getItem("easy_deploy_theme") || "system");
const listeners = new Set();
provide("events", (fn) => {
  listeners.add(fn);
  return () => listeners.delete(fn);
});
let closeEvents;
function applyTheme() {
  const dark =
    theme.value === "dark" ||
    (theme.value === "system" &&
      matchMedia("(prefers-color-scheme: dark)").matches);
  document.body.toggleAttribute("data-dark", dark);
  if (dark) document.body.setAttribute("arco-theme", "dark");
  else document.body.removeAttribute("arco-theme");
  localStorage.setItem("easy_deploy_theme", theme.value);
}
async function logged() {
  const s = await api("settings");
  server.value = s.server_name;
  closeEvents?.();
  closeEvents = connectEvents((e) => {
    for (const fn of listeners) fn(e);
    if (e.type === "settings")
      api("settings").then((s) => (server.value = s.server_name));
  });
}
async function login() {
  busy.value = true;
  error.value = "";
  try {
    const data = await api(
      state.initialized ? "auth/login" : "auth/setup",
      "POST",
      state.initialized
        ? { password: password.value }
        : {
            password: password.value,
            server_name: serverName.value,
            token: token.value,
          },
    );
    state.user = data.user;
    state.csrf = data.csrf;
    state.initialized = true;
    password.value = "";
    await logged();
  } catch (e) {
    error.value = e.message;
  } finally {
    busy.value = false;
  }
}
async function logout() {
  await api("auth/logout", "POST", {});
  closeEvents?.();
  state.user = null;
  router.push("/");
}
onMounted(async () => {
  applyTheme();
  await session();
  if (state.user) await logged();
});
onUnmounted(() => closeEvents?.());
const nav = [
  ["/", "概览", "icon-dashboard"],
  ["/projects", "项目管理", "icon-apps"],
  ["/runs", "运行记录", "icon-history"],
  ["/docker", "容器管理", "icon-layers"],
  ["/connections", "连接与工作流", "icon-link"],
  ["/settings", "系统设置", "icon-settings"],
];
</script>
<template>
  <a-config-provider
    ><div class="app-shell">
      <header class="app-header">
        <router-link to="/" class="brand"
          ><span class="brand-icon"><icon-cloud /></span
          ><span>Easy Deploy</span></router-link
        ><a-tag v-if="state.user" bordered>{{ server }}</a-tag>
        <div class="header-actions">
          <a-space
            ><a-select
              v-model="theme"
              size="small"
              style="width: 110px"
              @change="applyTheme"
              ><a-option value="system">跟随系统</a-option
              ><a-option value="light">浅色</a-option
              ><a-option value="dark">深色</a-option></a-select
            ><a-tag
              v-if="state.user"
              :color="state.connected ? 'green' : 'gray'"
              >{{ state.connected ? "实时连接" : "重连中" }}</a-tag
            ><a-button v-if="state.user" type="text" @click="logout"
              >退出</a-button
            ></a-space
          >
        </div>
      </header>
      <div v-if="!state.ready" class="loading"><a-spin /></div>
      <main v-else-if="!state.user" class="login-page">
        <a-card class="login-card"
          ><div class="login-heading">
            <span class="login-mark"><icon-cloud /></span>
            <h1>{{ state.initialized ? "欢迎回来" : "初始化 Easy Deploy" }}</h1>
            <p class="muted">
              {{
                state.initialized
                  ? "登录以管理本机服务与部署"
                  : "设置服务器名称和管理员密码，无需配置文件"
              }}
            </p>
          </div>
          <a-form layout="vertical" @submit-success="login"
            ><a-form-item v-if="!state.initialized" label="服务器名称"
              ><a-input
                v-model="serverName"
                placeholder="例如：生产-上海-01" /></a-form-item
            ><a-form-item v-if="!state.initialized" label="一次性初始化令牌"
              ><a-input-password
                v-model="token"
                placeholder="从启动终端复制令牌" /></a-form-item
            ><a-form-item label="管理员密码"
              ><a-input-password
                v-model="password"
                :placeholder="state.initialized ? '请输入密码' : '至少 10 字节'"
                @press-enter="login" /></a-form-item
            ><a-alert v-if="error" type="error" class="mb">{{ error }}</a-alert
            ><a-button type="primary" long :loading="busy" html-type="submit">{{
              state.initialized ? "登录" : "创建并进入"
            }}</a-button></a-form
          ></a-card
        >
      </main>
      <a-layout v-else class="admin-layout"
        ><a-layout-sider
          :width="200"
          breakpoint="lg"
          collapsible
          class="admin-sider"
          ><a-menu
            :selected-keys="[
              route.path.startsWith('/services') ? '/projects' : route.path,
            ]"
            @menu-item-click="(key) => router.push(key)"
            ><a-menu-item v-for="[path, label, icon] in nav" :key="path"
              ><template #icon><component :is="icon" /></template
              >{{ label }}</a-menu-item
            ></a-menu
          >
          <div class="sider-footer">单机部署 · v0.1</div></a-layout-sider
        ><a-layout-content class="admin-main"><router-view /></a-layout-content
      ></a-layout></div
  ></a-config-provider>
</template>
