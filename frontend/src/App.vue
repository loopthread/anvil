<script setup lang="ts">
import { onMounted, onUnmounted, ref, watch, computed } from "vue";
import {
  ListInstances,
  CreateInstance,
  StartInstance,
  StopInstance,
  DeleteInstance,
  Logs,
  LogsFiltered,
  SendCommand,
  Status,
  Stats,
  Players,
  RCONCommand,
  Kick,
  Ban,
  Pardon,
  Op,
  Deop,
  WhitelistAdd,
  WhitelistRemove,
  WhitelistList,
  SaveAll,
  Say,
  CrashReports,
} from "../bindings/codeberg.org/loopthread/anvil/internal/gui/services/instanceservice";
import {
  Search as SearchModpacks,
  GetVersions as GetModpackVersions,
  Install as InstallModpack,
} from "../bindings/codeberg.org/loopthread/anvil/internal/gui/services/modpackservice";
import {
  Create as CreateBackup,
  List as ListBackups,
  Restore as RestoreBackup,
  Delete as DeleteBackup,
  SetBackupInterval,
} from "../bindings/codeberg.org/loopthread/anvil/internal/gui/services/backupservice";
import type { Instance } from "../bindings/codeberg.org/loopthread/anvil/internal/core/instance/models";
import type { Backup } from "../bindings/codeberg.org/loopthread/anvil/internal/core/backup/models";

const tab = ref<"dashboard" | "instances" | "modpacks">("dashboard");

const instances = ref<Instance[]>([]);
const loading = ref(true);
const error = ref("");
const creating = ref(false);
const form = ref({ name: "", mc: "1.21.1", loader: "vanilla", port: 25565, memory: 1024 });

const selected = ref<string>("");
const logs = ref<string[]>([]);
const logQuery = ref("");
const command = ref("");
const rconCmd = ref("");
const rconOut = ref("");
let pollTimer: number | null = null;

const statuses = ref<Record<string, any>>({});
const statsMap = ref<Record<string, any>>({});

// modpack search
const mpProvider = ref("modrinth");
const mpQuery = ref("");
const mpMC = ref("1.20.1");
const mpLoader = ref("fabric");
const mpResults = ref<any[]>([]);
const mpSearching = ref(false);
const mpSelectedProject = ref<any>(null);
const mpVersions = ref<any[]>([]);
const mpSelectedVersion = ref("");
const mpInstalling = ref(false);
const mpMessage = ref("");

// players/backups
const players = ref<any>(null);
const backups = ref<Backup[]>([]);
const crashFiles = ref<string[]>([]);
const backupInterval = ref(0);
const playerAction = ref("");
const playerTarget = ref("");
const backupMsg = ref("");

async function refresh() {
  loading.value = true;
  try {
    instances.value = (await ListInstances()) ?? [];
    await refreshStatuses();
  } catch (e) {
    error.value = String(e);
  } finally {
    loading.value = false;
  }
}

async function refreshStatuses() {
  for (const i of instances.value) {
    try {
      statuses.value[i.ID] = await Status(i.ID);
      statsMap.value[i.ID] = await Stats(i.ID);
    } catch {
      // ignore
    }
  }
}

async function create() {
  creating.value = true;
  error.value = "";
  try {
    await CreateInstance({
      Name: form.value.name,
      MCVersion: form.value.mc,
      Loader: form.value.loader,
      Port: form.value.port,
      MemoryMB: form.value.memory,
    } as any);
    form.value.name = "";
    await refresh();
  } catch (e) {
    error.value = String(e);
  } finally {
    creating.value = false;
  }
}

async function start(id: string) {
  try {
    await StartInstance(id);
    await refresh();
  } catch (e) {
    error.value = String(e);
  }
}

async function stop(id: string) {
  try {
    await StopInstance(id);
    await refresh();
  } catch (e) {
    error.value = String(e);
  }
}

async function del(id: string) {
  if (!confirm("Delete instance " + id + "?")) return;
  try {
    await DeleteInstance(id, true);
    if (selected.value === id) selected.value = "";
    await refresh();
  } catch (e) {
    error.value = String(e);
  }
}

async function pollLogs() {
  if (!selected.value) return;
  try {
    if (logQuery.value.trim()) {
      logs.value = (await LogsFiltered(selected.value, logQuery.value, 300)) ?? [];
    } else {
      logs.value = (await Logs(selected.value, 300)) ?? [];
    }
  } catch (e) {
    // ignore
  }
}

async function sendCmd() {
  if (!selected.value || !command.value.trim()) return;
  try {
    await SendCommand(selected.value, command.value);
    command.value = "";
    await pollLogs();
  } catch (e) {
    error.value = String(e);
  }
}

async function runRcon() {
  if (!selected.value || !rconCmd.value.trim()) return;
  try {
    rconOut.value = (await RCONCommand(selected.value, rconCmd.value)) ?? "";
  } catch (e) {
    rconOut.value = String(e);
  }
}

async function loadPlayers() {
  if (!selected.value) return;
  try {
    players.value = await Players(selected.value);
  } catch (e) {
    error.value = String(e);
  }
}

async function doPlayerAction() {
  if (!selected.value || !playerTarget.value.trim()) return;
  const id = selected.value;
  const p = playerTarget.value.trim();
  try {
    switch (playerAction.value) {
      case "kick":
        await Kick(id, p, "");
        break;
      case "ban":
        await Ban(id, p, "");
        break;
      case "pardon":
        await Pardon(id, p);
        break;
      case "op":
        await Op(id, p);
        break;
      case "deop":
        await Deop(id, p);
        break;
      case "whitelistAdd":
        await WhitelistAdd(id, p);
        break;
      case "whitelistRemove":
        await WhitelistRemove(id, p);
        break;
    }
    backupMsg.value = "Done: " + playerAction.value + " " + p;
    await loadPlayers();
  } catch (e) {
    backupMsg.value = String(e);
  }
}

async function loadBackups() {
  if (!selected.value) return;
  try {
    backups.value = (await ListBackups(selected.value)) ?? [];
    crashFiles.value = (await CrashReports(selected.value)) ?? [];
    const inst = instances.value.find((i) => i.ID === selected.value);
    backupInterval.value = (inst as any)?.BackupIntervalHours ?? 0;
  } catch (e) {
    backupMsg.value = String(e);
  }
}

async function createBackup() {
  if (!selected.value) return;
  try {
    await CreateBackup(selected.value);
    backupMsg.value = "Backup created";
    await loadBackups();
  } catch (e) {
    backupMsg.value = String(e);
  }
}

async function restoreBackup(path: string) {
  if (!selected.value) return;
  if (!confirm("Restore from " + path + "? Server will be stopped.")) return;
  try {
    await RestoreBackup(selected.value, path);
    backupMsg.value = "Restored";
    await loadBackups();
  } catch (e) {
    backupMsg.value = String(e);
  }
}

async function deleteBackup(path: string) {
  if (!confirm("Delete backup?")) return;
  try {
    await DeleteBackup(path);
    await loadBackups();
  } catch (e) {
    backupMsg.value = String(e);
  }
}

async function saveBackupInterval() {
  if (!selected.value) return;
  try {
    await SetBackupInterval(selected.value, backupInterval.value);
    backupMsg.value = "Backup interval saved";
  } catch (e) {
    backupMsg.value = String(e);
  }
}

async function whitelistShow() {
  if (!selected.value) return;
  try {
    rconOut.value = (await WhitelistList(selected.value)) ?? "";
  } catch (e) {
    rconOut.value = String(e);
  }
}

async function searchModpacks() {
  mpSearching.value = true;
  mpMessage.value = "";
  try {
    mpResults.value = (await SearchModpacks(mpProvider.value, mpQuery.value, mpMC.value, mpLoader.value, 20)) ?? [];
  } catch (e) {
    mpMessage.value = String(e);
  } finally {
    mpSearching.value = false;
  }
}

async function selectProject(p: any) {
  mpSelectedProject.value = p;
  mpVersions.value = [];
  mpSelectedVersion.value = "";
  try {
    mpVersions.value = (await GetModpackVersions(mpProvider.value, p.ID, mpMC.value, mpLoader.value)) ?? [];
    if (mpVersions.value.length > 0) mpSelectedVersion.value = mpVersions.value[0].ID;
  } catch (e) {
    mpMessage.value = String(e);
  }
}

async function installSelected() {
  if (!mpSelectedProject.value || !mpSelectedVersion.value) return;
  mpInstalling.value = true;
  mpMessage.value = "";
  try {
    await InstallModpack(
      mpProvider.value,
      mpSelectedProject.value.ID,
      mpSelectedVersion.value,
      mpSelectedProject.value.Name,
      25565,
      2048,
    );
    mpMessage.value = "Installed " + mpSelectedProject.value.Name;
    await refresh();
  } catch (e) {
    mpMessage.value = String(e);
  } finally {
    mpInstalling.value = false;
  }
}

watch(selected, () => {
  logs.value = [];
  players.value = null;
  backups.value = [];
  crashFiles.value = [];
  pollLogs();
  loadBackups();
  if (pollTimer) window.clearInterval(pollTimer);
  pollTimer = window.setInterval(pollLogs, 2000);
});

onMounted(() => {
  refresh();
  window.setInterval(refreshStatuses, 5000);
});

onUnmounted(() => {
  if (pollTimer) window.clearInterval(pollTimer);
});

const selectedInstance = computed(() => instances.value.find((i) => i.ID === selected.value));
</script>

<template>
  <main class="layout">
    <header>
      <h1>Anvil</h1>
      <p>Minecraft server manager</p>
      <nav class="tabs">
        <button :class="{ active: tab === 'dashboard' }" @click="tab = 'dashboard'">Dashboard</button>
        <button :class="{ active: tab === 'instances' }" @click="tab = 'instances'">Instances</button>
        <button :class="{ active: tab === 'modpacks' }" @click="tab = 'modpacks'">Modpacks</button>
      </nav>
    </header>

    <p v-if="error" class="error">{{ error }}</p>

    <!-- Dashboard -->
    <section v-if="tab === 'dashboard'">
      <h2>Multi-instance dashboard</h2>
      <p v-if="loading">Loading…</p>
      <div v-else class="dash-grid">
        <div v-for="i in instances" :key="i.ID" class="dash-card" :class="{ running: statuses[i.ID]?.running }">
          <div class="dash-head">
            <strong>{{ i.Name }}</strong>
            <span class="badge" :class="statuses[i.ID]?.running ? 'on' : 'off'">
              {{ statuses[i.ID]?.running ? "Running" : "Stopped" }}
            </span>
          </div>
          <div class="dash-meta">{{ i.MCVersion }} · {{ i.Loader }} · port {{ i.Port }}</div>
          <div v-if="statuses[i.ID]?.running" class="dash-stats">
            PID {{ statuses[i.ID]?.pid }} · CPU {{ (statsMap[i.ID]?.cpu_percent ?? 0).toFixed(1) }}% ·
            RSS {{ Math.round((statsMap[i.ID]?.rss_bytes ?? 0) / 1024 / 1024) }} MB
          </div>
          <div class="dash-actions">
            <button @click="start(i.ID)" :disabled="statuses[i.ID]?.running">Start</button>
            <button @click="stop(i.ID)" :disabled="!statuses[i.ID]?.running">Stop</button>
            <button @click="selected = i.ID; tab = 'instances'">Console</button>
          </div>
        </div>
        <div v-if="instances.length === 0" class="muted">No instances yet.</div>
      </div>
    </section>

    <!-- Instances -->
    <section v-if="tab === 'instances'">
      <h2>Create instance</h2>
      <form @submit.prevent="create">
        <input v-model="form.name" placeholder="Name" required />
        <input v-model="form.mc" placeholder="MC version" required />
        <select v-model="form.loader">
          <option value="vanilla">Vanilla</option>
          <option value="fabric">Fabric</option>
          <option value="forge">Forge</option>
        </select>
        <input v-model.number="form.port" type="number" placeholder="Port" />
        <input v-model.number="form.memory" type="number" placeholder="Memory MB" />
        <button type="submit" :disabled="creating">
          {{ creating ? "Creating…" : "Create" }}
        </button>
      </form>

      <h2>Instances</h2>
      <p v-if="loading">Loading…</p>
      <ul v-else>
        <li v-for="i in instances" :key="i.ID" :class="{ sel: selected === i.ID }">
          <span @click="selected = i.ID" class="name">{{ i.Name }} — {{ i.MCVersion }} ({{ i.Loader }})</span>
          <span class="badge" :class="statuses[i.ID]?.running ? 'on' : 'off'">
            {{ statuses[i.ID]?.running ? "Running" : "Stopped" }}
          </span>
          <div class="actions">
            <button @click="start(i.ID)">Start</button>
            <button @click="stop(i.ID)">Stop</button>
            <button @click="del(i.ID)">Delete</button>
          </div>
        </li>
        <li v-if="instances.length === 0">No instances yet.</li>
      </ul>

      <div v-if="selected" class="console-panel">
        <h2>Console — {{ selectedInstance?.Name }}</h2>

        <div class="console">
          <pre>{{ logs.join("\n") }}</pre>
        </div>
        <div class="cmd">
          <input v-model="logQuery" placeholder="Filter logs..." @input="pollLogs" />
        </div>
        <form @submit.prevent="sendCmd" class="cmd">
          <input v-model="command" placeholder="Server command (stdin)" />
          <button type="submit">Send</button>
        </form>

        <!-- RCON command palette -->
        <div class="panel">
          <h3>RCON command palette</h3>
          <div class="cmd">
            <input v-model="rconCmd" placeholder="RCON command" />
            <button @click="runRcon">Run</button>
            <button @click="whitelistShow">Whitelist list</button>
          </div>
          <pre class="rcon-out">{{ rconOut }}</pre>
          <div class="palette">
            <button @click="SaveAll(selected)">Save all</button>
            <button @click="Say(selected, 'Hello from Anvil')">Say hello</button>
          </div>
        </div>

        <!-- Player management -->
        <div class="panel">
          <h3>Players</h3>
          <button @click="loadPlayers">Refresh players</button>
          <div v-if="players">
            <p>Online: {{ players.online }}/{{ players.max }}</p>
            <ul>
              <li v-for="p in players.players" :key="p">{{ p }}</li>
            </ul>
          </div>
          <div class="cmd">
            <select v-model="playerAction">
              <option value="kick">Kick</option>
              <option value="ban">Ban</option>
              <option value="pardon">Pardon</option>
              <option value="op">Op</option>
              <option value="deop">Deop</option>
              <option value="whitelistAdd">Whitelist add</option>
              <option value="whitelistRemove">Whitelist remove</option>
            </select>
            <input v-model="playerTarget" placeholder="Player name" />
            <button @click="doPlayerAction">Apply</button>
          </div>
          <p v-if="backupMsg" class="muted">{{ backupMsg }}</p>
        </div>

        <!-- Backups -->
        <div class="panel">
          <h3>Backups</h3>
          <div class="cmd">
            <label>Auto-backup every (hours, 0=off)</label>
            <input v-model.number="backupInterval" type="number" min="0" />
            <button @click="saveBackupInterval">Save</button>
            <button @click="createBackup">Create backup now</button>
          </div>
          <ul>
            <li v-for="b in backups" :key="b.ID">
              {{ b.ID }} ({{ Math.round(b.Size / 1024) }} KB)
              <button @click="restoreBackup(b.Path)">Restore</button>
              <button @click="deleteBackup(b.Path)">Delete</button>
            </li>
            <li v-if="backups.length === 0">No backups.</li>
          </ul>
          <h4>Crash reports</h4>
          <ul>
            <li v-for="f in crashFiles" :key="f">{{ f }}</li>
            <li v-if="crashFiles.length === 0">No crash reports.</li>
          </ul>
        </div>
      </div>
    </section>

    <!-- Modpacks -->
    <section v-if="tab === 'modpacks'">
      <h2>Modpacks</h2>
      <div class="mp-search">
        <select v-model="mpProvider">
          <option value="modrinth">Modrinth</option>
          <option value="curseforge">CurseForge</option>
        </select>
        <input v-model="mpQuery" placeholder="Search modpacks" />
        <input v-model="mpMC" placeholder="MC version" />
        <select v-model="mpLoader">
          <option value="fabric">Fabric</option>
          <option value="forge">Forge</option>
          <option value="quilt">Quilt</option>
        </select>
        <button @click="searchModpacks" :disabled="mpSearching">
          {{ mpSearching ? "Searching…" : "Search" }}
        </button>
      </div>
      <p v-if="mpMessage" class="error">{{ mpMessage }}</p>
      <ul class="mp-results">
        <li v-for="p in mpResults" :key="p.ID" @click="selectProject(p)" :class="{ sel: mpSelectedProject && mpSelectedProject.ID === p.ID }">
          {{ p.Name }} <span class="muted">({{ p.Downloads }} downloads)</span>
        </li>
      </ul>
      <div v-if="mpSelectedProject" class="mp-detail">
        <h3>{{ mpSelectedProject.Name }}</h3>
        <select v-model="mpSelectedVersion">
          <option v-for="v in mpVersions" :key="v.ID" :value="v.ID">{{ v.Name }}</option>
        </select>
        <button @click="installSelected" :disabled="mpInstalling || !mpSelectedVersion">
          {{ mpInstalling ? "Installing…" : "Install" }}
        </button>
      </div>
    </section>
  </main>
</template>

<style scoped>
.layout { max-width: 1080px; margin: 0 auto; padding: 2rem; color: #e6e6e6; }
h1 { margin: 0; }
header p { color: #888; margin: 0 0 1rem; }
.tabs { display: flex; gap: 0.5rem; margin-bottom: 1rem; }
.tabs button { padding: 0.4rem 0.8rem; background: #222; color: #e6e6e6; border: 1px solid #333; border-radius: 4px; cursor: pointer; }
.tabs button.active { background: #2a4a7f; }
.error { color: #ff6b6b; }
.muted { color: #888; font-size: 0.85rem; }
ul { list-style: none; padding: 0; }
li { padding: 0.5rem 0; border-bottom: 1px solid #333; }
li.sel { background: #1a1a2e; }
.name { cursor: pointer; }
.actions button, .palette button { margin-left: 0.5rem; }
form, .cmd { display: flex; gap: 0.5rem; flex-wrap: wrap; align-items: center; margin: 0.5rem 0; }
input, select { padding: 0.4rem; }
.mp-search { display: flex; gap: 0.5rem; flex-wrap: wrap; margin-bottom: 0.5rem; }
.mp-results li { cursor: pointer; }
.mp-results .muted { color: #888; font-size: 0.85rem; }
.mp-detail { margin-top: 0.5rem; display: flex; gap: 0.5rem; align-items: center; }
.console { background: #000; color: #0f0; padding: 1rem; height: 240px; overflow: auto; font-family: monospace; font-size: 12px; }
.console pre { margin: 0; white-space: pre-wrap; }
.rcon-out { background: #111; color: #ccc; padding: 0.5rem; min-height: 40px; white-space: pre-wrap; font-family: monospace; font-size: 12px; }
.panel { border: 1px solid #333; padding: 1rem; margin: 1rem 0; border-radius: 6px; }
.badge { margin-left: 0.5rem; padding: 0.1rem 0.5rem; border-radius: 10px; font-size: 0.75rem; }
.badge.on { background: #1f6; color: #000; }
.badge.off { background: #444; color: #ccc; }
.dash-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(260px, 1fr)); gap: 1rem; }
.dash-card { border: 1px solid #333; padding: 1rem; border-radius: 6px; }
.dash-card.running { border-color: #1f6; }
.dash-head { display: flex; justify-content: space-between; align-items: center; }
.dash-meta { color: #888; font-size: 0.85rem; margin: 0.25rem 0; }
.dash-stats { font-size: 0.8rem; color: #aaa; }
.dash-actions { margin-top: 0.5rem; display: flex; gap: 0.5rem; }
.dash-actions button { padding: 0.3rem 0.6rem; }
</style>
