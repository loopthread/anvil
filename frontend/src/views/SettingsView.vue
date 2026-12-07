<script setup lang="ts">
import { computed, onMounted, reactive, ref } from "vue";
import { Clipboard } from "@wailsio/runtime";
import { errorMessage } from "../lib/api";
import { loadSettings, pickDataDir, saveSettings, setDataDir, useSettings } from "../lib/settings";
import { loadMCVersions, useInstanceStore } from "../lib/store";
import { clearJavaUpdates, startJavaUpdateChecks, stopJavaUpdateChecks } from "../lib/javaUpdates";
import { toast } from "../lib/toast";
import Icon from "../components/Icon.vue";

const settings = useSettings();
const store = useInstanceStore();
const form = reactive({ ...settings.values });
const saving = ref(false);
const showKey = ref(false);
const dirDraft = ref("");
const applyingDir = ref(false);

const dirty = computed(() => JSON.stringify(form) !== JSON.stringify(settings.values));
const envKeyNote = computed(() => settings.envCurseForgeKey && !form.CurseForgeAPIKey);

const loaders = [
  { value: "vanilla", label: "Vanilla" },
  { value: "fabric", label: "Fabric" },
  { value: "forge", label: "Forge" },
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
    await Clipboard.SetText(settings.dataDir);
    toast("Data directory copied", "success");
  } catch {
    toast("Could not copy to the clipboard", "error");
  }
}

async function browseDataDir() {
  try {
    const picked = await pickDataDir();
    if (picked) dirDraft.value = picked;
  } catch (e) {
    toast(errorMessage(e), "error");
  }
}

async function applyDataDir() {
  applyingDir.value = true;
  try {
    const target = dirDraft.value.trim();
    await setDataDir(target === settings.defaultDataDir ? "" : target);
    dirDraft.value = settings.savedDataDir || settings.defaultDataDir;
    toast("Data directory saved. Restart Anvil to use it.", "success");
  } catch (e) {
    toast(errorMessage(e), "error");
  } finally {
    applyingDir.value = false;
  }
}

onMounted(() => {
  void load();
  loadMCVersions();
});
</script>

<template>
  <div class="settings">
    <section class="card card-pad section">
      <div class="section-head">
        <span class="section-icon"><Icon name="key" :size="16" /></span>
        <div>
          <h2>CurseForge</h2>
          <p class="muted small">Required to search and install CurseForge modpacks.</p>
        </div>
      </div>
      <label class="field key-field">
        <span>API key</span>
        <div class="key-row">
          <input
            v-model="form.CurseForgeAPIKey"
            :type="showKey ? 'text' : 'password'"
            placeholder="Paste your CurseForge API key"
            autocomplete="off"
            spellcheck="false"
          />
          <button class="btn sm ghost" @click="showKey = !showKey">
            {{ showKey ? "Hide" : "Show" }}
          </button>
        </div>
      </label>
      <p v-if="envKeyNote" class="hint small">
        <span class="mono">CURSEFORGE_API_KEY</span> is set in the environment and is used
        while this field is empty.
      </p>
    </section>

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
          <input v-model.number="form.DefaultPort" type="number" min="1" max="65535" />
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
        <label class="field">
          <span>Minecraft version</span>
          <input
            v-model="form.DefaultMCVersion"
            list="settings-mc-versions"
            placeholder="Latest release"
          />
          <datalist id="settings-mc-versions">
            <option v-for="v in store.mcVersions" :key="v" :value="v" />
          </datalist>
        </label>
      </div>
    </section>

    <section class="card card-pad section">
      <div class="section-head">
        <span class="section-icon"><Icon name="refresh" :size="16" /></span>
        <div>
          <h2>Updates</h2>
          <p class="muted small">Anvil checks Temurin for newer Java patch releases.</p>
        </div>
      </div>
      <label class="check-row">
        <input v-model="form.CheckJavaUpdates" type="checkbox" />
        <span>Check for Java runtime updates automatically</span>
      </label>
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
          <Icon name="save" :size="12" /> Copy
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

    <div class="actions">
      <button class="btn ghost" :disabled="!dirty || saving" @click="discard">Discard</button>
      <button class="btn primary" :disabled="!dirty || saving" @click="save">
        <span v-if="saving" class="spinner" />
        <Icon v-else name="save" :size="13" />
        Save settings
      </button>
    </div>
  </div>
</template>

<style scoped>
.settings {
  display: flex;
  flex-direction: column;
  gap: 0.9rem;
  max-width: 860px;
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
.key-field {
  max-width: 560px;
}
.key-row {
  display: flex;
  gap: 0.4rem;
}
.key-row input {
  flex: 1;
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
  color: #ffca6b;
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
.actions {
  display: flex;
  justify-content: flex-end;
  gap: 0.5rem;
  position: sticky;
  bottom: 0;
  padding: 0.5rem 0;
  background: var(--bg);
}
</style>
