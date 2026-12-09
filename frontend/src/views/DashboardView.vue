<script setup lang="ts">
import { computed, ref } from "vue";
import { errorMessage } from "../lib/api";
import { formatBytes, formatDuration } from "../lib/format";
import {
  INSTANCE_ACTION_LABEL,
  controlInstance,
  isRunning,
  runningCount,
  statsOf,
  statusOf,
  useInstanceStore,
} from "../lib/store";
import type { InstanceAction } from "../lib/store";
import { toast } from "../lib/toast";
import StatusBadge from "../components/StatusBadge.vue";
import Icon from "../components/Icon.vue";

const emit = defineEmits<{ "open-instance": [id: string]; "goto-instances": [] }>();

const store = useInstanceStore();
const busy = ref<Record<string, string>>({});

const stoppedCount = computed(() => store.instances.length - runningCount.value);
const modpackCount = computed(
  () => store.instances.filter((i) => i.ModpackID || i.ModpackName).length,
);

async function act(id: string, kind: InstanceAction) {
  busy.value[id] = kind;
  try {
    await controlInstance(id, kind);
    toast(INSTANCE_ACTION_LABEL[kind], "success");
  } catch (e) {
    toast(errorMessage(e), "error");
  } finally {
    delete busy.value[id];
  }
}
</script>

<template>
  <div class="dashboard">
    <div class="stats-row">
      <div class="stat">
        <span class="stat-icon"><Icon name="server" :size="16" /></span>
        <div>
          <div class="stat-value">{{ store.instances.length }}</div>
          <div class="stat-label">Instances</div>
        </div>
      </div>
      <div class="stat">
        <span class="stat-icon on"><Icon name="play" :size="16" /></span>
        <div>
          <div class="stat-value">{{ runningCount }}</div>
          <div class="stat-label">Running</div>
        </div>
      </div>
      <div class="stat">
        <span class="stat-icon off"><Icon name="stop" :size="16" /></span>
        <div>
          <div class="stat-value">{{ stoppedCount }}</div>
          <div class="stat-label">Stopped</div>
        </div>
      </div>
      <div class="stat">
        <span class="stat-icon"><Icon name="package" :size="16" /></span>
        <div>
          <div class="stat-value">{{ modpackCount }}</div>
          <div class="stat-label">Modpacks</div>
        </div>
      </div>
    </div>

    <div class="section-head">
      <h2>Instances</h2>
      <button class="btn sm" @click="emit('goto-instances')">
        <Icon name="plus" :size="12" /> New instance
      </button>
    </div>

    <div v-if="store.loading && !store.instances.length" class="muted small loading">
      <span class="spinner" /> Loading instances…
    </div>

    <div v-else-if="store.instances.length" class="grid">
      <article
        v-for="i in store.instances"
        :key="i.ID"
        class="inst-card"
        :class="{ running: isRunning(i.ID) }"
        @click="emit('open-instance', i.ID)"
      >
        <div class="inst-head">
          <button class="inst-name truncate" @click.stop="emit('open-instance', i.ID)">
            {{ i.Name }}
          </button>
          <StatusBadge :running="isRunning(i.ID)" />
        </div>
        <div class="inst-meta">MC {{ i.MCVersion }} · {{ i.Loader }} · port {{ i.Port }}</div>
        <div v-if="i.ModpackName || i.ModpackID" class="inst-meta pack-meta">
          {{ i.ModpackName || "Modpack" }}
          <template v-if="i.ModpackVersionName"> {{ i.ModpackVersionName }}</template>
        </div>
        <div v-if="isRunning(i.ID)" class="inst-stats">
          <span>{{ formatDuration(statusOf(i.ID).started_at) }}</span>
          <span>CPU {{ (statsOf(i.ID).cpu_percent ?? 0).toFixed(1) }}%</span>
          <span>RAM {{ formatBytes(statsOf(i.ID).rss_bytes) }}</span>
        </div>
        <div v-else class="inst-stats muted">Stopped</div>
        <div class="inst-actions" @click.stop>
          <button
            v-if="!isRunning(i.ID)"
            class="btn xs primary"
            :disabled="!!busy[i.ID]"
            @click="act(i.ID, 'start')"
          >
            <span v-if="busy[i.ID] === 'start'" class="spinner" />
            <Icon v-else name="play" :size="11" />
            Start
          </button>
          <button v-else class="btn xs" :disabled="!!busy[i.ID]" @click="act(i.ID, 'stop')">
            <span v-if="busy[i.ID] === 'stop'" class="spinner" />
            <Icon v-else name="stop" :size="11" /> Stop
          </button>
          <button
            class="btn xs ghost icon-sm"
            :disabled="!isRunning(i.ID) || !!busy[i.ID]"
            title="Restart"
            aria-label="Restart"
            @click="act(i.ID, 'restart')"
          >
            <span v-if="busy[i.ID] === 'restart'" class="spinner" />
            <Icon v-else name="restart" :size="12" />
          </button>
        </div>
      </article>
    </div>

    <div v-else class="empty-state">
      <Icon name="server" :size="22" />
      <strong>No instances yet</strong>
      <span>Create your first Minecraft server to get started.</span>
      <button class="btn primary sm" @click="emit('goto-instances')">
        <Icon name="plus" :size="12" /> Create instance
      </button>
    </div>
  </div>
</template>

<style scoped>
.dashboard {
  display: flex;
  flex-direction: column;
  gap: 1rem;
}
.stats-row {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(150px, 1fr));
  gap: 0.7rem;
}
.stat {
  display: flex;
  align-items: center;
  gap: 0.7rem;
  padding: 0.8rem 0.9rem;
  background: var(--panel);
  border: 1px solid var(--border);
  border-radius: var(--radius);
}
.stat-icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 32px;
  height: 32px;
  border-radius: 8px;
  background: var(--panel-2);
  color: var(--muted);
}
.stat-icon.on {
  color: var(--success);
  background: rgba(61, 220, 151, 0.1);
}
.stat-icon.off {
  color: var(--muted);
}
.stat-value {
  font-size: 1.35rem;
  font-weight: 700;
  line-height: 1.1;
  font-variant-numeric: tabular-nums;
}
.stat-label {
  color: var(--muted);
  font-size: 0.75rem;
}
.section-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 0.5rem;
  margin-top: 0.2rem;
}
.section-head h2 {
  font-size: 0.95rem;
  font-weight: 600;
}
.grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(260px, 1fr));
  gap: 0.7rem;
}
.inst-card {
  display: flex;
  flex-direction: column;
  gap: 0.35rem;
  padding: 0.85rem;
  background: var(--panel);
  border: 1px solid var(--border);
  border-radius: var(--radius);
  cursor: pointer;
  transition: border-color 0.15s, background 0.15s;
}
.inst-card:hover {
  border-color: var(--border-strong);
  background: var(--panel-2);
}
.inst-card.running {
  border-color: rgba(61, 220, 151, 0.3);
}
.inst-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 0.5rem;
  min-width: 0;
}
.inst-name {
  min-width: 0;
  padding: 0;
  background: transparent;
  border: none;
  color: var(--text);
  font-size: 0.875rem;
  font-weight: 600;
  text-align: left;
}
.inst-name:hover {
  color: var(--primary);
}
.inst-meta {
  color: var(--muted);
  font-size: 0.76rem;
}
.pack-meta {
  color: var(--text-dim);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.inst-stats {
  display: flex;
  gap: 0.7rem;
  flex-wrap: wrap;
  color: var(--text-dim);
  font-size: 0.72rem;
  font-variant-numeric: tabular-nums;
  min-height: 1.1em;
}
.inst-actions {
  display: flex;
  align-items: center;
  gap: 0.3rem;
  flex-wrap: wrap;
  margin-top: auto;
  padding-top: 0.4rem;
}
.btn.icon-sm {
  width: 24px;
  height: 24px;
  padding: 0;
}
</style>
