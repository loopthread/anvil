<script setup lang="ts">
import { onMounted, reactive, ref } from "vue";
import { InstanceService, LoaderKind, errorMessage } from "../lib/api";
import type { CreateRequest, Instance } from "../lib/api";
import { loadMCVersions, useInstanceStore } from "../lib/store";
import { loadSettings, useSettings } from "../lib/settings";
import { validateServerSettings } from "../lib/validate";
import { EULA_URL } from "../lib/eula";
import { toast } from "../lib/toast";
import Icon from "./Icon.vue";
import MCVersionSelect from "./MCVersionSelect.vue";
import Modal from "./Modal.vue";
import TaskProgress from "./TaskProgress.vue";

const emit = defineEmits<{ created: [instance: Instance]; close: [] }>();

const store = useInstanceStore();
const creating = ref(false);
const error = ref("");

const loaderOptions = [
  { value: LoaderKind.LoaderVanilla, label: "Vanilla" },
  { value: LoaderKind.LoaderFabric, label: "Fabric" },
  { value: LoaderKind.LoaderQuilt, label: "Quilt" },
  { value: LoaderKind.LoaderForge, label: "Forge" },
  { value: LoaderKind.LoaderNeoForge, label: "NeoForge" },
];

const form = reactive({
  name: "",
  mc: "",
  loader: LoaderKind.LoaderVanilla as LoaderKind,
  loaderVersion: "",
  port: 25565,
  memory: 2048,
  acceptEula: false,
  rcon: true,
});

onMounted(async () => {
  await Promise.all([loadMCVersions(), loadSettings()]);
  const s = useSettings().values;
  form.port = s.DefaultPort;
  form.memory = s.DefaultMemoryMB;
  if (loaderOptions.some((l) => l.value === s.DefaultLoader)) {
    form.loader = s.DefaultLoader as LoaderKind;
  }
  if (s.DefaultMCVersion) form.mc = s.DefaultMCVersion;
  else if (!form.mc && store.mcVersions.length) form.mc = store.mcVersions[0];
});

async function submit() {
  if (creating.value) return;
  error.value = "";
  if (!form.name.trim()) {
    error.value = "Give the instance a name.";
    return;
  }
  if (!form.mc.trim()) {
    error.value = "A Minecraft version is required.";
    return;
  }
  const problem = validateServerSettings(form.port, form.memory);
  if (problem) {
    error.value = problem;
    return;
  }
  if (!form.acceptEula) {
    error.value = "Minecraft requires you to accept its EULA before a server can run.";
    return;
  }
  creating.value = true;
  try {
    const req: CreateRequest = {
      Name: form.name.trim(),
      MCVersion: form.mc.trim(),
      Loader: form.loader,
      LoaderVersion: form.loaderVersion.trim(),
      Port: form.port,
      MemoryMB: form.memory,
      AutoRestart: false,
      SkipServerInstall: false,
      AcceptEULA: form.acceptEula,
      DisableRCON: !form.rcon,
      ModpackID: "",
      ModpackVersion: "",
      ModpackName: "",
      ModpackVersionName: "",
    };
    const created = await InstanceService.CreateInstance(req);
    toast(`Instance “${created.Name}” created`, "success");
    emit("created", created);
  } catch (e) {
    error.value = errorMessage(e);
    toast(error.value, "error");
  } finally {
    creating.value = false;
  }
}
</script>

<template>
  <Modal title="New instance" @close="emit('close')">
    <form class="form" @submit.prevent="submit">
      <label class="field">
        <span>Name</span>
        <input v-model="form.name" placeholder="my-server" autofocus />
      </label>

      <div class="grid">
        <div class="field">
          <span>Minecraft version</span>
          <MCVersionSelect v-model="form.mc" />
        </div>
        <label class="field">
          <span>Loader</span>
          <select v-model="form.loader">
            <option v-for="l in loaderOptions" :key="l.value" :value="l.value">
              {{ l.label }}
            </option>
          </select>
        </label>
      </div>

      <label v-if="form.loader !== LoaderKind.LoaderVanilla" class="field">
        <span>Loader version (optional)</span>
        <input v-model="form.loaderVersion" placeholder="latest" />
      </label>

      <div class="grid">
        <label class="field">
          <span>Server port</span>
          <input v-model.number="form.port" type="number" min="1" max="65525" />
        </label>
        <label class="field">
          <span>Memory (MB)</span>
          <input v-model.number="form.memory" type="number" min="512" step="512" />
        </label>
      </div>

      <p class="note muted small">
        Anvil installs the server jar and a matching Java runtime if needed. The first
        start can take a minute.
      </p>

      <label class="check-box">
        <input v-model="form.rcon" type="checkbox" />
        <span>
          Enable RCON for player management and remote commands. It listens on
          <strong>all interfaces</strong> on port {{ form.port + 10 }}, so turn it off if
          that port is reachable from untrusted networks.
        </span>
      </label>

      <label class="check-box">
        <input v-model="form.acceptEula" type="checkbox" />
        <span>
          I accept the
          <a :href="EULA_URL" target="_blank" rel="noopener noreferrer">Minecraft EULA</a>
          and will follow it on this server.
        </span>
      </label>

      <TaskProgress kinds="instance-create" />

      <div v-if="error" class="error-box">{{ error }}</div>

      <div class="actions">
        <button type="button" class="btn ghost" @click="emit('close')">Cancel</button>
        <button type="submit" class="btn primary" :disabled="creating">
          <span v-if="creating" class="spinner" />
          <Icon v-else name="plus" :size="13" />
          {{ creating ? "Creating…" : "Create instance" }}
        </button>
      </div>
    </form>
  </Modal>
</template>

<style scoped>
.form {
  display: flex;
  flex-direction: column;
  gap: 0.8rem;
}
.grid {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 0.8rem;
}
@media (max-width: 480px) {
  .grid {
    grid-template-columns: 1fr;
  }
}
.note {
  margin: 0;
  line-height: 1.4;
}
.check-box {
  display: flex;
  align-items: flex-start;
  gap: 0.5rem;
  padding: 0.55rem 0.65rem;
  background: var(--bg-soft);
  border: 1px solid var(--border);
  border-radius: 8px;
  font-size: 0.78rem;
  line-height: 1.45;
}
.check-box input {
  margin-top: 0.15rem;
  flex: 0 0 auto;
}
.check-box a {
  color: var(--primary);
}
.actions {
  display: flex;
  justify-content: flex-end;
  gap: 0.5rem;
  margin-top: 0.2rem;
}
</style>
