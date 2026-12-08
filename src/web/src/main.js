import { createApp } from "vue";
import ArcoVue from "@arco-design/web-vue";
import ArcoIcon from "@arco-design/web-vue/es/icon";
import "@arco-design/web-vue/dist/arco.css";
import { createRouter, createWebHistory } from "vue-router";
import App from "./App.vue";
import "./style.css";
const router = createRouter({
  history: createWebHistory(),
  routes: [
    {
      path: "/",
      component: () => import("./pages/Overview.vue"),
      meta: { title: "概览" },
    },
    {
      path: "/projects",
      component: () => import("./pages/Projects.vue"),
      meta: { title: "项目管理" },
    },
    {
      path: "/services/:id",
      component: () => import("./pages/Service.vue"),
      meta: { title: "服务配置" },
    },
    {
      path: "/runs",
      component: () => import("./pages/Runs.vue"),
      meta: { title: "运行记录" },
    },
    {
      path: "/docker",
      component: () => import("./pages/Docker.vue"),
      meta: { title: "容器管理" },
    },
    {
      path: "/connections",
      component: () => import("./pages/Connections.vue"),
      meta: { title: "连接与工作流" },
    },
    {
      path: "/settings",
      component: () => import("./pages/Settings.vue"),
      meta: { title: "系统设置" },
    },
    { path: "/:pathMatch(.*)*", redirect: "/" },
  ],
});
createApp(App).use(router).use(ArcoVue).use(ArcoIcon).mount("#app");
