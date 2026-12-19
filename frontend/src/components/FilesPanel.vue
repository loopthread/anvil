<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from "vue";
import { ConfigService, errorMessage } from "../lib/api";
import type { ServerFileContent, ServerFileEntry } from "../lib/api";
import { formatBytes, timeAgo } from "../lib/format";
import { confirmAction } from "../lib/confirm";
import { registerGuard } from "../lib/guards";
import { isRunning } from "../lib/store";
import { toast } from "../lib/toast";
import Icon from "./Icon.vue";

const props = defineProps<{ instanceId: string }>();

const dir = ref("");
const entries = ref<ServerFileEntry[]>([]);
const file = ref<ServerFileContent | null>(null);
const draft = ref("");
const loading = ref(false);
const saving = ref(false);
const error = ref("");

const running = computed(() => isRunning(props.instanceId));
const dirty = computed(() => !!file.value && draft.value !== file.value.text);
const editable = computed(() => !!file.value && !file.value.binary && !file.value.truncated);
let unregisterGuard: (() => void) | null = null;
// Latest list/open request wins, so a slow response cannot replace newer
// entries or the file the user just opened.
let requestSeq = 0;

const crumbs = computed(() => {
  const out = [{ label: "server", path: "" }];
  let acc = "";
  for (const part of dir.value ? dir.value.split("/") : []) {
    acc = acc ? `${acc}/${part}` : part;
    out.push({ label: part, path: acc });
  }
  return out;
});

async function confirmDiscard(): Promise<boolean> {
  if (!dirty.value) return true;
  const result = await confirmAction({
    title: "Discard unsaved changes?",
    message: `${file.value?.path} has changes that have not been saved.`,
    confirmLabel: "Discard",
    danger: true,
  });
  return result.ok;
}

async function list(rel = dir.value) {
  if (!props.instanceId) return;
  if (rel !== dir.value && !(await confirmDiscard())) return;
  const seq = ++requestSeq;
  const instanceId = props.instanceId;
  loading.value = true;
  error.value = "";
  try {
    const next = (await ConfigService.ListFiles(instanceId, rel)) ?? [];
    if (seq !== requestSeq || instanceId !== props.instanceId) return;
    entries.value = next;
    if (rel !== dir.value) {
      dir.value = rel;
      file.value = null;
      draft.value = "";
    }
  } catch (e) {
    if (seq === requestSeq && instanceId === props.instanceId) error.value = errorMessage(e);
  } finally {
    if (seq === requestSeq) loading.value = false;
  }
}

/** Breadcrumb navigation: closes an open editor for the current directory. */
async function navigate(path: string) {
  if (path === dir.value && file.value) {
    if (!(await confirmDiscard())) return;
    file.value = null;
    draft.value = "";
  }
  await list(path);
}

async function open(entry: ServerFileEntry) {
  if (entry.isDir) {
    await list(entry.path);
    return;
  }
  if (!(await confirmDiscard())) return;
  const seq = ++requestSeq;
  const instanceId = props.instanceId;
  loading.value = true;
  error.value = "";
  try {
    const content = await ConfigService.ReadFile(instanceId, entry.path);
    if (seq !== requestSeq || instanceId !== props.instanceId) return;
    file.value = content;
    draft.value = content.text;
  } catch (e) {
    if (seq === requestSeq && instanceId === props.instanceId) error.value = errorMessage(e);
  } finally {
    if (seq === requestSeq) loading.value = false;
  }
}

async function save() {
  if (!file.value || !editable.value || !dirty.value || saving.value) return;
  saving.value = true;
  try {
    await ConfigService.WriteFile(props.instanceId, file.value.path, draft.value);
    const content = await ConfigService.ReadFile(props.instanceId, file.value.path);
    file.value = content;
    draft.value = content.text;
    toast(`${content.path} saved`, "success");
  } catch (e) {
    toast(errorMessage(e), "error");
  } finally {
    saving.value = false;
  }
}

async function close() {
  if (!(await confirmDiscard())) return;
  file.value = null;
  draft.value = "";
}

function onEditorKey(e: KeyboardEvent) {
  if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "s") {
    e.preventDefault();
    void save();
  }
}

watch(
  () => props.instanceId,
  () => {
    requestSeq++;
    dir.value = "";
    entries.value = [];
    file.value = null;
    draft.value = "";
    error.value = "";
    list("");
  },
);
onMounted(() => {
  list("");
  unregisterGuard = registerGuard(confirmDiscard);
});
onUnmounted(() => unregisterGuard?.());
</script>

<template>
  <div class="files">
    <div v-if="running" class="banner-warn">
      <Icon name="alert" :size="14" />
      The server is running. It may overwrite config files when it stops.
    </div>

    <div class="crumb-bar">
      <div class="crumbs">
        <button
          v-for="(crumb, i) in crumbs"
          :key="crumb.path"
          class="crumb"
          :class="{ last: i === crumbs.length - 1 }"
          @click="navigate(crumb.path)"
        >
          <Icon v-if="i" name="chevron" :size="9" class="sep" />
          <Icon v-if="!i" name="folder" :size="11" />
          {{ crumb.label }}
        </button>
      </div>
      <button class="btn ghost sm" :disabled="loading" @click="list(dir)">
        <Icon name="refresh" :size="12" /> Refresh
      </button>
    </div>

    <div v-if="error" class="error-box">{{ error }}</div>

    <div v-if="file" class="editor card">
      <header class="editor-head">
        <div class="row wrap file-meta">
          <Icon name="file" :size="14" />
          <code>{{ file.path }}</code>
          <span class="muted tiny">{{ formatBytes(file.size) }}</span>
          <span v-if="file.binary" class="badge warn">binary</span>
          <span v-if="file.truncated" class="badge warn">too large</span>
          <span v-if="dirty" class="badge info">unsaved</span>
        </div>
        <div class="row">
          <button class="btn sm" @click="close">Close</button>
          <button class="btn sm" :disabled="!dirty" @click="draft = file?.text ?? ''">
            Discard
          </button>
          <button
            class="btn primary sm"
            :disabled="!dirty || saving || !editable"
            @click="save"
          >
            <span v-if="saving" class="spinner" />
            <Icon v-else name="save" :size="12" />
            Save
          </button>
        </div>
      </header>
      <div v-if="file.binary" class="hint">Binary file. Open it with a dedicated editor.</div>
      <div v-else-if="file.truncated" class="hint">
        This file is larger than the editor limit, so only the beginning is shown. It
        cannot be saved from here to avoid losing the rest.
      </div>
      <textarea
        v-if="!file.binary"
        v-model="draft"
        :readonly="!editable"
        spellcheck="false"
        aria-label="File contents"
        @keydown="onEditorKey"
      />
    </div>

    <div v-else class="listing card">
      <div v-if="loading && !entries.length" class="pad muted small loading">
        <span class="spinner" /> Loading…
      </div>
      <div v-else-if="!entries.length" class="empty-state">
        <Icon name="folder" :size="20" />
        <strong>Empty directory</strong>
        <span>Nothing to show here.</span>
      </div>
      <template v-else>
        <button v-for="entry in entries" :key="entry.path" class="entry" @click="open(entry)">
          <Icon :name="entry.isDir ? 'folder' : 'file'" :size="14" />
          <span class="name truncate">{{ entry.name }}</span>
          <span v-if="!entry.isDir" class="muted tiny size">{{ formatBytes(entry.size) }}</span>
          <span class="muted tiny when">{{ timeAgo(entry.modTime) }}</span>
          <Icon v-if="entry.isDir" name="chevron" :size="12" class="muted" />
        </button>
      </template>
    </div>
  </div>
</template>

<style scoped>
.files {
  display: flex;
  flex-direction: column;
  gap: 0.7rem;
  min-width: 0;
}
.crumb-bar {
  display: flex;
  align-items: center;
  gap: 0.5rem;
  justify-content: space-between;
  flex-wrap: wrap;
  position: sticky;
  top: 0;
  z-index: 2;
  padding: 0.3rem 0;
  background: var(--bg);
}
.crumbs {
  display: flex;
  align-items: center;
  gap: 0.1rem;
  flex-wrap: wrap;
  min-width: 0;
}
.crumb {
  display: inline-flex;
  align-items: center;
  gap: 0.3rem;
  padding: 0.2rem 0.4rem;
  border: none;
  border-radius: 6px;
  background: transparent;
  color: var(--text-dim);
  font-size: 0.8rem;
  cursor: pointer;
}
.crumb:hover {
  background: var(--panel-2);
  color: var(--text);
}
.crumb.last {
  color: var(--text);
  font-weight: 600;
}
.crumb .sep {
  color: var(--muted);
}
.listing {
  display: flex;
  flex-direction: column;
  overflow: hidden;
}
.entry {
  display: flex;
  align-items: center;
  gap: 0.6rem;
  padding: 0.5rem 0.85rem;
  border: none;
  border-bottom: 1px solid var(--border);
  background: transparent;
  color: var(--text);
  font-size: 0.84rem;
  text-align: left;
  cursor: pointer;
}
.entry:last-child {
  border-bottom: none;
}
.entry:hover {
  background: var(--panel-2);
}
.entry .name {
  flex: 1;
}
.entry .size {
  width: 70px;
  text-align: right;
  font-variant-numeric: tabular-nums;
}
.entry .when {
  width: 76px;
  text-align: right;
}
.editor {
  display: flex;
  flex-direction: column;
  overflow: hidden;
}
.editor-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 0.6rem;
  flex-wrap: wrap;
  padding: 0.6rem 0.85rem;
  border-bottom: 1px solid var(--border);
  background: var(--panel-2);
}
.file-meta code {
  font-family: var(--mono);
  font-size: 0.78rem;
}
.editor textarea {
  min-height: 320px;
  max-height: 55vh;
  border: none;
  border-radius: 0;
  resize: vertical;
  font-family: var(--mono);
  font-size: 0.8rem;
  line-height: 1.5;
  white-space: pre;
  overflow: auto;
}
.editor textarea:focus {
  box-shadow: none;
}
.editor .hint {
  margin: 0.7rem 0.85rem 0;
}
.pad {
  padding: 0.8rem 0.85rem;
}
</style>
