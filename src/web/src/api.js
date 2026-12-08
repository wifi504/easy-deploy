import { reactive } from "vue";
export const state = reactive({
  user: null,
  csrf: "",
  initialized: false,
  ready: false,
  connected: false,
  cursor: 0,
});
export async function api(path, method = "GET", data) {
  const r = await fetch("/api/v1/" + path, {
    method,
    credentials: "same-origin",
    headers: {
      "Content-Type": "application/json",
      ...(state.csrf ? { "X-CSRF-Token": state.csrf } : {}),
    },
    ...(data === undefined ? {} : { body: JSON.stringify(data) }),
  });
  const b = await r.json();
  if (!r.ok) {
    if (r.status === 401) {
      state.user = null;
    }
    throw new Error(b.error || "请求失败");
  }
  return b;
}
export async function session() {
  const s = await api("auth/status");
  state.initialized = s.initialized;
  try {
    const me = await api("auth/me");
    state.user = me.user;
    state.csrf = me.csrf;
  } catch {}
  state.ready = true;
}
export function connectEvents(onEvent) {
  const es = new EventSource("/api/v1/events?after=" + state.cursor);
  es.onopen = () => (state.connected = true);
  es.onerror = () => (state.connected = false);
  es.onmessage = (e) => {
    const event = JSON.parse(e.data);
    state.cursor =
      event.type === "reset" ? event.id : Math.max(state.cursor, event.id);
    onEvent(event);
  };
  return () => {
    es.close();
    state.connected = false;
  };
}
