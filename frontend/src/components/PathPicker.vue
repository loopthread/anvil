<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { errorMessage } from "../lib/api";
import { formatBytes } from "../lib/format";
import { listPath, uploadFiles } from "../lib/webFiles";
import type { PathEntry } from "../lib/webFiles";
import Icon from "./Icon.vue";
import Modal from "./Modal.vue";

type Mode = "dir" | "file" | "files";

const props = withDefaults(
  defineProps<{
    title: string;
    mode: Mode;
    /** Glob patterns like "*.jar"; empty accepts every file. */
    filters?: string[];
    initial?: string;
  }>(),
  { filters: () => [], initial: "" },
);
const emit = defineEmits<{ close: []; picked: [value: string | string[]] }>();

const dir = ref("");
const parent = ref("");
const entries = ref<PathEntry[]>([]);
const roots = ref<string[]>([]);
const selected = ref<string[]>([]);
const pathDraft = ref("");
const loading = ref(false);
const uploading = ref(false);
const error = ref("");
const showHidden = ref(false);
const fileInput = ref<HTMLInputElement | null>(null);

const visible = computed(() =>
  entries.value.filter((e) => showHidden.value || !e.name.startsWith(".")),
);

const accept = computed(() => props.filters.map((f) => f.replace(/^\*/, "")).join(","));

function matchesFilter(name: string, isDir: boolean): boolean {
  if (isDir || !props.filters.length) return true;
  const lower = name.toLowerCase();
  return props.filters.some((f) => lower.endsWith(f.toLowerCase().replace(/^\*/, "")));
}

async function load(path = dir.value) {
  loading.value = true;
  error.value = "";
  try {
    const listing = await listPath(path);
    dir.value = listing.path;
    parent.value = listing.parent;
    entries.value = listing.entries;
    roots.value = listing.roots;
    pathDraft.value = listing.path;
    selected.value = [];
  } catch (e) {
    error.value = errorMessage(e);
  } finally {
    loading.value = false;
  }
}

function open(entry: PathEntry) {
  if (entry.dir) {
    void load(entry.path);
    return;
  }
  if (!matchesFilter(entry.name, false)) return;
  if (props.mode === "files") {
    toggle(entry.path);
  } else if (props.mode === "file") {
    selected.value = [entry.path];
  }
}

function toggle(path: string) {
  const i = selected.value.indexOf(path);
  if (i === -1) selected.value.push(path);
  else selected.value.splice(i, 1);
}

function choose() {
  if (props.mode === "dir") {
    emit("picked", dir.value);
    emit("close");
    return;
  }
  if (!selected.value.length) return;
  emit("picked", props.mode === "file" ? selected.value[0] : [...selected.value]);
  emit("close");
}

async function onUpload(ev: Event) {
  const input = ev.target as HTMLInputElement;
  if (!input.files?.length) return;
  uploading.value = true;
  error.value = "";
  try {
    const paths = await uploadFiles(input.files);
    if (paths.length) {
      emit("picked", props.mode === "files" ? paths : paths[0]);
      emit("close");
    }
  } catch (e) {
    error.value = errorMessage(e);
  } finally {
    uploading.value = false;
    input.value = "";
  }
}

watch(
  () => props.initial,
  (v) => void load(v),
  { immediate: true },
);
</script>

<template>
  <Modal :title="title" wide @close="emit('close')">
    <div class="picker">
      <div class="path-row">
        <button class="btn sm icon" :disabled="!parent" title="Parent folder" @click="load(parent)">
          <Icon name="chevron" :size="12" class="up" />
        </button>
        <input
          v-model="pathDraft"
          class="grow mono path-input"
          spellcheck="false"
          placeholder="Path"
          @keyup.enter="load(pathDraft)"
        />
        <button class="btn sm" @click="load(pathDraft)">Go</button>
      </div>

      <div v-if="roots.length" class="roots">
        <button v-for="r in roots" :key="r" class="chip" :title="r" @click="load(r)">
          {{ r }}
        </button>
      </div>

      <div class="listing">
        <div v-if="loading" class="muted small row"><span class="spinner" /> Reading…</div>
        <div v-else-if="!visible.length" class="muted small empty">This folder is empty.</div>
        <button
          v-for="e in visible"
          :key="e.path"
          class="entry"
          :class="{ selected: selected.includes(e.path), dim: !e.dir && !matchesFilter(e.name, false) }"
          :title="e.path"
          @click="open(e)"
        >
          <Icon :name="e.dir ? 'folder' : 'file'" :size="14" />
          <span class="truncate name">{{ e.name }}</span>
          <span v-if="!e.dir" class="tiny muted size">{{ formatBytes(e.size) }}</span>
          <Icon v-if="e.dir" name="chevron" :size="10" class="chev" />
          <Icon v-else-if="selected.includes(e.path)" name="check" :size="12" class="check" />
        </button>
      </div>

      <label class="hidden-toggle tiny muted">
        <input v-model="showHidden" type="checkbox" /> Show hidden files
      </label>
      <div v-if="error" class="error-box">{{ error }}</div>
    </div>

    <template #footer>
      <input
        ref="fileInput"
        type="file"
        class="hidden-input"
        :multiple="mode === 'files'"
        :accept="accept"
        @change="onUpload"
      />
      <button v-if="mode !== 'dir'" class="btn sm" :disabled="uploading" @click="fileInput?.click()">
        <span v-if="uploading" class="spinner" />
        <Icon v-else name="upload" :size="12" />
        Upload…
      </button>
      <span class="grow" />
      <button class="btn ghost sm" @click="emit('close')">Cancel</button>
      <button class="btn primary sm" :disabled="mode !== 'dir' && !selected.length" @click="choose">
        {{
          mode === "dir"
            ? "Use this folder"
            : selected.length > 1
              ? `Select ${selected.length} files`
              : "Select"
        }}
      </button>
    </template>
  </Modal>
</template>

<style scoped>
.picker {
  display: flex;
  flex-direction: column;
  gap: 0.6rem;
}
.path-row {
  display: flex;
  align-items: center;
  gap: 0.4rem;
}
.path-input {
  min-width: 0;
  padding: 0.4rem 0.55rem;
  background: var(--bg-soft);
  border: 1px solid var(--border);
  border-radius: 7px;
  font-size: 0.78rem;
  user-select: text;
}
.up {
  transform: rotate(180deg);
}
.roots {
  display: flex;
  flex-wrap: wrap;
  gap: 0.35rem;
}
.chip {
  max-width: 220px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  padding: 0.15rem 0.5rem;
  font-size: 0.72rem;
  color: var(--text-dim);
  background: var(--panel-2);
  border: 1px solid var(--border);
  border-radius: 999px;
}
.chip:hover {
  color: var(--text);
  border-color: var(--border-strong);
}
.listing {
  display: flex;
  flex-direction: column;
  gap: 1px;
  height: min(46vh, 360px);
  overflow: auto;
  padding: 0.3rem;
  background: var(--bg-soft);
  border: 1px solid var(--border);
  border-radius: var(--radius);
}
.entry {
  display: flex;
  align-items: center;
  gap: 0.5rem;
  padding: 0.4rem 0.5rem;
  background: transparent;
  border: 1px solid transparent;
  border-radius: 7px;
  color: var(--text-dim);
  text-align: left;
}
.entry:hover {
  background: var(--panel-2);
  color: var(--text);
}
.entry.selected {
  background: rgba(232, 163, 61, 0.1);
  border-color: rgba(232, 163, 61, 0.35);
  color: var(--text);
}
.entry.dim {
  opacity: 0.4;
}
.name {
  flex: 1;
  min-width: 0;
}
.size {
  font-variant-numeric: tabular-nums;
}
.chev {
  opacity: 0.5;
}
.check {
  color: var(--primary);
}
.empty {
  padding: 0.6rem;
}
.hidden-toggle {
  display: flex;
  align-items: center;
  gap: 0.4rem;
}
.hidden-input {
  display: none;
}
</style>
