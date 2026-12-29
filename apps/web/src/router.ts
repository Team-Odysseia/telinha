import { createRouter, createWebHistory, type RouterHistory } from "vue-router";

export function createAppRouter(history: RouterHistory = createWebHistory()) {
  return createRouter({
    history,
    routes: [
      { path: "/", name: "home", component: () => import("./views/HomeView.vue") },
      { path: "/l/:code", name: "lobby", component: () => import("./views/LobbyView.vue"), props: true },
      { path: "/baixar", name: "download", component: () => import("./views/DownloadView.vue") },
      { path: "/admin", name: "admin", component: () => import("./views/AdminView.vue") },
      { path: "/:pathMatch(.*)*", redirect: "/" },
    ],
  });
}
