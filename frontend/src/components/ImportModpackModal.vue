<script setup lang="ts">
import { computed, onMounted, reactive, ref } from "vue";
import { LoaderKind, ModpackService, errorMessage } from "../lib/api";
import type { Instance, PrismInfo, ServerPackInfo } from "../lib/api";
import { loadMCVersions, useInstanceStore } from "../lib/store";
import { loadSettings, useSettings } from "../lib/settings";
import { validateServerSettings } from "../lib/validate";
import { toast } from "../lib/toast";
import { isWeb } from "../lib/web";
import Icon from "./Icon.vue";
import Modal from "./Modal.vue";
import PathPicker from "./PathPicker.vue";
import TaskProgress from "./TaskProgress.vue";

const props = defineProps<{ source: "prism" | "server-pack" }>();
const emit = defineEmits<{ close: []; imported: [instance: Instance] }>();

const store = useInstanceStore();
const path = ref("");
const inspecting = ref(false);
const importing = ref(false);
const error = ref("");
const prism = ref<PrismInfo | null>(null);
const pack = ref<ServerPackInfo | null>(null);
const pickerOpen = ref(false);

const form = reactive({
  name: "",
  port: 25565,
  memory: 2048,
  skipClientOnly: true,
  mcVersion: "",
  loader: LoaderKind.LoaderVanilla as LoaderKind,
  loaderVersion: "",
});

const loaders = [
  { value: LoaderKind.LoaderVanilla, label: "Vanilla" },
  { value: LoaderKind.LoaderFabric, label: "Fabric" },
  { value: LoaderKind.LoaderQuilt, label: "Quilt" },
  { value: LoaderKind.LoaderForge, label: "Forge" },
  { value: LoaderKind.LoaderNeoForge, label: "NeoForge" },
];

const title = computed(() => (props.source === "prism" ? "Import Prism instance" : "Import server pack"));
const unsupported = computed(
  () => prism.value?.UnsupportedLoader || pack.value?.UnsupportedLoader || "",
);
const inspected = computed(() => (props.source === "prism" ? !!prism.value : !!pack.value));
const settingsError = computed(() => validateServerSettings(form.port, form.memory));
const canImport = computed(
  () =>
    inspected.value &&
    !unsupported.value &&
    !importing.value &&
    !settingsError.value &&
    form.name.trim() !== "" &&
    (props.source === "prism" || form.mcVersion.trim() !== ""),
);

onMounted(async () => {
  await loadSettings();
  form.port = useSettings().values.DefaultPort;
  form.memory = useSettings().values.DefaultMemoryMB;
  loadMCVersions();
});

async function browse() {
  error.value = "";
  if (isWeb) {
    pickerOpen.value = true;
    return;
  }
  try {
    const picked =
      props.source === "prism"
        ? await ModpackService.PickPrismInstance()
        : await ModpackService.PickServerPack();
    if (!picked) return;
    path.value = picked;
    await inspect();
  } catch (e) {
    error.value = errorMessage(e);
  }
}

function onPicked(value: string | string[]) {
  const picked = Array.isArray(value) ? value[0] : value;
  if (!picked) return;
  path.value = picked;
  void inspect();
}

async function inspect() {
  if (!path.value.trim()) return;
  inspecting.value = true;
  error.value = "";
  prism.value = null;
  pack.value = null;
  try {
    if (props.source === "prism") {
      const info = await ModpackService.InspectPrism(path.value.trim());
      prism.value = info;
      form.name = info.Name;
    } else {
      const info = await ModpackService.InspectServerPack(path.value.trim());
      pack.value = info;
      form.name = info.Name;
      form.mcVersion = info.MCVersion;
      form.loader = info.Loader;
      form.loaderVersion = info.LoaderVersion;
    }
  } catch (e) {
    error.value = errorMessage(e);
  } finally {
    inspecting.value = false;
  }
}

async function doImport() {
  if (settingsError.value) {
    error.value = settingsError.value;
    return;
  }
  // Re-check: the path may have changed after it was inspected.
  if (!canImport.value) return;
  importing.value = true;
  error.value = "";
  try {
    let created: Instance | null = null;
    if (props.source === "prism") {
      const [inst] = await ModpackService.ImportPrism(
        path.value.trim(),
        form.name.trim(),
        form.port,
        form.memory,
        form.skipClientOnly,
      );
      created = inst;
    } else {
      const [inst] = await ModpackService.ImportServerPack(
        path.value.trim(),
        form.name.trim(),
        form.port,
        form.memory,
        form.mcVersion.trim(),
        form.loader,
        form.loaderVersion.trim(),
      );
      created = inst;
    }
    if (created) {
      toast(`Imported “${created.Name}”`, "success");
      emit("imported", created);
    }
  } catch (e) {
    error.value = errorMessage(e);
    toast(error.value, "error");
  } finally {
    importing.value = false;
  }
}
</script>

<template>
  <Modal :title="title" @close="emit('close')">
    <div class="import-form">
      <label class="field">
        <span>{{ source === "prism" ? "Prism instance folder" : "Server pack zip" }}</span>
        <div class="path-row">
          <input
            v-model="path"
            :placeholder="
              source === 'prism'
                ? '…/PrismLauncher/instances/My Pack'
                : 'Path to the server pack .zip'
            "
            spellcheck="false"
            @change="inspect"
            @keyup.enter="inspect"
          />
          <button class="btn sm" @click="browse">
            <Icon name="folder" :size="12" /> Browse…
          </button>
        </div>
      </label>

      <div v-if="inspecting" class="row muted small">
        <span class="spinner" /> Reading the pack…
      </div>

      <div v-if="prism" class="detected">
        <div class="detected-row"><span class="muted">Minecraft</span><strong>{{ prism.MCVersion || "unknown" }}</strong></div>
        <div class="detected-row">
          <span class="muted">Loader</span>
          <strong>{{ prism.Loader }} {{ prism.LoaderVersion }}</strong>
        </div>
        <div class="detected-row"><span class="muted">Mods</span><strong>{{ prism.ModCount }}</strong></div>
        <div v-if="prism.ClientOnly?.length" class="detected-row">
          <span class="muted">Client-only</span><strong>{{ prism.ClientOnly.length }}</strong>
        </div>
      </div>

      <div v-if="pack" class="detected">
        <div class="detected-row"><span class="muted">Minecraft</span><strong>{{ pack.MCVersion || "unknown" }}</strong></div>
        <div v-if="pack.Version" class="detected-row">
          <span class="muted">Pack version</span><strong>{{ pack.Version }}</strong>
        </div>
        <div class="detected-row">
          <span class="muted">Loader</span>
          <strong>{{ pack.Loader }} {{ pack.LoaderVersion }}</strong>
        </div>
        <div class="detected-row"><span class="muted">Mods</span><strong>{{ pack.Mods }}</strong></div>
        <div class="detected-row">
          <span class="muted">Source</span>
          <strong>{{ pack.HasManifest ? "CurseForge manifest" : "inferred from files" }}</strong>
        </div>
      </div>

      <div v-if="unsupported" class="error-box">{{ unsupported }} is not supported yet.</div>

      <template v-if="inspected && !unsupported">
        <div class="grid">
          <label class="field">
            <span>Instance name</span>
            <input v-model="form.name" placeholder="Instance name" />
          </label>
          <label class="field">
            <span>Server port</span>
            <input v-model.number="form.port" type="number" min="1" max="65525" />
          </label>
          <label class="field">
            <span>Memory (MB)</span>
            <input v-model.number="form.memory" type="number" min="512" step="512" />
          </label>
        </div>

        <div v-if="source === 'server-pack'" class="grid">
          <label class="field">
            <span>Minecraft version</span>
            <input v-model="form.mcVersion" list="import-mc-versions" placeholder="e.g. 1.20.1" />
            <datalist id="import-mc-versions">
              <option v-for="v in store.mcVersions" :key="v" :value="v" />
            </datalist>
          </label>
          <label class="field">
            <span>Loader</span>
            <select v-model="form.loader">
              <option v-for="l in loaders" :key="l.value" :value="l.value">{{ l.label }}</option>
            </select>
          </label>
          <label class="field">
            <span>Loader version</span>
            <input v-model="form.loaderVersion" placeholder="latest" />
          </label>
        </div>
        <p v-if="source === 'server-pack'" class="tiny muted">
          Detected from the pack - adjust it if the server does not start.
        </p>
        <p v-if="settingsError" class="tiny danger-text">{{ settingsError }}</p>

        <label v-if="source === 'prism' && prism" class="check-row">
          <input v-model="form.skipClientOnly" type="checkbox" />
          <span>Skip client-only mods ({{ prism.ClientOnly?.length ?? 0 }} detected)</span>
        </label>
      </template>

      <TaskProgress kinds="modpack-import" />

      <div v-if="error" class="error-box">{{ error }}</div>

      <div class="actions">
        <button class="btn ghost" @click="emit('close')">Cancel</button>
        <button class="btn primary" :disabled="!canImport" @click="doImport">
          <span v-if="importing" class="spinner" />
          <Icon v-else name="download" :size="13" />
          {{ importing ? "Importing…" : "Import" }}
        </button>
      </div>
    </div>

    <PathPicker
      v-if="pickerOpen"
      :title="source === 'prism' ? 'Choose a Prism instance folder' : 'Choose a server pack zip'"
      :mode="source === 'prism' ? 'dir' : 'file'"
      :filters="source === 'prism' ? [] : ['*.zip']"
      @close="pickerOpen = false"
      @picked="onPicked"
    />
  </Modal>
</template>

<style scoped>
.import-form {
  display: flex;
  flex-direction: column;
  gap: 0.8rem;
}
.path-row {
  display: flex;
  gap: 0.45rem;
}
.path-row input {
  flex: 1;
}
.detected {
  display: flex;
  flex-direction: column;
  gap: 0.2rem;
  padding: 0.55rem 0.65rem;
  background: var(--bg-soft);
  border: 1px solid var(--border);
  border-radius: 8px;
  font-size: 0.8rem;
}
.detected-row {
  display: flex;
  justify-content: space-between;
  gap: 0.7rem;
}
.detected-row strong {
  font-weight: 600;
  text-align: right;
  overflow-wrap: anywhere;
}
.grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(130px, 1fr));
  gap: 0.7rem;
}
.check-row {
  display: flex;
  align-items: center;
  gap: 0.5rem;
  font-size: 0.83rem;
  color: var(--text-dim);
  cursor: pointer;
}
.actions {
  display: flex;
  justify-content: flex-end;
  gap: 0.5rem;
}
</style>
