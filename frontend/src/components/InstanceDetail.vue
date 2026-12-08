<script setup lang="ts">
import { computed, nextTick, ref } from "vue";
import { InstanceService, LoaderKind, errorMessage } from "../lib/api";
import type { Instance } from "../lib/api";
import { formatDuration } from "../lib/format";
import {
  INSTANCE_ACTION_LABEL,
  controlInstance,
  isRunning,
  refreshInstances,
  statsOf,
  statusOf,
  useInstanceStore,
} from "../lib/store";
import type { InstanceAction } from "../lib/store";
import { confirmAction } from "../lib/confirm";
import { canNavigate } from "../lib/guards";
import { toast } from "../lib/toast";
import StatusBadge from "./StatusBadge.vue";
import Icon from "./Icon.vue";
import ConsolePanel from "./ConsolePanel.vue";
import PlayersPanel from "./PlayersPanel.vue";
import RconPanel from "./RconPanel.vue";
import BackupsPanel from "./BackupsPanel.vue";
import PropertiesPanel from "./PropertiesPanel.vue";
import FilesPanel from "./FilesPanel.vue";
import ModsPanel from "./ModsPanel.vue";
import TaskProgress from "./TaskProgress.vue";

const props = defineProps<{ instance: Instance }>();
const store = useInstanceStore();

type Tab = "console" | "mods" | "players" | "rcon" | "backups" | "properties" | "files";
const tab = ref<Tab>("console");
const busy = ref("");

const running = computed(() => isRunning(props.instance.ID));
const status = computed(() => statusOf(props.instance.ID));
const stats = computed(() => statsOf(props.instance.ID));

const baseTabs: { id: Tab; label: string; icon: string }[] = [
  { id: "console", label: "Console", icon: "terminal" },
  { id: "players", label: "Players", icon: "users" },
  { id: "rcon", label: "RCON", icon: "key" },
  { id: "backups", label: "Backups", icon: "archive" },
  { id: "properties", label: "Properties", icon: "settings" },
  { id: "files", label: "Files", icon: "folder" },
];

// Mods only make sense for modded instances.
const tabs = computed(() => {
  const list = [...baseTabs];
  if (props.instance.Loader !== LoaderKind.LoaderVanilla) {
    list.splice(1, 0, { id: "mods", label: "Mods", icon: "package" });
  }
  return list;
});

async function act(kind: InstanceAction) {
  busy.value = kind;
  try {
    await controlInstance(props.instance.ID, kind);
    toast(INSTANCE_ACTION_LABEL[kind], "success");
  } catch (e) {
    toast(errorMessage(e), "error");
  } finally {
    busy.value = "";
  }
}

async function remove() {
  const r = await confirmAction({
    title: `Delete “${props.instance.Name}”?`,
    message: running.value
      ? "The server is running and will be stopped. This cannot be undone."
      : "This removes the instance from Anvil. This cannot be undone.",
    detail: props.instance.ID,
    confirmLabel: "Delete",
    danger: true,
    checkbox: { label: "Also delete the server files on disk", checked: false },
  });
  if (!r.ok) return;
  busy.value = "delete";
  try {
    await InstanceService.DeleteInstance(props.instance.ID, r.checked);
    store.selectedId = "";
    toast("Instance deleted", "success");
    await refreshInstances(false);
  } catch (e) {
    toast(errorMessage(e), "error");
  } finally {
    busy.value = "";
  }
}

async function setTab(id: Tab) {
  if (id === tab.value) return;
  if (!(await canNavigate())) return;
  tab.value = id;
}

function onTabKey(e: KeyboardEvent) {
  const list = tabs.value;
  const idx = list.findIndex((t) => t.id === tab.value);
  if (idx < 0) return;
  let next = -1;
  if (e.key === "ArrowRight") next = (idx + 1) % list.length;
  else if (e.key === "ArrowLeft") next = (idx - 1 + list.length) % list.length;
  else if (e.key === "Home") next = 0;
  else if (e.key === "End") next = list.length - 1;
  else return;
  e.preventDefault();
  const target = list[next];
  if (!target) return;
  void setTab(target.id).then(() => {
    nextTick(() => {
      if (tab.value === target.id) {
        document.getElementById(`instance-tab-${target.id}`)?.focus();
      }
    });
  });
}
</script>

<template>
  <div class="detail">
    <header class="detail-head">
      <div class="head-main">
        <div class="title-row">
          <h2>{{ instance.Name }}</h2>
          <StatusBadge :running="running" />
          <span class="mono tiny muted id">{{ instance.ID }}</span>
        </div>
        <div class="chips">
          <span class="chip"><Icon name="package" :size="11" /> Minecraft {{ instance.MCVersion }}</span>
          <span class="chip">
            {{ instance.Loader }}
            <template v-if="instance.LoaderVersion"> {{ instance.LoaderVersion }}</template>
          </span>
          <span class="chip">Port {{ instance.Port }}</span>
          <span class="chip">RCON {{ instance.RCONPort }}</span>
          <span class="chip">{{ instance.MemoryMB }} MB</span>
          <span class="chip mono tiny">{{ instance.JavaID || "auto Java" }}</span>
          <span
            v-if="instance.ModpackName || instance.ModpackID"
            class="chip"
            :title="instance.ModpackID ? `${instance.ModpackID} @ ${instance.ModpackVersion}` : 'Imported pack'"
          >
            <Icon name="archive" :size="11" />
            {{ instance.ModpackName || "Modpack" }}
            <template v-if="instance.ModpackVersionName"> {{ instance.ModpackVersionName }}</template>
          </span>
        </div>
        <div v-if="running" class="live-row">
          <span class="live"><span class="dot" /> PID {{ status.pid ?? stats.pid ?? "—" }}</span>
          <span>CPU {{ (stats.cpu_percent ?? 0).toFixed(1) }}%</span>
          <span>RAM {{ Math.round((stats.rss_bytes ?? 0) / 1024 / 1024) }} MB</span>
          <span v-if="status.started_at">Uptime {{ formatDuration(status.started_at) }}</span>
        </div>
      </div>
      <div class="actions">
        <button class="btn primary sm" :disabled="running || !!busy" @click="act('start')">
          <span v-if="busy === 'start'" class="spinner" />
          <Icon v-else name="play" :size="12" />
          Start
        </button>
        <button class="btn sm" :disabled="!running || !!busy" @click="act('stop')">
          <span v-if="busy === 'stop'" class="spinner" />
          <Icon v-else name="stop" :size="12" />
          Stop
        </button>
        <button class="btn sm" :disabled="!running || !!busy" @click="act('restart')">
          <span v-if="busy === 'restart'" class="spinner" />
          <Icon v-else name="restart" :size="12" />
          Restart
        </button>
        <span class="action-sep" />
        <button class="btn danger sm" :disabled="!!busy" @click="remove">
          <span v-if="busy === 'delete'" class="spinner" />
          <Icon v-else name="trash" :size="12" />
          Delete
        </button>
      </div>
    </header>

    <TaskProgress
      :kinds="['server-stop', 'instance-delete']"
      :instance-id="instance.ID"
      compact
    />

    <div class="tabs" role="tablist" aria-label="Instance sections" @keydown="onTabKey">
      <button
        v-for="t in tabs"
        :id="`instance-tab-${t.id}`"
        :key="t.id"
        role="tab"
        :aria-selected="tab === t.id"
        :aria-controls="tab === t.id ? `instance-panel-${t.id}` : undefined"
        :tabindex="tab === t.id ? 0 : -1"
        :class="{ active: tab === t.id }"
        @click="setTab(t.id)"
      >
        <Icon :name="t.icon" :size="13" />
        {{ t.label }}
      </button>
    </div>

    <div
      class="tab-body"
      role="tabpanel"
      :id="`instance-panel-${tab}`"
      :aria-labelledby="`instance-tab-${tab}`"
    >
      <ConsolePanel v-if="tab === 'console'" :instance-id="instance.ID" />
      <ModsPanel v-else-if="tab === 'mods'" :instance-id="instance.ID" />
      <PlayersPanel v-else-if="tab === 'players'" :instance-id="instance.ID" />
      <RconPanel v-else-if="tab === 'rcon'" :instance-id="instance.ID" />
      <BackupsPanel v-else-if="tab === 'backups'" :instance-id="instance.ID" />
      <PropertiesPanel v-else-if="tab === 'properties'" :instance-id="instance.ID" />
      <FilesPanel v-else :instance-id="instance.ID" />
    </div>
  </div>
</template>

<style scoped>
.detail {
  display: flex;
  flex-direction: column;
  gap: 0.7rem;
  min-width: 0;
  height: 100%;
  min-height: 0;
}
.detail-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 0.75rem;
  flex-wrap: wrap;
}
.head-main {
  display: flex;
  flex-direction: column;
  gap: 0.45rem;
  min-width: 0;
  flex: 1;
}
.title-row {
  display: flex;
  align-items: center;
  gap: 0.55rem;
  flex-wrap: wrap;
  min-width: 0;
}
.title-row h2 {
  font-size: 1.1rem;
  font-weight: 650;
  overflow-wrap: anywhere;
}
.id {
  color: var(--muted);
}
.actions {
  display: flex;
  align-items: center;
  gap: 0.35rem;
  flex-wrap: wrap;
}
.action-sep {
  width: 1px;
  height: 20px;
  margin: 0 0.15rem;
  background: var(--border);
}
.chips {
  display: flex;
  flex-wrap: wrap;
  gap: 0.35rem;
}
.chip {
  display: inline-flex;
  align-items: center;
  gap: 0.25rem;
  padding: 0.14rem 0.48rem;
  border: 1px solid var(--border);
  border-radius: 999px;
  background: var(--panel);
  color: var(--text-dim);
  font-size: 0.72rem;
}
.live-row {
  display: flex;
  align-items: center;
  gap: 0.9rem;
  flex-wrap: wrap;
  padding: 0.4rem 0.6rem;
  border: 1px solid rgba(61, 220, 151, 0.2);
  border-radius: 8px;
  background: rgba(61, 220, 151, 0.05);
  color: var(--text-dim);
  font-size: 0.75rem;
  font-variant-numeric: tabular-nums;
}
.live {
  display: inline-flex;
  align-items: center;
  gap: 0.35rem;
  color: var(--success);
  font-weight: 600;
}
.tabs {
  display: flex;
  gap: 0.25rem;
  padding-bottom: 0.4rem;
  border-bottom: 1px solid var(--border);
  overflow-x: auto;
  flex: 0 0 auto;
}
.tabs button {
  display: inline-flex;
  align-items: center;
  gap: 0.35rem;
  padding: 0.4rem 0.7rem;
  background: transparent;
  border: none;
  border-radius: 7px;
  color: var(--muted);
  font-size: 0.82rem;
  white-space: nowrap;
  cursor: pointer;
  transition: background 0.15s, color 0.15s;
}
.tabs button:hover {
  background: var(--panel-2);
  color: var(--text-dim);
}
.tabs button.active {
  background: var(--panel-2);
  color: var(--primary);
}
.tab-body {
  flex: 1;
  min-width: 0;
  min-height: 0;
  overflow: auto;
  padding-right: 0.15rem;
}
@media (max-width: 900px) {
  .detail {
    height: auto;
  }
  .tab-body {
    overflow: visible;
  }
}
</style>
