<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { isRunning, refreshInstances, useInstanceStore } from "../lib/store";
import { canNavigate } from "../lib/guards";
import type { Instance } from "../lib/api";
import StatusBadge from "../components/StatusBadge.vue";
import Icon from "../components/Icon.vue";
import InstanceDetail from "../components/InstanceDetail.vue";
import CreateInstanceModal from "../components/CreateInstanceModal.vue";

const store = useInstanceStore();
const search = ref("");
const showCreate = ref(false);

const props = defineProps<{ createRequested?: boolean }>();
const emit = defineEmits<{ "create-consumed": [] }>();

watch(
  () => props.createRequested,
  (requested) => {
    if (!requested) return;
    showCreate.value = true;
    emit("create-consumed");
  },
  { immediate: true },
);

const filtered = computed(() => {
  const q = search.value.trim().toLowerCase();
  if (!q) return store.instances;
  return store.instances.filter(
    (i) =>
      i.Name.toLowerCase().includes(q) ||
      i.ID.toLowerCase().includes(q) ||
      i.MCVersion.toLowerCase().includes(q) ||
      i.Loader.toLowerCase().includes(q) ||
      (i.ModpackName ?? "").toLowerCase().includes(q),
  );
});

const selected = computed(
  () => store.instances.find((i) => i.ID === store.selectedId) ?? null,
);

function created(instance: Instance) {
  showCreate.value = false;
  search.value = "";
  store.selectedId = instance.ID;
  refreshInstances(false);
}

async function select(id: string) {
  if (id === store.selectedId) return;
  if (!(await canNavigate())) return;
  store.selectedId = id;
}

watch(
  () => store.instances,
  (list) => {
    if (!store.selectedId && list.length) store.selectedId = list[0].ID;
  },
  { immediate: true },
);
</script>

<template>
  <div class="instances">
    <div v-if="!store.loading && !store.instances.length" class="empty-state instances-empty">
      <Icon name="server" :size="22" />
      <strong>No instances yet</strong>
      <span>Create your first Minecraft server to get started.</span>
      <button class="btn primary sm" @click="showCreate = true">
        <Icon name="plus" :size="12" /> New instance
      </button>
    </div>

    <template v-else>
      <div class="list-toolbar">
        <div class="search search-box">
          <Icon name="search" :size="14" />
          <input v-model="search" placeholder="Search instances…" aria-label="Search instances" />
        </div>
        <button class="btn primary sm" @click="showCreate = true">
          <Icon name="plus" :size="13" /> New instance
        </button>
      </div>

      <div class="layout">
        <aside class="list-pane card">
          <div v-if="store.loading && !store.instances.length" class="pane-empty muted small loading">
            <span class="spinner" /> Loading…
          </div>
          <div v-else-if="!filtered.length" class="pane-empty muted small">
            {{ store.instances.length ? "No matches." : "No instances yet." }}
          </div>
          <ul v-else class="inst-list">
            <li v-for="i in filtered" :key="i.ID" :class="{ sel: i.ID === store.selectedId }">
              <button
                type="button"
                class="inst-item"
                :aria-current="i.ID === store.selectedId ? 'true' : undefined"
                @click="select(i.ID)"
              >
                <div class="inst-row">
                  <strong class="truncate">{{ i.Name }}</strong>
                  <StatusBadge :running="isRunning(i.ID)" />
                </div>
                <div class="inst-sub">MC {{ i.MCVersion }} · {{ i.Loader }} · port {{ i.Port }}</div>
                <div v-if="i.ModpackName || i.ModpackID" class="inst-sub pack-sub">
                  <Icon name="package" :size="10" />
                  {{ i.ModpackName || "Modpack" }}
                  <template v-if="i.ModpackVersionName"> {{ i.ModpackVersionName }}</template>
                </div>
              </button>
            </li>
          </ul>
        </aside>

        <section class="detail-pane">
          <InstanceDetail v-if="selected" :key="selected.ID" :instance="selected" />
          <div v-else class="empty-state detail-empty">
            <Icon name="server" :size="22" />
            <strong>No instance selected</strong>
            <span>Pick an instance on the left or create a new one.</span>
          </div>
        </section>
      </div>
    </template>

    <CreateInstanceModal v-if="showCreate" @created="created" @close="showCreate = false" />
  </div>
</template>

<style scoped>
.instances {
  display: flex;
  flex-direction: column;
  gap: 0.8rem;
  height: 100%;
  min-height: 0;
}
.instances-empty {
  flex: 1;
}
.list-toolbar {
  display: flex;
  align-items: center;
  gap: 0.5rem;
}
.search {
  flex: 1;
  max-width: 340px;
}
.layout {
  display: grid;
  grid-template-columns: 262px minmax(0, 1fr);
  grid-template-rows: minmax(0, 1fr);
  gap: 0.9rem;
  align-items: stretch;
  flex: 1;
  min-height: 0;
}
.list-pane {
  overflow: auto;
  min-height: 0;
  padding: 0.35rem;
}
.pane-empty {
  padding: 1rem 0.7rem;
}
.inst-list {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: 0.2rem;
}
.inst-list li {
  padding: 0.55rem 0.6rem;
  border: 1px solid transparent;
  border-radius: 8px;
  transition: background 0.12s, border-color 0.12s;
}
.inst-list li:hover,
.inst-list li:has(.inst-item:focus-visible) {
  background: var(--panel-2);
}
.inst-list li.sel {
  background: var(--panel-2);
  border-color: var(--border-strong);
}
.inst-item {
  all: unset;
  display: block;
  width: 100%;
  cursor: pointer;
}
.inst-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 0.4rem;
  min-width: 0;
}
.inst-row strong {
  font-size: 0.84rem;
  font-weight: 600;
}
.inst-sub {
  margin-top: 0.15rem;
  color: var(--muted);
  font-size: 0.72rem;
}
.pack-sub {
  display: flex;
  align-items: center;
  gap: 0.25rem;
  color: var(--text-dim);
  min-width: 0;
}
.detail-pane {
  min-width: 0;
  min-height: 0;
  display: flex;
  flex-direction: column;
}
.detail-empty {
  min-height: 240px;
}
@media (max-width: 900px) {
  .instances {
    height: auto;
  }
  .layout {
    grid-template-columns: 1fr;
    grid-template-rows: auto auto;
    align-items: start;
    flex: none;
  }
  .list-pane {
    max-height: 220px;
  }
}
</style>
