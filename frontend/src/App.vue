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
import SettingsView from "./views/SettingsView.vue";
import Icon from "./components/Icon.vue";
import ToastHost from "./components/ToastHost.vue";
import ConfirmHost from "./components/ConfirmHost.vue";
import ActivityDock from "./components/ActivityDock.vue";
import { initProgressEvents } from "./lib/progress";
import { canNavigate } from "./lib/guards";
import {
  availableJavaUpdates,
  checkJavaUpdates,
  startJavaUpdateChecks,
  stopJavaUpdateChecks,
} from "./lib/javaUpdates";
import { loadSettings, useSettings } from "./lib/settings";
import {
  applyAppUpdate,
  appUpdateBannerVisible,
  checkAppUpdates,
  dismissAppUpdate,
  openReleasePage,
  useAppUpdates,
} from "./lib/appUpdates";

type Tab = "dashboard" | "instances" | "modpacks" | "java" | "settings";

// Stamped at release time (VITE_ANVIL_VERSION); dev builds show the fallback.
const appVersion = import.meta.env.VITE_ANVIL_VERSION || "v0.1.0-dev";

const store = useInstanceStore();
const settings = useSettings();
const appUpdates = useAppUpdates();
const tab = ref<Tab>("dashboard");
const createRequested = ref(false);

const tabs: { id: Tab; label: string; icon: string }[] = [
  { id: "dashboard", label: "Dashboard", icon: "dashboard" },
  { id: "instances", label: "Instances", icon: "server" },
  { id: "modpacks", label: "Modpacks", icon: "package" },
  { id: "java", label: "Java", icon: "coffee" },
  { id: "settings", label: "Settings", icon: "settings" },
];

const titles: Record<Tab, { title: string; sub: string }> = {
  dashboard: { title: "Dashboard", sub: "Everything running on this machine at a glance." },
  instances: { title: "Instances", sub: "Create, run and manage your Minecraft servers." },
  modpacks: { title: "Modpacks", sub: "Search, install and keep modpacks in sync." },
  java: { title: "Java", sub: "The Temurin runtimes Anvil uses to run servers." },
  settings: { title: "Settings", sub: "Defaults, API keys and update checks." },
};

const current = computed(() => titles[tab.value]);
const javaUpdateCount = computed(() => availableJavaUpdates().length);

async function goTab(id: Tab) {
  if (id === tab.value) return;
  if (!(await canNavigate())) return;
  tab.value = id;
}

/** Switch to Instances and optionally open the create dialog there. */
async function gotoInstances(create = false) {
  if (tab.value !== "instances" && !(await canNavigate())) return;
  createRequested.value = create;
  tab.value = "instances";
}

async function openInstance(id: string) {
  if (!(await canNavigate())) return;
  store.selectedId = id;
  tab.value = "instances";
}

let onFocus: (() => void) | null = null;

onMounted(async () => {
  initProgressEvents();
  await loadSettings();
  if (settings.values.CheckJavaUpdates) startJavaUpdateChecks();
  if (settings.values.CheckAppUpdates) void checkAppUpdates();
  await refreshInstances();
  startPolling();
  onFocus = () => {
    refreshInstances(false);
    void checkJavaUpdates();
  };
  window.addEventListener("focus", onFocus);
});

onUnmounted(() => {
  stopPolling();
  stopJavaUpdateChecks();
  if (onFocus) window.removeEventListener("focus", onFocus);
});
</script>

<template>
  <div class="shell">
    <aside class="sidebar">
      <div class="brand">
        <div class="logo" aria-hidden="true">
          <svg class="logo-mark" viewBox="89 150 292 218">
            <defs>
              <linearGradient id="brand-anvil-g" x1="256" y1="150" x2="256" y2="368" gradientUnits="userSpaceOnUse">
                <stop offset="0" stop-color="#f7ca76" />
                <stop offset=".42" stop-color="#edab45" />
                <stop offset=".78" stop-color="#d98d2e" />
                <stop offset="1" stop-color="#c07420" />
              </linearGradient>
            </defs>
            <path
              d="M93.21 174.85 C94.32 173.28 96.54 171.73 99.64 170.35 C124.96 159.1 155.48 150 186 150 L358 150 C372 150 380 158 380 172 L380 190 C380 204 372 210 358 210 L330 210 C318.91 210 311.24 220.25 310.14 236 C309.91 239.3 309.61 241.94 309.25 243.93 C306.12 261.29 305.19 278.65 305.83 296 C305.94 298.98 306.49 301.6 307.47 303.72 C313.91 317.72 328.05 325.02 340.33 330.41 C343.72 331.9 346.11 333.09 347.48 333.97 C354.94 338.77 358 345 358 352 L358 354 C358 362 350 368 340 368 L172 368 C162 368 154 362 154 354 L154 352 C154 345 157.06 338.77 164.52 333.97 C165.89 333.09 168.28 331.9 171.67 330.41 C183.95 325.02 198.09 317.72 204.53 303.72 C205.51 301.6 206.06 298.98 206.17 296 C206.81 278.65 205.88 261.29 202.75 243.93 C202.4 242 202.1 239.36 201.86 236 C200.8 221.43 193.68 211.57 177.99 210.17 C175.34 209.93 172.67 209.92 170.01 209.68 C145.41 207.54 126.78 202.21 103.82 195.17 C100.31 194.1 97.83 193.05 96.51 192.07 C90.76 187.8 89.4 180.25 93.21 174.85 Z"
              fill="url(#brand-anvil-g)"
            />
          </svg>
        </div>
        <div class="brand-text">
          <div class="brand-name">Anvil</div>
          <div class="brand-sub">Server manager</div>
        </div>
      </div>

      <nav class="nav" aria-label="Main">
        <button
          v-for="t in tabs"
          :key="t.id"
          :class="{ active: tab === t.id }"
          :aria-current="tab === t.id ? 'page' : undefined"
          @click="goTab(t.id)"
        >
          <Icon :name="t.icon" :size="16" />
          <span>{{ t.label }}</span>
          <span v-if="t.id === 'instances' && store.instances.length" class="nav-count">
            {{ store.instances.length }}
          </span>
          <span
            v-if="t.id === 'java' && javaUpdateCount"
            class="nav-count update"
            :title="`${javaUpdateCount} Java update${javaUpdateCount === 1 ? '' : 's'} available`"
          >
            {{ javaUpdateCount }}
          </span>
          <span
            v-if="t.id === 'settings' && appUpdates.status?.Available"
            class="nav-count update"
            :title="`Anvil ${appUpdates.status.LatestVersion} is available`"
          >
            !
          </span>
        </button>
      </nav>

      <div class="side-foot">
        <div class="side-card">
          <div class="side-line">
            <span class="dot" :class="runningCount ? 'on' : 'off'" />
            {{ runningCount }} running
          </div>
          <div class="side-line muted">
            {{ store.instances.length }} instance{{ store.instances.length === 1 ? "" : "s" }} total
          </div>
        </div>
        <div class="version">Anvil {{ appVersion }}</div>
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
          <button
            v-if="tab === 'dashboard' || tab === 'instances'"
            class="btn ghost sm"
            :disabled="store.loading"
            @click="refreshInstances()"
          >
            <span v-if="store.loading" class="spinner" />
            <Icon v-else name="refresh" :size="13" />
            Refresh
          </button>
        </div>
      </header>

      <div v-if="appUpdateBannerVisible()" class="update-banner" role="status">
        <Icon name="download" :size="14" />
        <span>
          Anvil <strong>{{ appUpdates.status?.LatestVersion }}</strong> is available on the
          {{ appUpdates.status?.Channel }} channel.
        </span>
        <button
          v-if="appUpdates.status?.SelfInstall"
          class="btn sm primary"
          :disabled="appUpdates.applying"
          @click="applyAppUpdate"
        >
          <span v-if="appUpdates.applying" class="spinner" />
          Install update
        </button>
        <button v-else class="btn sm" @click="openReleasePage">View release</button>
        <button class="btn sm ghost" @click="dismissAppUpdate">Dismiss</button>
      </div>

      <div class="view-scroll">
        <DashboardView
          v-if="tab === 'dashboard'"
          @open-instance="openInstance"
          @goto-instances="gotoInstances(true)"
        />
        <InstancesView
          v-else-if="tab === 'instances'"
          :create-requested="createRequested"
          @create-consumed="createRequested = false"
        />
        <ModpacksView v-else-if="tab === 'modpacks'" @open-instance="openInstance" />
        <JavaView v-else-if="tab === 'java'" />
        <SettingsView v-else />
      </div>
    </main>

    <ActivityDock />
    <ToastHost />
    <ConfirmHost />
  </div>
</template>

<style scoped>
.shell {
  display: grid;
  grid-template-columns: 224px minmax(0, 1fr);
  /* An explicit row keeps the layout bounded: without it the row grows with
     the content and inner panes never become scrollable. */
  grid-template-rows: minmax(0, 1fr);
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
  background: linear-gradient(180deg, #1a2130 0%, #0a0c11 100%);
  border: 1px solid rgba(244, 180, 85, 0.22);
  box-shadow:
    0 4px 14px rgba(232, 163, 61, 0.25),
    inset 0 1px 0 rgba(255, 255, 255, 0.06);
}
.logo-mark {
  width: 25px;
  height: auto;
  filter: drop-shadow(0 0 5px rgba(244, 180, 85, 0.45));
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
.nav-count.update {
  background: rgba(232, 163, 61, 0.16);
  border: 1px solid rgba(232, 163, 61, 0.4);
  color: var(--primary);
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
.update-banner {
  display: flex;
  align-items: center;
  gap: 0.6rem;
  flex-wrap: wrap;
  margin: 0 1.5rem 0.8rem;
  padding: 0.55rem 0.8rem;
  border-radius: 8px;
  border: 1px solid rgba(232, 163, 61, 0.4);
  background: rgba(232, 163, 61, 0.1);
  color: var(--text);
  font-size: 0.82rem;
}
.update-banner .btn {
  margin-left: auto;
}
.update-banner .btn + .btn {
  margin-left: 0;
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
