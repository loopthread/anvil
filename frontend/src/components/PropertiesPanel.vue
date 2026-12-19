<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from "vue";
import { ConfigService, errorMessage } from "../lib/api";
import type { PropertiesDoc, PropertyLine, PropertySpec } from "../lib/api";
import { confirmAction } from "../lib/confirm";
import { registerGuard } from "../lib/guards";
import { isRunning } from "../lib/store";
import { toast } from "../lib/toast";
import Icon from "./Icon.vue";

const props = defineProps<{ instanceId: string }>();

interface Row {
  index: number;
  line: PropertyLine;
  spec?: PropertySpec;
}

const doc = ref<PropertiesDoc | null>(null);
const schema = ref<PropertySpec[]>([]);
const snapshot = ref("");
const loading = ref(false);
const saving = ref(false);
const error = ref("");
const search = ref("");
const newKey = ref("");
const newValue = ref("");

const running = computed(() => isRunning(props.instanceId));
const specByKey = computed(() => new Map(schema.value.map((s) => [s.key, s])));

const groupOrder = computed(() => {
  const order: string[] = [];
  for (const s of schema.value) if (!order.includes(s.group)) order.push(s.group);
  if (!order.includes("Other")) order.push("Other");
  return order;
});

const rows = computed<Row[]>(() => {
  if (!doc.value?.lines) return [];
  return doc.value.lines
    .map((line, index) => ({ index, line, spec: specByKey.value.get(line.key ?? "") }))
    .filter((r) => r.line.kind === "entry");
});

const filtered = computed(() => {
  const q = search.value.trim().toLowerCase();
  if (!q) return rows.value;
  return rows.value.filter(
    (r) =>
      (r.line.key ?? "").toLowerCase().includes(q) ||
      (r.line.value ?? "").toLowerCase().includes(q) ||
      (r.spec?.description ?? "").toLowerCase().includes(q),
  );
});

const groups = computed(() => {
  const map = new Map<string, Row[]>();
  for (const row of filtered.value) {
    const group = row.spec?.group ?? "Other";
    const list = map.get(group) ?? [];
    list.push(row);
    map.set(group, list);
  }
  return groupOrder.value
    .filter((g) => map.has(g))
    .map((g) => ({ name: g, rows: map.get(g) ?? [] }));
});

function isInvalid(row: Row): boolean {
  const value = row.line.value ?? "";
  return row.spec?.type === "int" && value !== "" && !/^-?\d+$/.test(value);
}

const invalidCount = computed(() => rows.value.filter(isInvalid).length);
const dirty = computed(() => !!doc.value && JSON.stringify(doc.value) !== snapshot.value);

function boolOptions(row: Row): string[] {
  const value = row.line.value ?? "";
  return value === "true" || value === "false" ? ["true", "false"] : ["true", "false", value];
}

async function load() {
  if (!props.instanceId) return;
  loading.value = true;
  error.value = "";
  try {
    if (!schema.value.length) {
      schema.value = (await ConfigService.PropertySchema()) ?? [];
    }
    const next = await ConfigService.ServerProperties(props.instanceId);
    if (!next.lines) next.lines = [];
    if (!next.lineEnding) next.lineEnding = "\n";
    doc.value = next;
    snapshot.value = JSON.stringify(next);
  } catch (e) {
    error.value = errorMessage(e);
  } finally {
    loading.value = false;
  }
}

async function save() {
  if (!doc.value || invalidCount.value) return;
  saving.value = true;
  try {
    await ConfigService.SaveServerProperties(props.instanceId, doc.value);
    toast("server.properties saved", "success");
    await load();
  } catch (e) {
    toast(errorMessage(e), "error");
  } finally {
    saving.value = false;
  }
}

function removeRow(row: Row) {
  if (!doc.value?.lines || row.spec?.managed) return;
  doc.value.lines.splice(row.index, 1);
}

function addProperty() {
  const key = newKey.value.trim();
  if (!key || !doc.value) return;
  if (/[\s=:\\]/.test(key) || key.startsWith("#") || key.startsWith("!")) {
    toast(
      "A key cannot contain whitespace, '=', ':' or a backslash, or start with '#' or '!'",
      "error",
    );
    return;
  }
  if (rows.value.some((r) => r.line.key === key)) {
    toast(`${key} already exists`, "error");
    return;
  }
  if (!doc.value.lines) doc.value.lines = [];
  doc.value.lines.push({ kind: "entry", key, value: newValue.value, raw: "" });
  newKey.value = "";
  newValue.value = "";
  search.value = "";
}

// v-model on a number input casts to a JS number, but PropertyLine.Value is a
// string in the Go API. Keep the edited value as text.
function onIntInput(row: Row, event: Event) {
  row.line.value = (event.target as HTMLInputElement).value;
}

async function confirmDiscard(): Promise<boolean> {
  if (!dirty.value) return true;
  const result = await confirmAction({
    title: "Discard unsaved changes?",
    message: "server.properties has changes that have not been saved.",
    confirmLabel: "Discard",
    danger: true,
  });
  return result.ok;
}

let unregisterGuard: (() => void) | null = null;

watch(() => props.instanceId, load);
onMounted(() => {
  load();
  unregisterGuard = registerGuard(confirmDiscard);
});
onUnmounted(() => unregisterGuard?.());
</script>

<template>
  <div class="props">
    <div v-if="running" class="banner-warn">
      <Icon name="alert" :size="14" />
      The server is running. Changes take effect after a restart.
    </div>

    <div class="toolbar">
      <div class="search search-box">
        <Icon name="search" :size="14" />
        <input v-model="search" placeholder="Search properties…" aria-label="Search properties" />
      </div>
      <span v-if="dirty" class="badge warn">unsaved</span>
      <button class="btn sm" :disabled="!dirty || saving" @click="load">Discard</button>
      <button
        class="btn primary sm"
        :disabled="!dirty || saving || invalidCount > 0"
        @click="save"
      >
        <span v-if="saving" class="spinner" />
        <Icon v-else name="save" :size="13" />
        Save
      </button>
    </div>

    <div v-if="error" class="error-box">{{ error }}</div>
    <div v-else-if="loading && !doc" class="muted small loading">
      <span class="spinner" /> Loading…
    </div>
    <div v-else-if="!groups.length" class="empty-state">
      <Icon name="settings" :size="20" />
      <strong>No matching properties</strong>
      <span>Clear the search or add a property below.</span>
    </div>

    <div class="groups">
      <section v-for="g in groups" :key="g.name" class="group card">
        <header class="group-head">
          <h3>{{ g.name }}</h3>
          <span class="muted tiny">{{ g.rows.length }}</span>
        </header>
        <div
          v-for="row in g.rows"
          :key="row.index"
          class="prop-row"
          :class="{ managed: row.spec?.managed }"
        >
          <div class="prop-key">
            <div class="key-line">
              <code>{{ row.line.key }}</code>
              <span v-if="row.spec?.managed" class="badge info">
                <Icon name="lock" :size="9" /> managed
              </span>
            </div>
            <p v-if="row.spec?.description" class="muted tiny">{{ row.spec.description }}</p>
            <p v-if="isInvalid(row)" class="danger-text tiny">Must be a whole number.</p>
          </div>

          <div class="prop-value">
            <select
              v-if="row.spec?.type === 'bool'"
              v-model="row.line.value"
              :disabled="row.spec?.managed"
            >
              <option v-for="o in boolOptions(row)" :key="o" :value="o">{{ o }}</option>
            </select>
            <select
              v-else-if="row.spec?.type === 'enum'"
              v-model="row.line.value"
              :disabled="row.spec?.managed"
            >
              <option v-for="o in row.spec.options ?? []" :key="o" :value="o">{{ o }}</option>
            </select>
            <input
              v-else-if="row.spec?.type === 'int'"
              :value="row.line.value"
              type="number"
              :disabled="row.spec?.managed"
              @input="onIntInput(row, $event)"
            />
            <input v-else v-model="row.line.value" :disabled="row.spec?.managed" />
          </div>

          <button
            class="btn ghost xs remove"
            :disabled="row.spec?.managed"
            title="Remove property"
            @click="removeRow(row)"
          >
            <Icon name="trash" :size="12" />
          </button>
        </div>
      </section>

      <section class="group card">
        <header class="group-head">
          <h3>Add property</h3>
        </header>
        <div class="add-row">
          <input v-model="newKey" placeholder="key" @keyup.enter="addProperty" />
          <input v-model="newValue" placeholder="value" @keyup.enter="addProperty" />
          <button class="btn sm" :disabled="!newKey.trim()" @click="addProperty">
            <Icon name="plus" :size="12" /> Add
          </button>
        </div>
      </section>
    </div>
  </div>
</template>

<style scoped>
.props {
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
  position: sticky;
  top: 0;
  z-index: 2;
  padding: 0.3rem 0;
  background: var(--bg);
}
.search {
  flex: 1;
  min-width: 180px;
  max-width: 360px;
}
.groups {
  display: flex;
  flex-direction: column;
  gap: 0.7rem;
}
.group {
  overflow: hidden;
}
.group-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 0.6rem 0.85rem;
  border-bottom: 1px solid var(--border);
  background: var(--panel-2);
}
.group-head h3 {
  font-size: 0.82rem;
  font-weight: 600;
  letter-spacing: 0.02em;
  text-transform: uppercase;
  color: var(--text-dim);
}
.prop-row {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(140px, 220px) auto;
  align-items: center;
  gap: 0.75rem;
  padding: 0.55rem 0.85rem;
  border-bottom: 1px solid var(--border);
}
.prop-row:last-child {
  border-bottom: none;
}
.prop-row.managed {
  background: rgba(98, 168, 255, 0.03);
}
.prop-key {
  min-width: 0;
}
.key-line {
  display: flex;
  align-items: center;
  gap: 0.45rem;
}
.key-line code {
  font-family: var(--mono);
  font-size: 0.8rem;
  color: var(--text);
}
.prop-key p {
  margin-top: 0.15rem;
}
.prop-value input,
.prop-value select {
  width: 100%;
  padding: 0.3rem 0.5rem;
  font-size: 0.82rem;
}
.add-row {
  display: grid;
  grid-template-columns: minmax(120px, 1fr) minmax(120px, 1fr) auto;
  gap: 0.5rem;
  padding: 0.7rem 0.85rem;
}
@media (max-width: 700px) {
  .prop-row {
    grid-template-columns: minmax(0, 1fr) auto;
  }
  .prop-value {
    grid-column: 1 / -1;
    grid-row: 2;
  }
  .add-row {
    grid-template-columns: 1fr;
  }
}
</style>
