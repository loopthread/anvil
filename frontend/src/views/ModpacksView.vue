<script setup lang="ts">
import { computed, onMounted, reactive, ref } from "vue";
import { ModpackService, errorMessage } from "../lib/api";
import type { Instance, ModpackProject, ModpackVersion } from "../lib/api";
import type { MenuItem } from "../lib/menu";
import { formatCount, timeAgo } from "../lib/format";
import {
  isRunning,
  loadMCVersions,
  refreshInstances,
  useInstanceStore,
} from "../lib/store";
import { confirmAction } from "../lib/confirm";
import { toast } from "../lib/toast";
import { loadSettings, useSettings } from "../lib/settings";
import { validateServerSettings } from "../lib/validate";
import StatusBadge from "../components/StatusBadge.vue";
import Icon from "../components/Icon.vue";
import ActionMenu from "../components/ActionMenu.vue";
import Modal from "../components/Modal.vue";
import TaskProgress from "../components/TaskProgress.vue";
import ImportModpackModal from "../components/ImportModpackModal.vue";

const store = useInstanceStore();
const emit = defineEmits<{ "open-instance": [id: string] }>();

const provider = "modrinth";
const query = ref("");
const mc = ref("");
const loader = ref("");
const results = ref<ModpackProject[]>([]);
const searching = ref(false);
const error = ref("");

const selected = ref<ModpackProject | null>(null);
const versions = ref<ModpackVersion[]>([]);
const versionsLoading = ref(false);
const selectedVersionId = ref("");

const installName = ref("");
const installPort = ref(25565);
const installMemory = ref(2048);
const installing = ref(false);

const busy = reactive<Record<string, string>>({});

const importSource = ref<"prism" | "server-pack" | null>(null);

async function openPrismImport() {
  if (importSource.value === "prism") return;
  const r = await confirmAction({
    title: "Experimental feature",
    message:
      "Prism instance import is very experimental and not fully reliable. Anvil infers the server version, loader and mods from the folder, and client-only mod detection can miss or misclassify mods. The imported server may therefore need manual fixes—or manual removal of client-only mods—before it starts. Your original Prism instance is left unchanged.",
    confirmLabel: "Continue anyway",
  });
  if (!r.ok) return;
  importSource.value = "prism";
}

async function onImported(instance: Instance) {
  importSource.value = null;
  store.selectedId = instance.ID;
  await refreshInstances(false);
}

const exportState = reactive({
  open: false,
  instanceId: "",
  instanceName: "",
  out: "",
  busy: false,
  result: "",
});

const installed = computed(() =>
  store.instances.filter((i) => i.ModpackID || i.ModpackName),
);

const installProblem = computed(() =>
  validateServerSettings(installPort.value, installMemory.value),
);

onMounted(async () => {
  loadMCVersions();
  await loadSettings();
  const s = useSettings().values;
  installPort.value = s.DefaultPort;
  installMemory.value = s.DefaultMemoryMB;
});

const loaders = [
  { value: "", label: "Any loader" },
  { value: "fabric", label: "Fabric" },
  { value: "forge", label: "Forge" },
  { value: "quilt", label: "Quilt" },
  { value: "neoforge", label: "NeoForge" },
];

async function search() {
  if (searching.value) return;
  searching.value = true;
  error.value = "";
  try {
    results.value =
      (await ModpackService.Search(provider, query.value, mc.value, loader.value, 20)) ?? [];
  } catch (e) {
    error.value = errorMessage(e);
  } finally {
    searching.value = false;
  }
}

// Each selection gets a fresh token so a slow response for an earlier project
// cannot overwrite the versions shown for the current one.
let selectionToken = 0;

async function selectProject(p: ModpackProject) {
  const token = ++selectionToken;
  const mcFilter = mc.value;
  const loaderFilter = loader.value;
  selected.value = p;
  versions.value = [];
  selectedVersionId.value = "";
  installName.value = p.Name;
  versionsLoading.value = true;
  error.value = "";
  try {
    const list =
      (await ModpackService.GetVersions(provider, p.ID, mcFilter, loaderFilter)) ?? [];
    if (token !== selectionToken) return;
    versions.value = list;
    if (list.length) selectedVersionId.value = list[0].ID;
  } catch (e) {
    if (token !== selectionToken) return;
    error.value = errorMessage(e);
  } finally {
    if (token === selectionToken) versionsLoading.value = false;
  }
}

async function install() {
  if (!selected.value || !selectedVersionId.value) return;
  if (installProblem.value) {
    error.value = installProblem.value;
    toast(installProblem.value, "error");
    return;
  }
  installing.value = true;
  error.value = "";
  try {
    await ModpackService.Install(
      provider,
      selected.value.ID,
      selectedVersionId.value,
      installName.value.trim() || selected.value.Name,
      installPort.value,
      installMemory.value,
    );
    toast(`Installed “${selected.value.Name}”`, "success");
    await refreshInstances(false);
  } catch (e) {
    error.value = errorMessage(e);
    toast(error.value, "error");
  } finally {
    installing.value = false;
  }
}

async function update(id: string) {
  busy[id] = "update";
  try {
    const [v, updated] = await ModpackService.Update(id);
    toast(updated ? `Updated to ${v?.Name ?? v?.ID ?? "new version"}` : "Already up to date", updated ? "success" : "info");
    await refreshInstances(false);
  } catch (e) {
    toast(errorMessage(e), "error");
  } finally {
    delete busy[id];
  }
}

async function sync(id: string) {
  busy[id] = "sync";
  try {
    await ModpackService.Sync(id);
    toast("Mods synced to modpack", "success");
    await refreshInstances(false);
  } catch (e) {
    toast(errorMessage(e), "error");
  } finally {
    delete busy[id];
  }
}

function packMenu(i: Instance): MenuItem[] {
  const notLinked = "Imported packs are not linked to a provider";
  return [
    {
      label: busy[i.ID] === "update" ? "Updating…" : "Update modpack",
      icon: "refresh",
      title: i.ModpackID ? "" : notLinked,
      disabled: !!busy[i.ID] || !i.ModpackID,
      onSelect: () => update(i.ID),
    },
    {
      label: busy[i.ID] === "sync" ? "Syncing…" : "Sync mods",
      icon: "restart",
      title: i.ModpackID ? "" : notLinked,
      disabled: !!busy[i.ID] || !i.ModpackID,
      onSelect: () => sync(i.ID),
    },
    {
      label: "Export modpack…",
      icon: "upload",
      disabled: !!busy[i.ID],
      onSelect: () => openExport(i.ID, i.Name),
    },
  ];
}

function openExport(id: string, name: string) {
  exportState.open = true;
  exportState.instanceId = id;
  exportState.instanceName = name;
  exportState.out = "";
  exportState.result = "";
}

async function doExport() {
  exportState.busy = true;
  try {
    exportState.result = await ModpackService.Export(
      exportState.instanceId,
      exportState.out.trim(),
    );
    toast("Modpack exported", "success");
  } catch (e) {
    exportState.result = errorMessage(e);
    toast(exportState.result, "error");
  } finally {
    exportState.busy = false;
  }
}
</script>

<template>
  <div class="modpacks">
    <div class="card card-pad search-card">
      <div class="search-row">
        <div class="search search-box grow">
          <Icon name="search" :size="14" />
          <input
            v-model="query"
            placeholder="Search modpacks…"
            aria-label="Search modpacks"
            @keyup.enter="search"
          />
        </div>
        <input v-model="mc" class="mc" list="mp-mc-versions" placeholder="MC version" />
        <datalist id="mp-mc-versions">
          <option v-for="v in store.mcVersions" :key="v" :value="v" />
        </datalist>
        <select v-model="loader" aria-label="Loader">
          <option v-for="l in loaders" :key="l.value" :value="l.value">{{ l.label }}</option>
        </select>
        <button class="btn primary" :disabled="searching" @click="search">
          <span v-if="searching" class="spinner" />
          <Icon v-else name="search" :size="13" />
          {{ searching ? "Searching…" : "Search" }}
        </button>
      </div>
      <div v-if="error" class="error-box">{{ error }}</div>
    </div>

    <div class="mp-layout">
      <div class="card results-card">
        <div class="card-head">
          <h2>Results</h2>
          <span v-if="results.length" class="tiny muted">{{ results.length }} found</span>
        </div>
        <ul class="results">
          <li v-for="p in results" :key="p.ID" :class="{ sel: selected?.ID === p.ID }">
            <button
              type="button"
              class="result-item"
              :aria-current="selected?.ID === p.ID ? 'true' : undefined"
              @click="selectProject(p)"
            >
              <div class="spread">
                <strong class="truncate">{{ p.Name }}</strong>
                <span class="badge info tiny">{{ p.Provider }}</span>
              </div>
              <p v-if="p.Description" class="desc">{{ p.Description }}</p>
              <span class="tiny muted">
                <Icon name="download" :size="10" /> {{ formatCount(p.Downloads) }} downloads
              </span>
            </button>
          </li>
          <li v-if="!results.length" class="results-empty muted small">
            {{ searching ? "Searching…" : "Search for a modpack to get started." }}
          </li>
        </ul>
      </div>

      <div class="card detail-card">
        <template v-if="selected">
          <div class="card-head">
            <h2 class="truncate">{{ selected.Name }}</h2>
            <span class="badge info tiny">{{ selected.Provider }}</span>
          </div>
          <p v-if="selected.Description" class="detail-desc">{{ selected.Description }}</p>

          <div v-if="versionsLoading" class="muted small loading">
            <span class="spinner" /> Loading versions…
          </div>
          <template v-else-if="versions.length">
            <label class="field">
              <span>Version</span>
              <select v-model="selectedVersionId">
                <option v-for="v in versions" :key="v.ID" :value="v.ID">
                  {{ v.Name }}{{ v.MCVersion ? ` · ${v.MCVersion}` : "" }}{{ v.Loader ? ` · ${v.Loader}` : "" }}
                </option>
              </select>
            </label>
          </template>
          <div v-else class="hint small">No versions match the current MC version / loader filters.</div>

          <div class="install-grid">
            <label class="field">
              <span>Instance name</span>
              <input v-model="installName" placeholder="Instance name" />
            </label>
            <label class="field">
              <span>Port</span>
              <input v-model.number="installPort" type="number" min="1" max="65525" />
            </label>
            <label class="field">
              <span>Memory (MB)</span>
              <input v-model.number="installMemory" type="number" min="512" step="512" />
            </label>
          </div>
          <p v-if="installProblem" class="tiny danger-text install-problem">
            {{ installProblem }}
          </p>

          <button
            class="btn primary install-btn"
            :disabled="installing || !selectedVersionId || !!installProblem"
            @click="install"
          >
            <span v-if="installing" class="spinner" />
            <Icon v-else name="download" :size="13" />
            {{ installing ? "Installing… this can take a while" : "Install as new instance" }}
          </button>
          <TaskProgress kinds="modpack-install" />
        </template>
        <div v-else class="empty-state detail-empty">
          <Icon name="package" :size="22" />
          <strong>Select a modpack</strong>
          <span>Pick a result on the left to see versions and install it.</span>
        </div>
      </div>
    </div>

    <div class="card card-pad">
      <div class="card-head">
        <h2>Installed modpack instances</h2>
        <span class="tiny muted">{{ installed.length }}</span>
      </div>
      <ul v-if="installed.length" class="modpack-instances">
        <li v-for="i in installed" :key="i.ID">
          <div class="mi-info">
            <div class="row">
              <strong>{{ i.Name }}</strong>
              <StatusBadge :running="isRunning(i.ID)" />
            </div>
            <span class="tiny muted pack-meta">
              <span class="meta"><span class="meta-label">Minecraft</span> {{ i.MCVersion }}</span>
              <span class="meta">
                <span class="meta-label">Modpack</span>
                {{ i.ModpackName || i.ModpackID }}
                <template v-if="i.ModpackVersionName"> {{ i.ModpackVersionName }}</template>
              </span>
              <span class="meta"><span class="meta-label">Updated</span> {{ timeAgo(i.UpdatedAt) || "never" }}</span>
            </span>
          </div>
          <div class="row wrap">
            <button class="btn xs" @click="emit('open-instance', i.ID)">
              <Icon name="chevron" :size="11" /> Open
            </button>
            <ActionMenu size="xs" :items="packMenu(i)" label="Modpack actions" />
          </div>
          <TaskProgress
            class="mi-progress"
            :kinds="['modpack-update', 'modpack-sync']"
            :instance-id="i.ID"
            compact
          />
        </li>
      </ul>
      <div v-else class="muted small">No modpack instances installed yet.</div>
    </div>

    <div class="card card-pad import-card">
      <div class="card-head">
        <h2>Import a modpack</h2>
      </div>
      <p class="muted small">
        Bring in an existing Prism Launcher instance or a server pack zip. Imports create a
        new instance and install the matching server.
      </p>
      <div class="row wrap">
        <button class="btn sm" @click="importSource = 'server-pack'">
          <Icon name="archive" :size="12" /> Server pack (.zip)…
        </button>
        <button class="btn sm" @click="openPrismImport">
          <Icon name="folder" :size="12" /> Prism instance…
        </button>
      </div>
    </div>

    <ImportModpackModal
      v-if="importSource === 'prism'"
      source="prism"
      @close="importSource = null"
      @imported="onImported"
    />
    <ImportModpackModal
      v-else-if="importSource === 'server-pack'"
      source="server-pack"
      @close="importSource = null"
      @imported="onImported"
    />

    <Modal
      v-if="exportState.open"
      :title="`Export “${exportState.instanceName}”`"
      @close="exportState.open = false"
    >
      <div class="export-form">
        <label class="field">
          <span>Output path (optional)</span>
          <input v-model="exportState.out" placeholder="Leave empty for the default location" />
        </label>
        <div v-if="exportState.result" class="result-box mono tiny">{{ exportState.result }}</div>
        <TaskProgress kinds="modpack-export" :instance-id="exportState.instanceId" />
        <div class="row export-actions">
          <button class="btn ghost" @click="exportState.open = false">Close</button>
          <button class="btn primary" :disabled="exportState.busy" @click="doExport">
            <span v-if="exportState.busy" class="spinner" />
            <Icon v-else name="upload" :size="13" />
            Export
          </button>
        </div>
      </div>
    </Modal>
  </div>
</template>

<style scoped>
.modpacks {
  display: flex;
  flex-direction: column;
  gap: 0.9rem;
}
.search-card {
  display: flex;
  flex-direction: column;
  gap: 0.5rem;
}
.search-row {
  display: flex;
  gap: 0.45rem;
  flex-wrap: wrap;
  align-items: center;
}
.search {
  min-width: 180px;
}
.mc {
  width: 130px;
}
.mp-layout {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
  gap: 0.9rem;
  align-items: start;
}
.results-card {
  padding: 0.85rem;
  min-height: 260px;
}
.results {
  list-style: none;
  margin: 0;
  padding: 0;
  max-height: 480px;
  overflow: auto;
}
.results li {
  padding: 0.55rem 0.6rem;
  border: 1px solid transparent;
  border-radius: 8px;
  transition: background 0.12s, border-color 0.12s;
}
.results li:hover,
.results li:has(.result-item:focus-visible) {
  background: var(--panel-2);
}
.results li.sel {
  background: var(--panel-2);
  border-color: var(--border-strong);
}
.result-item {
  all: unset;
  display: block;
  width: 100%;
  cursor: pointer;
}
.desc {
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
  margin: 0.2rem 0 0.3rem;
  color: var(--muted);
  font-size: 0.75rem;
}
.results-empty {
  cursor: default;
  padding: 1rem 0.6rem;
}
.detail-card {
  padding: 0.85rem;
  display: flex;
  flex-direction: column;
  gap: 0.7rem;
  min-height: 260px;
}
.detail-desc {
  color: var(--muted);
  font-size: 0.78rem;
  line-height: 1.45;
  max-height: 7.5em;
  overflow: auto;
}
.install-grid {
  display: grid;
  grid-template-columns: 1fr 100px 110px;
  gap: 0.5rem;
}
.install-btn {
  align-self: flex-start;
}
.install-problem {
  margin-top: -0.3rem;
}
.detail-empty {
  flex: 1;
}
.modpack-instances {
  list-style: none;
  margin: 0;
  padding: 0;
}
.modpack-instances li {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 0.6rem;
  flex-wrap: wrap;
  padding: 0.5rem 0;
  border-top: 1px solid var(--border);
}
.mi-info {
  display: flex;
  flex-direction: column;
  gap: 0.1rem;
  min-width: 0;
}
.mi-progress {
  flex-basis: 100%;
}
.pack-meta {
  display: flex;
  flex-wrap: wrap;
  gap: 0.15rem 0.7rem;
}
.meta-label {
  color: var(--muted);
  opacity: 0.75;
  text-transform: uppercase;
  letter-spacing: 0.04em;
  font-size: 0.62rem;
  margin-right: 0.15rem;
}
.import-card {
  display: flex;
  flex-direction: column;
  gap: 0.6rem;
}
.export-form {
  display: flex;
  flex-direction: column;
  gap: 0.7rem;
}
.result-box {
  padding: 0.5rem;
  background: var(--bg-soft);
  border: 1px solid var(--border);
  border-radius: 7px;
  overflow-wrap: anywhere;
  color: var(--text-dim);
  user-select: text;
}
.export-actions {
  justify-content: flex-end;
}
@media (max-width: 900px) {
  .mp-layout {
    grid-template-columns: 1fr;
  }
  .install-grid {
    grid-template-columns: 1fr;
  }
}
</style>
