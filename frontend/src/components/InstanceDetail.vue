<script setup lang="ts">
import { computed, nextTick, ref } from "vue";
import { InstanceService, LoaderKind, errorMessage } from "../lib/api";
import type { Instance } from "../lib/api";
import { formatBytes, formatDate, formatDuration } from "../lib/format";
import type { MenuItem } from "../lib/menu";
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
import { EULA_URL, eulaAccepted, eulaAcceptedAt } from "../lib/eula";
import { toast } from "../lib/toast";
import StatusBadge from "./StatusBadge.vue";
import Icon from "./Icon.vue";
import ActionMenu from "./ActionMenu.vue";
import Modal from "./Modal.vue";
import ConsolePanel from "./ConsolePanel.vue";
import PlayersPanel from "./PlayersPanel.vue";
import BackupsPanel from "./BackupsPanel.vue";
import PropertiesPanel from "./PropertiesPanel.vue";
import FilesPanel from "./FilesPanel.vue";
import ModsPanel from "./ModsPanel.vue";
import TaskProgress from "./TaskProgress.vue";

const props = defineProps<{ instance: Instance }>();
const store = useInstanceStore();

type Tab = "console" | "mods" | "players" | "backups" | "properties" | "files";
const tab = ref<Tab>("console");
const busy = ref("");
const showDetails = ref(false);
const eulaPrompt = ref(false);

const running = computed(() => isRunning(props.instance.ID));
const status = computed(() => statusOf(props.instance.ID));
const stats = computed(() => statsOf(props.instance.ID));
const modpack = computed(() => props.instance.ModpackName || props.instance.ModpackID);
const eula = computed(() => eulaAcceptedAt(props.instance));

const baseTabs: { id: Tab; label: string; icon: string }[] = [
  { id: "console", label: "Console", icon: "terminal" },
  { id: "players", label: "Players", icon: "users" },
  { id: "properties", label: "Properties", icon: "settings" },
  { id: "files", label: "Files", icon: "folder" },
  { id: "backups", label: "Backups", icon: "archive" },
];

// Mods only make sense for modded instances.
const tabs = computed(() => {
  const list = [...baseTabs];
  if (props.instance.Loader !== LoaderKind.LoaderVanilla) {
    list.splice(2, 0, { id: "mods", label: "Mods", icon: "package" });
  }
  return list;
});

const menuItems = computed<MenuItem[]>(() => [
  {
    label: "Copy instance ID",
    icon: "copy",
    onSelect: copyId,
  },
  {
    label: "Delete instance…",
    icon: "trash",
    danger: true,
    disabled: !!busy.value,
    onSelect: remove,
  },
]);

async function copyId() {
  try {
    await navigator.clipboard.writeText(props.instance.ID);
    toast("Instance ID copied", "success");
  } catch {
    toast(`Instance ID: ${props.instance.ID}`, "info");
  }
}

async function act(kind: InstanceAction) {
  // The operator has to accept the Minecraft EULA before the server may run.
  // The backend enforces it too; this just asks at the right moment.
  if (kind === "start" && !eulaAccepted(props.instance)) {
    eulaPrompt.value = true;
    return;
  }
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

async function acceptAndStart() {
  busy.value = "start";
  try {
    await InstanceService.AcceptEULA(props.instance.ID);
    await refreshInstances(false);
    await controlInstance(props.instance.ID, "start");
    eulaPrompt.value = false;
    toast("EULA accepted · Started", "success");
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
        </div>
        <div class="meta-line">
          <span class="meta-item">
            <Icon name="package" :size="12" /> Minecraft {{ instance.MCVersion }}
          </span>
          <span class="meta-sep" aria-hidden="true">·</span>
          <span class="meta-item">
            {{ instance.Loader }}
            <template v-if="instance.LoaderVersion"> {{ instance.LoaderVersion }}</template>
          </span>
          <span class="meta-sep" aria-hidden="true">·</span>
          <span class="meta-item">Port {{ instance.Port }}</span>
          <button class="meta-toggle" :aria-expanded="showDetails" @click="showDetails = !showDetails">
            <Icon name="chevron" :size="11" class="chev" :class="{ open: showDetails }" />
            Details
          </button>
        </div>
        <dl v-if="showDetails" class="facts">
          <div>
            <dt>RCON</dt>
            <dd>
              port {{ instance.RCONPort }}
              <template v-if="!instance.RCONEnabled">(disabled)</template>
            </dd>
          </div>
          <div>
            <dt>Memory</dt>
            <dd>{{ instance.MemoryMB }} MB</dd>
          </div>
          <div>
            <dt>Java</dt>
            <dd class="mono">{{ instance.JavaID || "auto" }}</dd>
          </div>
          <div v-if="modpack">
            <dt>Modpack</dt>
            <dd class="truncate" :title="instance.ModpackID || modpack">
              {{ modpack }}<template v-if="instance.ModpackVersionName"> {{ instance.ModpackVersionName }}</template>
            </dd>
          </div>
          <div>
            <dt>Backups</dt>
            <dd>{{ instance.BackupIntervalHours ? `every ${instance.BackupIntervalHours}h` : "off" }}</dd>
          </div>
          <div>
            <dt>EULA</dt>
            <dd v-if="eula" :title="eula.toISOString()">accepted</dd>
            <button v-else type="button" class="linkish danger" @click="eulaPrompt = true">
              not accepted
            </button>
          </div>
          <div>
            <dt>Instance ID</dt>
            <dd class="mono">{{ instance.ID }}</dd>
          </div>
          <div>
            <dt>Created</dt>
            <dd>{{ formatDate(instance.CreatedAt) }}</dd>
          </div>
        </dl>
        <div v-if="running" class="live-row">
          <span class="live"><span class="dot" /> PID {{ status.pid ?? stats.pid ?? "—" }}</span>
          <span>CPU {{ (stats.cpu_percent ?? 0).toFixed(1) }}%</span>
          <span>RAM {{ formatBytes(stats.rss_bytes) }}</span>
          <span v-if="status.started_at">Uptime {{ formatDuration(status.started_at) }}</span>
        </div>
      </div>
      <div class="actions">
        <button v-if="!running" class="btn primary sm" :disabled="!!busy" @click="act('start')">
          <span v-if="busy === 'start'" class="spinner" />
          <Icon v-else name="play" :size="12" />
          Start
        </button>
        <template v-else>
          <button class="btn primary sm" :disabled="!!busy" @click="act('stop')">
            <span v-if="busy === 'stop'" class="spinner" />
            <Icon v-else name="stop" :size="12" />
            Stop
          </button>
          <button class="btn sm" :disabled="!!busy" @click="act('restart')">
            <span v-if="busy === 'restart'" class="spinner" />
            <Icon v-else name="restart" :size="12" />
            Restart
          </button>
        </template>
        <ActionMenu :items="menuItems" label="Instance actions" />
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
      <BackupsPanel v-else-if="tab === 'backups'" :instance-id="instance.ID" />
      <PropertiesPanel v-else-if="tab === 'properties'" :instance-id="instance.ID" />
      <FilesPanel v-else :instance-id="instance.ID" />
    </div>

    <Modal v-if="eulaPrompt" title="Minecraft EULA" @close="eulaPrompt = false">
      <p class="eula-text">
        Minecraft servers may only run if their operator accepts Mojang's end user
        license agreement. Anvil does not accept it for you.
      </p>
      <p class="eula-text">
        By continuing you accept the
        <a :href="EULA_URL" target="_blank" rel="noopener noreferrer">Minecraft EULA</a>
        and confirm you will follow it on this server.
      </p>
      <div class="modal-actions">
        <button type="button" class="btn ghost" @click="eulaPrompt = false">Cancel</button>
        <button type="button" class="btn primary" :disabled="!!busy" @click="acceptAndStart">
          <span v-if="busy === 'start'" class="spinner" />
          <Icon v-else name="play" :size="12" />
          Accept and start
        </button>
      </div>
    </Modal>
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
.actions {
  display: flex;
  align-items: center;
  gap: 0.35rem;
  flex-wrap: wrap;
}
.meta-line {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 0.4rem;
  color: var(--muted);
  font-size: 0.78rem;
}
.meta-item {
  display: inline-flex;
  align-items: center;
  gap: 0.3rem;
  color: var(--text-dim);
}
.meta-sep {
  color: var(--border-strong);
}
.meta-toggle {
  display: inline-flex;
  align-items: center;
  gap: 0.2rem;
  margin-left: 0.15rem;
  padding: 0.1rem 0.35rem;
  background: transparent;
  border: none;
  border-radius: 5px;
  color: var(--muted);
  font-size: 0.72rem;
}
.meta-toggle:hover {
  background: var(--panel-2);
  color: var(--text-dim);
}
.chev {
  transition: transform 0.15s ease;
}
.chev.open {
  transform: rotate(90deg);
}
.facts {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(150px, 1fr));
  gap: 0.35rem 0.9rem;
  margin: 0;
  padding: 0.55rem 0.7rem;
  background: var(--bg-soft);
  border: 1px solid var(--border);
  border-radius: 8px;
  font-size: 0.75rem;
}
.facts > div {
  display: flex;
  align-items: baseline;
  gap: 0.4rem;
  min-width: 0;
}
.facts dt {
  color: var(--muted);
  font-size: 0.7rem;
  text-transform: uppercase;
  letter-spacing: 0.03em;
  white-space: nowrap;
}
.facts dd {
  margin: 0;
  min-width: 0;
  color: var(--text-dim);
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
.linkish {
  padding: 0;
  background: none;
  border: none;
  color: var(--primary);
  font: inherit;
  text-decoration: underline;
  cursor: pointer;
}
.linkish.danger {
  color: var(--danger);
}
.eula-text {
  margin: 0 0 0.6rem;
  line-height: 1.5;
  font-size: 0.85rem;
}
.eula-text:last-of-type {
  margin-bottom: 0.9rem;
}
.eula-text a {
  color: var(--primary);
}
.modal-actions {
  display: flex;
  justify-content: flex-end;
  gap: 0.5rem;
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
