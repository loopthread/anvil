<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from "vue";
import { InstanceService, errorMessage } from "../lib/api";
import { logLevel } from "../lib/format";
import { isRunning } from "../lib/store";
import Icon from "./Icon.vue";

const props = defineProps<{ instanceId: string }>();

const lines = ref<string[]>([]);
const query = ref("");
const level = ref<"all" | "info" | "warn" | "error">("all");
const paused = ref(false);
const autoscroll = ref(true);
const command = ref("");
const error = ref("");
const logEl = ref<HTMLElement | null>(null);
const history = ref<string[]>([]);
const historyIndex = ref(-1);

// The backend returns a sliding window of the tail, so keep the full local
// history and only append lines that were not in the previous window.
const MAX_LINES = 2000;
const lastWindow = ref<string[]>([]);
let lastQuery = "";
let timer: number | undefined;
let queryTimer: number | undefined;
let pollBusy = false;

const running = computed(() => isRunning(props.instanceId));

const visible = computed(() => {
  if (level.value === "all") return lines.value;
  return lines.value.filter((l) => logLevel(l) === level.value);
});

/** Lines in `next` that come after the previous poll window. */
function newLines(prev: string[], next: string[]): string[] {
  if (!prev.length || !next.length) return next;
  // Find where the new window starts inside the previous one (largest overlap).
  const max = Math.min(prev.length, next.length);
  for (let k = prev.length - max; k < prev.length; k++) {
    if (prev[k] !== next[0]) continue;
    const overlap = prev.length - k;
    if (overlap > next.length) continue;
    let match = true;
    for (let i = 1; i < overlap; i++) {
      if (prev[k + i] !== next[i]) {
        match = false;
        break;
      }
    }
    if (match) return next.slice(overlap);
  }
  // No overlap: the log was rotated or truncated, keep the new window.
  return next;
}

async function poll() {
  if (paused.value || !props.instanceId || pollBusy) return;
  pollBusy = true;
  try {
    const q = query.value.trim();
    const out = q
      ? await InstanceService.LogsFiltered(props.instanceId, q, 500)
      : await InstanceService.Logs(props.instanceId, 500);
    if (out) {
      if (q !== lastQuery) {
        // A different filter is a different stream: start over.
        lastQuery = q;
        lastWindow.value = out;
        lines.value = out;
      } else if (!out.length && lastWindow.value.length) {
        // The log source was reset (server restarted).
        lastWindow.value = out;
        lines.value = [];
      } else {
        const fresh = newLines(lastWindow.value, out);
        lastWindow.value = out;
        if (fresh.length) {
          lines.value.push(...fresh);
          if (lines.value.length > MAX_LINES) {
            lines.value.splice(0, lines.value.length - MAX_LINES);
          }
        }
      }
    }
    error.value = "";
  } catch (e) {
    error.value = errorMessage(e);
  } finally {
    pollBusy = false;
  }
}

async function send() {
  const cmd = command.value.trim();
  if (!cmd || !running.value) return;
  try {
    await InstanceService.SendCommand(props.instanceId, cmd);
    history.value.unshift(cmd);
    historyIndex.value = -1;
    command.value = "";
    await poll();
  } catch (e) {
    error.value = errorMessage(e);
  }
}

function historyPrev() {
  if (!history.value.length) return;
  historyIndex.value = Math.min(historyIndex.value + 1, history.value.length - 1);
  command.value = history.value[historyIndex.value];
}

function historyNext() {
  if (historyIndex.value <= 0) {
    historyIndex.value = -1;
    command.value = "";
    return;
  }
  historyIndex.value--;
  command.value = history.value[historyIndex.value];
}

function clearView() {
  lines.value = [];
}

function scrollToBottom() {
  nextTick(() => {
    if (logEl.value) logEl.value.scrollTop = logEl.value.scrollHeight;
  });
}

function onScroll() {
  const el = logEl.value;
  if (!el) return;
  const atBottom = el.scrollHeight - el.scrollTop - el.clientHeight < 24;
  // Follow the user's intent: scrolling up pauses autoscroll, returning to the
  // bottom resumes it.
  if (autoscroll.value !== atBottom) autoscroll.value = atBottom;
}

watch(
  () => props.instanceId,
  () => {
    lines.value = [];
    lastWindow.value = [];
    lastQuery = "";
    error.value = "";
    poll();
  },
);

// Debounce the log filter so typing does not hammer the backend.
watch(query, () => {
  if (queryTimer) window.clearTimeout(queryTimer);
  queryTimer = window.setTimeout(() => void poll(), 250);
});

watch(
  () => `${visible.value.length}:${visible.value[visible.value.length - 1] ?? ""}`,
  () => {
    if (autoscroll.value) scrollToBottom();
  },
);

onMounted(() => {
  poll().then(scrollToBottom);
  timer = window.setInterval(poll, 1500);
});

onUnmounted(() => {
  if (timer) window.clearInterval(timer);
  if (queryTimer) window.clearTimeout(queryTimer);
});
</script>

<template>
  <div class="console-wrap">
    <div class="toolbar">
      <div class="search">
        <Icon name="search" :size="14" />
        <input v-model="query" placeholder="Filter logs…" aria-label="Filter logs" />
      </div>
      <select v-model="level" aria-label="Log level">
        <option value="all">All levels</option>
        <option value="info">Info</option>
        <option value="warn">Warnings</option>
        <option value="error">Errors</option>
      </select>
      <button class="btn xs ghost" @click="paused = !paused">
        <Icon :name="paused ? 'play' : 'pause'" :size="12" />
        {{ paused ? "Resume" : "Pause" }}
      </button>
      <span v-if="paused" class="badge warn tiny">paused</span>
      <button
        class="btn xs ghost"
        :class="{ active: autoscroll }"
        :aria-pressed="autoscroll"
        @click="autoscroll = !autoscroll"
      >
        Autoscroll
      </button>
      <button class="btn xs ghost" @click="clearView">Clear</button>
      <span class="tiny muted count">{{ visible.length }} lines</span>
    </div>

    <div ref="logEl" class="console" @scroll="onScroll">
      <div v-if="!visible.length" class="console-empty muted">
        {{ lines.length ? "No lines match the current filter." : "No output yet." }}
      </div>
      <div v-for="(l, i) in visible" :key="i" class="log-line" :class="logLevel(l)">{{ l }}</div>
    </div>

    <form class="cmd-row" @submit.prevent="send">
      <span class="prompt mono">&gt;</span>
      <input
        v-model="command"
        :disabled="!running"
        aria-label="Server command"
        placeholder="Send a server command… (↑/↓ history)"
        @keydown.up.prevent="historyPrev"
        @keydown.down.prevent="historyNext"
      />
      <button class="btn primary sm" type="submit" :disabled="!running || !command.trim()">
        <Icon name="send" :size="13" /> Send
      </button>
    </form>

    <div v-if="!running" class="hint">The server is stopped. Start it to send commands.</div>
    <div v-if="error" class="error-box">{{ error }}</div>
  </div>
</template>

<style scoped>
.console-wrap {
  display: flex;
  flex-direction: column;
  gap: 0.6rem;
  min-height: 0;
}
.toolbar {
  display: flex;
  align-items: center;
  gap: 0.45rem;
  flex-wrap: wrap;
}
.search {
  display: flex;
  align-items: center;
  gap: 0.4rem;
  flex: 1;
  min-width: 160px;
  padding-left: 0.55rem;
  background: var(--bg-soft);
  border: 1px solid var(--border);
  border-radius: 8px;
  color: var(--muted);
}
.search:focus-within {
  border-color: var(--primary);
}
.search input {
  flex: 1;
  border: none;
  background: transparent;
  box-shadow: none;
  padding-left: 0;
}
.search input:focus {
  box-shadow: none;
}
.btn.active {
  border-color: var(--primary);
  color: var(--primary);
}
.count {
  margin-left: auto;
  font-variant-numeric: tabular-nums;
}
.console {
  height: 320px;
  overflow: auto;
  padding: 0.6rem 0.7rem;
  background: #05070b;
  border: 1px solid var(--border);
  border-radius: 9px;
  font-family: var(--mono);
  font-size: 11.5px;
  line-height: 1.5;
  user-select: text;
}
.console-empty {
  padding: 0.5rem 0;
}
.log-line {
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  color: #9aa3b8;
}
.log-line.info {
  color: #b9c4d8;
}
.log-line.warn {
  color: var(--warn);
}
.log-line.error {
  color: #ff8a8a;
}
.cmd-row {
  display: flex;
  align-items: center;
  gap: 0.5rem;
}
.cmd-row input {
  flex: 1;
  font-family: var(--mono);
  font-size: 12px;
}
.prompt {
  color: var(--primary);
  font-weight: 700;
}
</style>
