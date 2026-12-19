<script setup lang="ts">
import { computed, onMounted, ref, watch } from "vue";
import { BackupService, InstanceService, errorMessage } from "../lib/api";
import type { Backup } from "../lib/api";
import { formatBytes, formatDate, timeAgo } from "../lib/format";
import { refreshInstances, useInstanceStore } from "../lib/store";
import { confirmAction } from "../lib/confirm";
import { toast } from "../lib/toast";
import Icon from "./Icon.vue";
import Modal from "./Modal.vue";
import TaskProgress from "./TaskProgress.vue";

const props = defineProps<{ instanceId: string }>();
const store = useInstanceStore();

const backups = ref<Backup[]>([]);
const crashes = ref<string[]>([]);
const intervalHours = ref(0);
const keep = ref(10);
const loading = ref(false);
const busy = ref("");
const error = ref("");

const crashOpen = ref(false);
const crashPath = ref("");
const crashContent = ref("");
const crashLoading = ref(false);

const instance = computed(() => store.instances.find((i) => i.ID === props.instanceId));
const savedInterval = computed(() => instance.value?.BackupIntervalHours ?? 0);
const savedKeep = computed(() => instance.value?.BackupKeep ?? 10);

async function load() {
  if (!props.instanceId) return;
  loading.value = true;
  error.value = "";
  try {
    backups.value = (await BackupService.List(props.instanceId)) ?? [];
    crashes.value = (await InstanceService.CrashReports(props.instanceId)) ?? [];
    intervalHours.value = instance.value?.BackupIntervalHours ?? 0;
    keep.value = instance.value?.BackupKeep ?? 10;
  } catch (e) {
    error.value = errorMessage(e);
  } finally {
    loading.value = false;
  }
}

async function createBackup() {
  busy.value = "create";
  try {
    const b = await BackupService.Create(props.instanceId);
    toast(`Backup created (${formatBytes(b.Size)})`, "success");
    await load();
  } catch (e) {
    toast(errorMessage(e), "error");
  } finally {
    busy.value = "";
  }
}

async function restore(b: Backup) {
  const r = await confirmAction({
    title: "Restore this backup?",
    message:
      "The server will be stopped and its world replaced with the backup contents. " +
      "A backup of the current world is taken first, so this can be undone.",
    detail: b.ID,
    confirmLabel: "Restore",
    danger: true,
  });
  if (!r.ok) return;
  busy.value = "restore:" + b.ID;
  try {
    await BackupService.Restore(props.instanceId, b.Path);
    toast("Backup restored", "success");
    // Restore may stop a running server and writes a pre-restore backup.
    await Promise.all([load(), refreshInstances(false)]);
  } catch (e) {
    toast(errorMessage(e), "error");
  } finally {
    busy.value = "";
  }
}

async function remove(b: Backup) {
  const r = await confirmAction({
    title: "Delete this backup?",
    message: "The backup file is removed permanently.",
    detail: b.ID,
    confirmLabel: "Delete",
    danger: true,
  });
  if (!r.ok) return;
  busy.value = "delete:" + b.ID;
  try {
    await BackupService.Delete(b.Path);
    toast("Backup deleted", "success");
    await load();
  } catch (e) {
    toast(errorMessage(e), "error");
  } finally {
    busy.value = "";
  }
}

async function saveInterval() {
  if (busy.value) return;
  // The input is free-form; keep the value inside the supported range.
  const hours = Math.max(0, Math.min(720, Math.round(intervalHours.value || 0)));
  intervalHours.value = hours;
  busy.value = "interval";
  try {
    await BackupService.SetBackupInterval(props.instanceId, hours);
    await refreshInstances(false);
    toast(
      hours > 0 ? `Automatic backups every ${hours}h` : "Automatic backups disabled",
      "success",
    );
  } catch (e) {
    toast(errorMessage(e), "error");
  } finally {
    busy.value = "";
  }
}

async function saveKeep() {
  if (busy.value) return;
  const count = Math.max(0, Math.min(500, Math.round(keep.value || 0)));
  keep.value = count;
  busy.value = "keep";
  try {
    await BackupService.SetBackupKeep(props.instanceId, count);
    await refreshInstances(false);
    toast(
      count > 0 ? `Keeping the newest ${count} backups` : "Keeping every backup",
      "success",
    );
    await load();
  } catch (e) {
    toast(errorMessage(e), "error");
  } finally {
    busy.value = "";
  }
}

async function viewCrash(path: string) {
  crashPath.value = path;
  crashContent.value = "";
  crashOpen.value = true;
  crashLoading.value = true;
  try {
    crashContent.value = await InstanceService.CrashReportContent(props.instanceId, path);
  } catch (e) {
    crashContent.value = errorMessage(e);
  } finally {
    crashLoading.value = false;
  }
}

function baseName(path: string): string {
  return path.split(/[\\/]/).pop() ?? path;
}

watch(() => props.instanceId, load);

onMounted(load);
</script>

<template>
  <div class="backups">
    <div class="section">
      <div class="spread">
        <h3>World backups</h3>
        <button class="btn primary xs" :disabled="!!busy" @click="createBackup">
          <span v-if="busy === 'create'" class="spinner" />
          <Icon v-else name="archive" :size="12" />
          Backup now
        </button>
      </div>

      <div class="interval-row">
        <label class="inline">
          <span class="muted small">Automatic backup every</span>
          <input v-model.number="intervalHours" type="number" min="0" max="720" class="hours" />
          <span class="muted small">hours (0 = off)</span>
        </label>
        <button
          class="btn xs"
          :disabled="busy === 'interval' || intervalHours === savedInterval"
          @click="saveInterval"
        >
          <span v-if="busy === 'interval'" class="spinner" />
          Save
        </button>
      </div>

      <div class="interval-row">
        <label class="inline">
          <span class="muted small">Keep the last</span>
          <input v-model.number="keep" type="number" min="0" max="500" class="hours" />
          <span class="muted small">backups (0 = keep all)</span>
        </label>
        <button class="btn xs" :disabled="busy === 'keep' || keep === savedKeep" @click="saveKeep">
          <span v-if="busy === 'keep'" class="spinner" />
          Save
        </button>
      </div>

      <TaskProgress
        :kinds="['backup-create', 'backup-restore']"
        :instance-id="instanceId"
      />

      <div v-if="loading && !backups.length" class="muted small loading">
        <span class="spinner" /> Loading backups…
      </div>
      <ul v-else-if="backups.length" class="backup-list">
        <li v-for="b in backups" :key="b.ID">
          <div class="backup-info">
            <span class="mono backup-name">{{ b.ID }}</span>
            <span class="muted tiny">
              {{ formatBytes(b.Size) }} · {{ formatDate(b.CreatedAt) }} ({{ timeAgo(b.CreatedAt) }})
            </span>
          </div>
          <div class="row">
            <button class="btn xs" :disabled="!!busy" @click="restore(b)">
              <span v-if="busy === 'restore:' + b.ID" class="spinner" />
              Restore
            </button>
            <button class="btn xs danger" :disabled="!!busy" @click="remove(b)">
              <span v-if="busy === 'delete:' + b.ID" class="spinner" />
              Delete
            </button>
          </div>
        </li>
      </ul>
      <div v-else class="empty-state small">
        <strong>No backups yet</strong>
        <span>Create one with “Backup now” or enable scheduled backups.</span>
      </div>
    </div>

    <div class="section">
      <h3>Crash reports</h3>
      <ul v-if="crashes.length" class="crash-list">
        <li v-for="c in crashes" :key="c">
          <span class="mono tiny truncate" :title="c">{{ baseName(c) }}</span>
          <button class="btn xs" @click="viewCrash(c)">View</button>
        </li>
      </ul>
      <div v-else class="muted small">No crash reports. That's a good thing.</div>
    </div>

    <div v-if="error" class="error-box">{{ error }}</div>

    <Modal v-if="crashOpen" :title="baseName(crashPath)" wide @close="crashOpen = false">
      <div v-if="crashLoading" class="muted small loading">
        <span class="spinner" /> Loading crash report…
      </div>
      <pre v-else class="crash-content">{{ crashContent }}</pre>
    </Modal>
  </div>
</template>

<style scoped>
.backups {
  display: flex;
  flex-direction: column;
  gap: 1rem;
}
.section h3 {
  font-size: 0.85rem;
  font-weight: 600;
}
.interval-row {
  display: flex;
  align-items: center;
  gap: 0.6rem;
  flex-wrap: wrap;
  margin: 0.6rem 0 0.8rem;
}
.inline {
  display: flex;
  align-items: center;
  gap: 0.4rem;
}
.hours {
  width: 70px;
}
.backup-list {
  list-style: none;
  margin: 0;
  padding: 0;
}
.backup-list li {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 0.6rem;
  padding: 0.5rem 0;
  border-top: 1px solid var(--border);
}
.backup-info {
  display: flex;
  flex-direction: column;
  gap: 0.1rem;
  min-width: 0;
}
.backup-name {
  font-size: 0.78rem;
}
.crash-list {
  list-style: none;
  margin: 0.5rem 0 0;
  padding: 0;
}
.crash-list li {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 0.6rem;
  padding: 0.4rem 0;
  border-top: 1px solid var(--border);
}
.crash-content {
  margin: 0;
  max-height: 55vh;
  overflow: auto;
  font-family: var(--mono);
  font-size: 11.5px;
  line-height: 1.5;
  white-space: pre-wrap;
  color: var(--text-dim);
  user-select: text;
}
</style>
