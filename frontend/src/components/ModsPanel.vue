<script setup lang="ts">
import { computed, onMounted, ref, watch } from "vue";
import { ModsService, errorMessage } from "../lib/api";
import type { ModEntry } from "../lib/api";
import { formatBytes } from "../lib/format";
import { confirmAction } from "../lib/confirm";
import { toast } from "../lib/toast";
import { isWeb } from "../lib/web";
import Icon from "./Icon.vue";
import PathPicker from "./PathPicker.vue";

const props = defineProps<{ instanceId: string }>();

const entries = ref<ModEntry[]>([]);
const loading = ref(false);
const busy = ref("");
const adding = ref(false);
const pickerOpen = ref(false);
const search = ref("");
const error = ref("");

const filtered = computed(() => {
  const q = search.value.trim().toLowerCase();
  if (!q) return entries.value;
  return entries.value.filter((e) =>
    [e.Name, e.ModID, e.FileName, e.ProjectName, e.Version].some((v) =>
      (v ?? "").toLowerCase().includes(q),
    ),
  );
});
const enabledCount = computed(() => entries.value.filter((e) => e.Enabled).length);
const identifiedCount = computed(() => entries.value.filter((e) => e.ProjectID).length);

async function load() {
  if (!props.instanceId) return;
  loading.value = true;
  error.value = "";
  try {
    entries.value = (await ModsService.List(props.instanceId)) ?? [];
  } catch (e) {
    error.value = errorMessage(e);
  } finally {
    loading.value = false;
  }
}

async function toggle(entry: ModEntry) {
  if (busy.value) return;
  busy.value = entry.FileName;
  try {
    await ModsService.SetEnabled(props.instanceId, entry.FileName, !entry.Enabled);
    await load();
  } catch (e) {
    toast(errorMessage(e), "error");
  } finally {
    busy.value = "";
  }
}

async function remove(entry: ModEntry) {
  if (busy.value) return;
  const r = await confirmAction({
    title: `Remove ${entry.Name || entry.FileName}?`,
    message: "The mod file is deleted from this instance.",
    detail: entry.FileName,
    confirmLabel: "Remove",
    danger: true,
  });
  if (!r.ok) return;
  busy.value = entry.FileName;
  try {
    await ModsService.Remove(props.instanceId, entry.FileName);
    toast("Mod removed", "success");
    await load();
  } catch (e) {
    toast(errorMessage(e), "error");
  } finally {
    busy.value = "";
  }
}

async function add() {
  // The browser has no native dialog; the path picker can also upload local
  // jars, so both desktop and web end up with server-side paths.
  if (isWeb) {
    pickerOpen.value = true;
    return;
  }
  adding.value = true;
  try {
    const paths = await ModsService.PickFiles();
    await addPaths(paths ?? []);
  } catch (e) {
    toast(errorMessage(e), "error");
  } finally {
    adding.value = false;
  }
}

async function addPaths(paths: string[]) {
  if (!paths.length) return;
  adding.value = true;
  try {
    const added = (await ModsService.Add(props.instanceId, paths)) ?? [];
    toast(`Added ${added.length} mod${added.length === 1 ? "" : "s"}`, "success");
    await load();
  } catch (e) {
    toast(errorMessage(e), "error");
  } finally {
    adding.value = false;
  }
}

function onPicked(value: string | string[]) {
  void addPaths(Array.isArray(value) ? value : [value]);
}

watch(() => props.instanceId, load);
onMounted(load);
</script>

<template>
  <div class="mods">
    <div class="toolbar">
      <div class="search search-box">
        <Icon name="search" :size="14" />
        <input v-model="search" placeholder="Search mods…" aria-label="Search mods" />
      </div>
      <span class="tiny muted count">
        {{ entries.length }} mod{{ entries.length === 1 ? "" : "s" }} · {{ enabledCount }} enabled
        <template v-if="identifiedCount"> · {{ identifiedCount }} on Modrinth</template>
      </span>
      <button class="btn primary sm" :disabled="adding" @click="add">
        <span v-if="adding" class="spinner" />
        <Icon v-else name="plus" :size="12" />
        Add mods
      </button>
    </div>

    <div v-if="error" class="error-box">{{ error }}</div>
    <div v-else-if="loading && !entries.length" class="muted small loading">
      <span class="spinner" /> Reading mods…
    </div>

    <ul v-else-if="filtered.length" class="mod-list">
      <li v-for="e in filtered" :key="e.FileName" :class="{ off: !e.Enabled }">
        <div class="mod-main">
          <div class="mod-title">
            <strong class="truncate">{{ e.Name }}</strong>
            <span v-if="e.Version" class="badge info tiny">{{ e.Version }}</span>
            <span v-if="e.Loader" class="badge tiny">{{ e.Loader }}</span>
            <span v-if="e.Side === 'client'" class="badge warn tiny">client</span>
            <span v-else-if="e.Side === 'server'" class="badge tiny">server</span>
            <span v-if="!e.Enabled" class="badge off tiny">disabled</span>
          </div>
          <span class="file-line tiny muted mono truncate" :title="e.FileName">
            {{ e.FileName }} · {{ formatBytes(e.Size) }}
            <template v-if="e.ModID"> · {{ e.ModID }}</template>
          </span>
          <span v-if="e.ProjectID" class="identified tiny">
            <Icon name="check" :size="10" />
            Modrinth: {{ e.ProjectName || e.ProjectID }}
          </span>
          <span v-else class="tiny muted">Manually managed</span>
        </div>
        <div class="row wrap mod-actions">
          <button class="btn xs" :disabled="!!busy" @click="toggle(e)">
            {{ e.Enabled ? "Disable" : "Enable" }}
          </button>
          <button class="btn xs danger" :disabled="!!busy" @click="remove(e)">
            <Icon name="trash" :size="11" />
            Remove
          </button>
        </div>
      </li>
    </ul>

    <div v-else class="empty-state">
      <Icon name="package" :size="20" />
      <strong>{{ entries.length ? "No matching mods" : "No mods installed" }}</strong>
      <span>{{ entries.length ? "Try a different search." : "Add mod jars to get started." }}</span>
      <button v-if="!entries.length" class="btn primary sm" :disabled="adding" @click="add">
        <Icon name="plus" :size="12" /> Add mods
      </button>
    </div>

    <PathPicker
      v-if="pickerOpen"
      title="Add mod jars"
      mode="files"
      :filters="['*.jar']"
      @close="pickerOpen = false"
      @picked="onPicked"
    />
  </div>
</template>

<style scoped>
.mods {
  display: flex;
  flex-direction: column;
  gap: 0.7rem;
  min-width: 0;
}
.toolbar {
  display: flex;
  align-items: center;
  gap: 0.5rem;
  flex-wrap: wrap;
}
.search {
  flex: 1;
  max-width: 340px;
  min-width: 160px;
}
.count {
  margin-left: auto;
  font-variant-numeric: tabular-nums;
}
.mod-list {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: 0.4rem;
}
.mod-list li {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 0.7rem;
  flex-wrap: wrap;
  padding: 0.55rem 0.7rem;
  background: var(--panel);
  border: 1px solid var(--border);
  border-radius: 9px;
}
.mod-list li.off {
  opacity: 0.6;
}
.mod-main {
  display: flex;
  flex-direction: column;
  gap: 0.12rem;
  min-width: 0;
  flex: 1;
}
.mod-title {
  display: flex;
  align-items: center;
  gap: 0.35rem;
  flex-wrap: wrap;
  min-width: 0;
  font-size: 0.84rem;
}
.file-line {
  max-width: min(60vw, 620px);
}
.identified {
  display: inline-flex;
  align-items: center;
  gap: 0.25rem;
  color: var(--success);
}
.mod-actions {
  flex: 0 0 auto;
}
</style>
