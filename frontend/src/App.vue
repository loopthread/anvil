<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from "vue";
import {
  refreshInstances,
  runningCount,
  startPolling,
  stopPolling,
  useInstanceStore,
} from "./lib/store";
import DashboardView from "./views/DashboardView.vue";
import InstancesView from "./views/InstancesView.vue";
import ModpacksView from "./views/ModpacksView.vue";
import JavaView from "./views/JavaView.vue";
import Icon from "./components/Icon.vue";
import ToastHost from "./components/ToastHost.vue";
import ConfirmHost from "./components/ConfirmHost.vue";

type Tab = "dashboard" | "instances" | "modpacks" | "java";

const store = useInstanceStore();
const tab = ref<Tab>("dashboard");

const tabs: { id: Tab; label: string; icon: string }[] = [
  { id: "dashboard", label: "Dashboard", icon: "dashboard" },
  { id: "instances", label: "Instances", icon: "server" },
  { id: "modpacks", label: "Modpacks", icon: "package" },
  { id: "java", label: "Java", icon: "coffee" },
];

const titles: Record<Tab, { title: string; sub: string }> = {
  dashboard: { title: "Dashboard", sub: "Everything running on this machine at a glance." },
  instances: { title: "Instances", sub: "Create, run and manage your Minecraft servers." },
  modpacks: { title: "Modpacks", sub: "Search, install and keep modpacks in sync." },
  java: { title: "Java", sub: "The Temurin runtimes Anvil uses to run servers." },
};

const current = computed(() => titles[tab.value]);

function openInstance(id: string) {
  store.selectedId = id;
  tab.value = "instances";
}

let onFocus: (() => void) | null = null;

onMounted(async () => {
  await refreshInstances();
  startPolling();
  onFocus = () => refreshInstances(false);
  window.addEventListener("focus", onFocus);
});

onUnmounted(() => {
  stopPolling();
  if (onFocus) window.removeEventListener("focus", onFocus);
});
</script>

<template>
  <div class="shell">
    <aside class="sidebar">
      <div class="brand">
        <div class="logo">A</div>
        <div class="brand-text">
          <div class="brand-name">Anvil</div>
          <div class="brand-sub">Server manager</div>
        </div>
      </div>

      <nav class="nav">
        <button
          v-for="t in tabs"
          :key="t.id"
          :class="{ active: tab === t.id }"
          @click="tab = t.id"
        >
          <Icon :name="t.icon" :size="16" />
          <span>{{ t.label }}</span>
          <span v-if="t.id === 'instances' && store.instances.length" class="nav-count">
            {{ store.instances.length }}
          </span>
        </button>
      </nav>

      <div class="side-foot">
        <div class="side-card">
          <div class="side-line">
            <span class="dot" :class="runningCount ? 'on' : 'off'" />
            {{ runningCount }} running
          </div>
          <div class="side-line muted">{{ store.instances.length }} instances total</div>
        </div>
        <div class="version">Anvil v0.1.0-dev</div>
      </div>
    </aside>

    <main class="main">
      <header class="topbar">
        <div class="top-title">
          <h1>{{ current.title }}</h1>
          <p class="muted small">{{ current.sub }}</p>
        </div>
        <div class="top-actions">
          <span v-if="store.error" class="top-error" :title="store.error">{{ store.error }}</span>
          <button class="btn ghost sm" :disabled="store.loading" @click="refreshInstances()">
            <span v-if="store.loading" class="spinner" />
            <Icon v-else name="refresh" :size="13" />
            Refresh
          </button>
        </div>
      </header>

      <div class="view-scroll">
        <DashboardView
          v-if="tab === 'dashboard'"
          @open-instance="openInstance"
          @goto-instances="tab = 'instances'"
        />
        <InstancesView v-else-if="tab === 'instances'" />
        <ModpacksView v-else-if="tab === 'modpacks'" />
        <JavaView v-else />
      </div>
    </main>

    <ToastHost />
    <ConfirmHost />
  </div>
</template>

<style scoped>
.shell {
  display: grid;
  grid-template-columns: 224px minmax(0, 1fr);
  height: 100%;
}
.sidebar {
  display: flex;
  flex-direction: column;
  gap: 1.4rem;
  padding: 1rem 0.8rem;
  background: linear-gradient(180deg, var(--panel) 0%, var(--bg-soft) 100%);
  border-right: 1px solid var(--border);
  min-height: 0;
}
.brand {
  display: flex;
  align-items: center;
  gap: 0.65rem;
  padding: 0.15rem 0.35rem;
}
.logo {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 36px;
  height: 36px;
  border-radius: 9px;
  background: linear-gradient(135deg, #f4b455 0%, #b9741f 100%);
  color: #1b1305;
  font-size: 1.15rem;
  font-weight: 800;
  letter-spacing: -0.03em;
  box-shadow: 0 4px 14px rgba(232, 163, 61, 0.25);
}
.brand-name {
  font-size: 1rem;
  font-weight: 700;
  letter-spacing: -0.01em;
}
.brand-sub {
  color: var(--muted);
  font-size: 0.7rem;
}
.nav {
  display: flex;
  flex-direction: column;
  gap: 0.15rem;
}
.nav button {
  display: flex;
  align-items: center;
  gap: 0.6rem;
  padding: 0.5rem 0.6rem;
  background: transparent;
  border: 1px solid transparent;
  border-radius: 8px;
  color: var(--text-dim);
  font-size: 0.84rem;
  text-align: left;
  cursor: pointer;
  transition: background 0.12s, color 0.12s, border-color 0.12s;
}
.nav button:hover {
  background: var(--panel-2);
  color: var(--text);
}
.nav button.active {
  background: var(--panel-2);
  border-color: var(--border);
  color: var(--primary);
}
.nav-count {
  margin-left: auto;
  padding: 0 0.4rem;
  border-radius: 999px;
  background: var(--panel-3);
  color: var(--muted);
  font-size: 0.68rem;
  font-variant-numeric: tabular-nums;
}
.side-foot {
  margin-top: auto;
  display: flex;
  flex-direction: column;
  gap: 0.6rem;
}
.side-card {
  display: flex;
  flex-direction: column;
  gap: 0.2rem;
  padding: 0.6rem 0.7rem;
  background: var(--panel-2);
  border: 1px solid var(--border);
  border-radius: 9px;
  font-size: 0.74rem;
}
.side-line {
  display: flex;
  align-items: center;
  gap: 0.4rem;
  color: var(--text-dim);
}
.dot.on {
  color: var(--success);
  background: var(--success);
  box-shadow: 0 0 6px rgba(61, 220, 151, 0.7);
}
.dot.off {
  color: var(--muted);
  background: var(--muted);
}
.version {
  padding-left: 0.2rem;
  color: var(--muted);
  font-size: 0.68rem;
}
.main {
  display: flex;
  flex-direction: column;
  min-width: 0;
  height: 100%;
  background:
    radial-gradient(1200px 500px at 80% -20%, rgba(232, 163, 61, 0.05), transparent 60%),
    var(--bg);
}
.topbar {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 1rem;
  padding: 1.1rem 1.5rem 0.8rem;
}
.top-title h1 {
  font-size: 1.35rem;
  font-weight: 700;
  letter-spacing: -0.02em;
}
.top-title p {
  margin-top: 0.1rem;
}
.top-actions {
  display: flex;
  align-items: center;
  gap: 0.6rem;
  min-width: 0;
}
.top-error {
  max-width: 380px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--danger);
  font-size: 0.75rem;
}
.view-scroll {
  flex: 1;
  min-height: 0;
  overflow: auto;
  padding: 0 1.5rem 1.5rem;
}
@media (max-width: 800px) {
  .shell {
    grid-template-columns: 1fr;
    grid-template-rows: auto minmax(0, 1fr);
  }
  .sidebar {
    flex-direction: row;
    align-items: center;
    gap: 0.8rem;
    padding: 0.5rem 0.8rem;
    border-right: none;
    border-bottom: 1px solid var(--border);
  }
  .nav {
    flex-direction: row;
    flex-wrap: wrap;
  }
  .side-foot {
    display: none;
  }
  .view-scroll {
    padding: 0 0.8rem 0.8rem;
  }
  .topbar {
    padding: 0.8rem;
  }
}
</style>
