<script setup lang="ts">
import { onMounted, onUnmounted, ref, watch } from "vue";
import {
  ListInstances,
  CreateInstance,
  StartInstance,
  StopInstance,
  DeleteInstance,
  Logs,
  SendCommand,
} from "../bindings/codeberg.org/loopthread/anvil/internal/gui/services/instanceservice";
import {
  Search as SearchModpacks,
  GetVersions as GetModpackVersions,
  Install as InstallModpack,
} from "../bindings/codeberg.org/loopthread/anvil/internal/gui/services/modpackservice";
import type { Instance } from "../bindings/codeberg.org/loopthread/anvil/internal/core/instance/models";

const instances = ref<Instance[]>([]);
const loading = ref(true);
const error = ref("");
const creating = ref(false);
const form = ref({ name: "", mc: "1.21.1", loader: "vanilla", port: 25565, memory: 1024 });

const selected = ref<string>("");
const logs = ref<string[]>([]);
const command = ref("");
let pollTimer: number | null = null;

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

async function refresh() {
  loading.value = true;
  try {
    instances.value = (await ListInstances()) ?? [];
  } catch (e) {
    error.value = String(e);
  } finally {
    loading.value = false;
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
    logs.value = (await Logs(selected.value, 200)) ?? [];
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
  pollLogs();
  if (pollTimer) window.clearInterval(pollTimer);
  pollTimer = window.setInterval(pollLogs, 2000);
});

onMounted(refresh);
onUnmounted(() => {
  if (pollTimer) window.clearInterval(pollTimer);
});
</script>

<template>
  <main class="layout">
    <header>
      <h1>Anvil</h1>
      <p>Minecraft server manager</p>
    </header>

    <section>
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
    </section>

    <section>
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

    <section>
      <h2>Instances</h2>
      <p v-if="loading">Loading…</p>
      <p v-else-if="error" class="error">{{ error }}</p>
      <ul v-else>
        <li v-for="i in instances" :key="i.ID" :class="{ sel: selected === i.ID }">
          <span @click="selected = i.ID" class="name">{{ i.Name }} — {{ i.MCVersion }} ({{ i.Loader }})</span>
          <div class="actions">
            <button @click="start(i.ID)">Start</button>
            <button @click="stop(i.ID)">Stop</button>
            <button @click="del(i.ID)">Delete</button>
          </div>
        </li>
        <li v-if="instances.length === 0">No instances yet.</li>
      </ul>
    </section>

    <section v-if="selected">
      <h2>Console — {{ selected }}</h2>
      <div class="console">
        <pre>{{ logs.join("\n") }}</pre>
      </div>
      <form @submit.prevent="sendCmd" class="cmd">
        <input v-model="command" placeholder="Command" />
        <button type="submit">Send</button>
      </form>
    </section>
  </main>
</template>

<style scoped>
.layout { max-width: 960px; margin: 0 auto; padding: 2rem; color: #e6e6e6; }
h1 { margin: 0; }
.error { color: #ff6b6b; }
ul { list-style: none; padding: 0; }
li { padding: 0.5rem 0; border-bottom: 1px solid #333; }
li.sel { background: #1a1a2e; }
.name { cursor: pointer; }
.actions button { margin-left: 0.5rem; }
form { display: flex; gap: 0.5rem; flex-wrap: wrap; }
input, select { padding: 0.4rem; }
.mp-search { display: flex; gap: 0.5rem; flex-wrap: wrap; margin-bottom: 0.5rem; }
.mp-results li { cursor: pointer; }
.mp-results .muted { color: #888; font-size: 0.85rem; }
.mp-detail { margin-top: 0.5rem; display: flex; gap: 0.5rem; align-items: center; }
.console { background: #000; color: #0f0; padding: 1rem; height: 300px; overflow: auto; font-family: monospace; font-size: 12px; }
.console pre { margin: 0; white-space: pre-wrap; }
.cmd { margin-top: 0.5rem; }
</style>
