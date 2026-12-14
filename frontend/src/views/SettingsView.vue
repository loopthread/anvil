<script setup lang="ts">
import { computed, onMounted, reactive, ref } from "vue";
import { errorMessage } from "../lib/api";
import { copyText, isWeb, logout } from "../lib/web";
import { loadSettings, pickDataDir, saveSettings, setDataDir, useSettings } from "../lib/settings";
import { loadMCVersions } from "../lib/store";
import { clearJavaUpdates, startJavaUpdateChecks, stopJavaUpdateChecks } from "../lib/javaUpdates";
import { toast } from "../lib/toast";
import {
  applyAppUpdate,
  checkAppUpdates,
  clearAppUpdates,
  openReleasePage,
  useAppUpdates,
} from "../lib/appUpdates";
import Icon from "../components/Icon.vue";
import MCVersionSelect from "../components/MCVersionSelect.vue";
import PathPicker from "../components/PathPicker.vue";

const settings = useSettings();
const appUpdates = useAppUpdates();
const form = reactive({ ...settings.values });
const saving = ref(false);
const dirDraft = ref("");
const applyingDir = ref(false);
const pickerOpen = ref(false);

const dirty = computed(() => JSON.stringify(form) !== JSON.stringify(settings.values));

const loaders = [
  { value: "vanilla", label: "Vanilla" },
  { value: "fabric", label: "Fabric" },
  { value: "quilt", label: "Quilt" },
  { value: "forge", label: "Forge" },
  { value: "neoforge", label: "NeoForge" },
];

async function load() {
  await loadSettings();
  Object.assign(form, settings.values);
  if (!dirDraft.value) dirDraft.value = settings.savedDataDir || settings.defaultDataDir;
}

async function save() {
  saving.value = true;
  try {
    const saved = await saveSettings({ ...form });
    Object.assign(form, saved);
    toast("Settings saved", "success");
    if (saved.CheckJavaUpdates) {
      startJavaUpdateChecks();
    } else {
      stopJavaUpdateChecks();
      clearJavaUpdates();
    }
    if (saved.CheckAppUpdates) {
      void checkAppUpdates(true);
    } else {
      clearAppUpdates();
    }
  } catch (e) {
    toast(errorMessage(e), "error");
  } finally {
    saving.value = false;
  }
}

function discard() {
  Object.assign(form, settings.values);
}

async function copyDataDir() {
  if (!settings.dataDir) return;
  try {
    await copyText(settings.dataDir);
    toast("Data directory copied", "success");
  } catch {
    toast("Could not copy to the clipboard", "error");
  }
}

async function browseDataDir() {
  if (isWeb) {
    pickerOpen.value = true;
    return;
  }
  try {
    const picked = await pickDataDir();
    if (picked) dirDraft.value = picked;
  } catch (e) {
    toast(errorMessage(e), "error");
  }
}

function onDataDirPicked(value: string | string[]) {
  const picked = Array.isArray(value) ? value[0] : value;
  if (picked) dirDraft.value = picked;
}

async function applyDataDir() {
  applyingDir.value = true;
  try {
    const target = dirDraft.value.trim();
    await setDataDir(target === settings.defaultDataDir ? "" : target);
    dirDraft.value = settings.savedDataDir || settings.defaultDataDir;
    toast(
      settings.restartRequired
        ? "Data directory saved. Restart Anvil to use it."
        : "Data directory saved.",
      "success",
    );
  } catch (e) {
    toast(errorMessage(e), "error");
  } finally {
    applyingDir.value = false;
  }
}

async function signOut() {
  await logout();
  window.location.reload();
}

onMounted(() => {
  void load();
  loadMCVersions();
  void checkAppUpdates();
});
</script>

<template>
  <div class="settings">
    <div class="settings-scroll">
      <div v-if="settings.error" class="error-box">{{ settings.error }}</div>
      <section class="card card-pad section">
        <div class="section-head">
          <span class="section-icon"><Icon name="server" :size="16" /></span>
          <div>
            <h2>New instance defaults</h2>
            <p class="muted small">Pre-filled when creating an instance or installing a modpack.</p>
          </div>
        </div>
        <div class="grid">
          <label class="field">
            <span>Server port</span>
            <input v-model.number="form.DefaultPort" type="number" min="1" max="65525" />
          </label>
          <label class="field">
            <span>Memory (MB)</span>
            <input v-model.number="form.DefaultMemoryMB" type="number" min="512" step="512" />
          </label>
          <label class="field">
            <span>Loader</span>
            <select v-model="form.DefaultLoader">
              <option v-for="l in loaders" :key="l.value" :value="l.value">{{ l.label }}</option>
            </select>
          </label>
          <div class="field">
            <span>Minecraft version</span>
            <MCVersionSelect v-model="form.DefaultMCVersion" />
          </div>
        </div>
      </section>

      <section class="card card-pad section">
        <div class="section-head">
          <span class="section-icon"><Icon name="archive" :size="16" /></span>
          <div>
            <h2>Download cache</h2>
            <p class="muted small">
              A server jar or loader installer is downloaded once and reused by every instance of the
              same version.
            </p>
          </div>
        </div>
        <div class="grid">
          <label class="field">
            <span>Cache size (MB)</span>
            <input v-model.number="form.JarCacheMB" type="number" min="1" max="51200" step="256" />
          </label>
        </div>
        <p class="tiny muted">
          The least recently used files are removed when the cache grows past this size. The cache
          lives under <span class="mono">cache/jars</span> in the data directory.
        </p>
      </section>

      <section class="card card-pad section">
        <div class="section-head">
          <span class="section-icon"><Icon name="refresh" :size="16" /></span>
          <div>
            <h2>Updates</h2>
            <p class="muted small">Anvil checks Temurin for newer Java patch releases and GitHub for newer Anvil builds.</p>
          </div>
        </div>
        <label class="check-row">
          <input v-model="form.CheckJavaUpdates" type="checkbox" />
          <span>Check for Java runtime updates automatically</span>
        </label>
        <label class="check-row">
          <input v-model="form.CheckAppUpdates" type="checkbox" />
          <span>Check for Anvil updates on startup (at most once a day)</span>
        </label>
        <div class="grid">
          <label class="field">
            <span>Anvil update channel</span>
            <select v-model="form.UpdateChannel">
              <option value="stable">Stable — tagged releases</option>
              <option value="unstable">Unstable — built from every push to main</option>
            </select>
          </label>
        </div>
        <div class="row wrap">
          <button class="btn sm" :disabled="appUpdates.checking" @click="checkAppUpdates(true)">
            <span v-if="appUpdates.checking" class="spinner" />
            <Icon v-else name="refresh" :size="12" />
            Check now
          </button>
          <template v-if="appUpdates.status?.Available">
            <button
              v-if="appUpdates.status.SelfInstall"
              class="btn sm primary"
              :disabled="appUpdates.applying"
              @click="applyAppUpdate"
            >
              <span v-if="appUpdates.applying" class="spinner" />
              <Icon v-else name="download" :size="12" />
              Install Anvil {{ appUpdates.status.LatestVersion }}
            </button>
            <button v-else class="btn sm primary" @click="openReleasePage">
              <Icon name="download" :size="12" />
              Download Anvil {{ appUpdates.status.LatestVersion }}
            </button>
          </template>
        </div>
        <p v-if="appUpdates.status" class="tiny muted">
          Current: <span class="mono">{{ appUpdates.status.CurrentVersion }}</span>
          <template v-if="appUpdates.status.LatestVersion">
            · Latest on {{ appUpdates.status.Channel }}:
            <span class="mono">{{ appUpdates.status.LatestVersion }}</span>
          </template>
          <template v-if="appUpdates.status.Available && !appUpdates.status.SelfInstall">
            · {{ appUpdates.status.Reason }}
          </template>
          <template v-if="appUpdates.status.DevBuild">
            · Dev build: automatic checks are paused; Check now still works.
          </template>
        </p>
        <p v-if="appUpdates.error" class="tiny muted">Last check failed: {{ appUpdates.error }}</p>
      </section>

      <section class="card card-pad section">
        <div class="section-head">
          <span class="section-icon"><Icon name="folder" :size="16" /></span>
          <div>
            <h2>Data directory</h2>
            <p class="muted small">Instances, Java runtimes, backups and logs live here.</p>
          </div>
        </div>
        <div class="dir-row">
          <code class="dir mono" :title="settings.dataDir">{{ settings.dataDir || "…" }}</code>
          <button class="btn sm" :disabled="!settings.dataDir" @click="copyDataDir">
            <Icon name="copy" :size="12" /> Copy
          </button>
        </div>
        <div class="dir-edit">
          <input
            v-model="dirDraft"
            class="grow"
            spellcheck="false"
            placeholder="Data directory path"
          />
          <button class="btn sm" @click="browseDataDir">
            <Icon name="folder" :size="12" /> Browse…
          </button>
        </div>
        <div class="row wrap">
          <button
            class="btn sm"
            :disabled="dirDraft === settings.defaultDataDir"
            @click="dirDraft = settings.defaultDataDir"
          >
            Use default
          </button>
          <button
            class="btn sm primary"
            :disabled="
              applyingDir ||
              !dirDraft.trim() ||
              dirDraft.trim() === (settings.savedDataDir || settings.defaultDataDir)
            "
            @click="applyDataDir"
          >
            <span v-if="applyingDir" class="spinner" />
            <Icon v-else name="save" :size="12" />
            Apply location
          </button>
        </div>
        <p v-if="settings.restartRequired" class="hint warn-hint small">
          Restart Anvil to switch to
          <span class="mono">{{ settings.savedDataDir || settings.defaultDataDir }}</span>. Running
          servers stay in the current directory.
        </p>
        <p class="tiny muted">
          The <span class="mono">--data-dir</span> flag and
          <span class="mono">ANVIL_DATA_DIR</span> override this setting. Existing files are not
          moved.
        </p>
      </section>

      <section v-if="isWeb" class="card card-pad section">
        <div class="section-head">
          <span class="section-icon"><Icon name="settings" :size="16" /></span>
          <div>
            <h2>Web session</h2>
            <p class="muted small">You are signed in to this Anvil web UI.</p>
          </div>
        </div>
        <div class="row wrap">
          <button class="btn sm" @click="signOut">Sign out</button>
        </div>
      </section>
    </div>
    <div class="settings-footer">
      <button class="btn ghost" :disabled="!dirty || saving" @click="discard">Discard</button>
      <button class="btn primary" :disabled="!dirty || saving" @click="save">
        <span v-if="saving" class="spinner" />
        <Icon v-else name="save" :size="13" />
        Save settings
      </button>
    </div>

    <PathPicker
      v-if="pickerOpen"
      title="Choose data directory"
      mode="dir"
      :initial="settings.dataDir"
      @close="pickerOpen = false"
      @picked="onDataDirPicked"
    />
  </div>
</template>

<style scoped>
.settings {
  display: flex;
  flex-direction: column;
  gap: 0.9rem;
  max-width: 860px;
  height: 100%;
  min-height: 0;
}
/* The sections scroll in their own area above the footer. Keeping the
   footer outside the scroll region locks it to the bottom of the settings
   pane without overlaying (or being obscured by) the content. */
.settings-scroll {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: 0.9rem;
  padding-right: 0.35rem;
  scrollbar-gutter: stable;
}
.section {
  display: flex;
  flex-direction: column;
  gap: 0.7rem;
}
.section-head {
  display: flex;
  align-items: flex-start;
  gap: 0.65rem;
}
.section-head h2 {
  font-size: 0.95rem;
  font-weight: 600;
  margin-bottom: 0.15rem;
}
.section-icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 32px;
  height: 32px;
  border-radius: 8px;
  background: var(--panel-2);
  color: var(--primary);
  flex: 0 0 auto;
}
.grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(180px, 1fr));
  gap: 0.8rem;
}
.check-row {
  display: flex;
  align-items: center;
  gap: 0.5rem;
  font-size: 0.85rem;
  color: var(--text-dim);
  cursor: pointer;
}
.dir-row {
  display: flex;
  align-items: center;
  gap: 0.5rem;
  min-width: 0;
}
.dir-edit {
  display: flex;
  align-items: center;
  gap: 0.5rem;
}
.warn-hint {
  border-color: rgba(255, 202, 107, 0.35);
  background: rgba(255, 202, 107, 0.06);
  color: var(--warn);
}
.dir {
  flex: 1;
  min-width: 0;
  padding: 0.4rem 0.55rem;
  background: var(--bg-soft);
  border: 1px solid var(--border);
  border-radius: 7px;
  font-size: 0.76rem;
  color: var(--text-dim);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  user-select: text;
}
.settings-footer {
  display: flex;
  justify-content: flex-end;
  gap: 0.5rem;
  flex: none;
  padding-top: 0.9rem;
  padding-bottom: 1.5rem;
  border-top: 1px solid var(--border);
}
@media (max-width: 800px) {
  .settings-footer {
    padding-bottom: 0.8rem;
  }
}
</style>
