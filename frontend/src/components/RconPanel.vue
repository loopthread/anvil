<script setup lang="ts">
import { computed, ref } from "vue";
import { InstanceService, errorMessage } from "../lib/api";
import { isRunning } from "../lib/store";
import Icon from "./Icon.vue";

const props = defineProps<{ instanceId: string }>();

interface Exchange {
  id: number;
  command: string;
  output: string;
  failed?: boolean;
}

const command = ref("");
const broadcast = ref("");
const exchanges = ref<Exchange[]>([]);
const busy = ref(false);
const history = ref<string[]>([]);
const historyIndex = ref(-1);
let seq = 0;

const running = computed(() => isRunning(props.instanceId));

const quick = [
  { label: "Players", cmd: "list" },
  { label: "Save all", cmd: "save-all" },
  { label: "Whitelist list", cmd: "whitelist list" },
  { label: "Time: day", cmd: "time set day" },
  { label: "Weather: clear", cmd: "weather clear" },
];

async function run(cmd: string) {
  const c = cmd.trim();
  if (!c || !running.value) return;
  busy.value = true;
  try {
    const out = await InstanceService.RCONCommand(props.instanceId, c);
    exchanges.value.unshift({ id: ++seq, command: c, output: out || "(no response)" });
    history.value.unshift(c);
    historyIndex.value = -1;
  } catch (e) {
    exchanges.value.unshift({
      id: ++seq,
      command: c,
      output: errorMessage(e),
      failed: true,
    });
  } finally {
    busy.value = false;
    command.value = "";
  }
}

async function say() {
  const msg = broadcast.value.trim();
  if (!msg || !running.value) return;
  try {
    await InstanceService.Say(props.instanceId, msg);
    exchanges.value.unshift({ id: ++seq, command: `say ${msg}`, output: "Broadcast sent." });
    broadcast.value = "";
  } catch (e) {
    exchanges.value.unshift({
      id: ++seq,
      command: `say ${msg}`,
      output: errorMessage(e),
      failed: true,
    });
  }
}

async function saveAll() {
  try {
    await InstanceService.SaveAll(props.instanceId);
    exchanges.value.unshift({ id: ++seq, command: "save-all", output: "World saved." });
  } catch (e) {
    exchanges.value.unshift({ id: ++seq, command: "save-all", output: errorMessage(e), failed: true });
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
</script>

<template>
  <div class="rcon">
    <div v-if="!running" class="hint">Start the server to use RCON commands.</div>

    <form class="cmd-row" @submit.prevent="run(command)">
      <span class="prompt mono">/</span>
      <input
        v-model="command"
        :disabled="!running"
        placeholder="RCON command… (↑/↓ history)"
        @keydown.up.prevent="historyPrev"
        @keydown.down.prevent="historyNext"
      />
      <button class="btn primary sm" type="submit" :disabled="!running || busy || !command.trim()">
        <Icon name="zap" :size="13" /> Run
      </button>
    </form>

    <div class="row wrap quick">
      <button
        v-for="q in quick"
        :key="q.cmd"
        class="btn xs"
        :disabled="!running || busy"
        @click="run(q.cmd)"
      >
        {{ q.label }}
      </button>
      <button class="btn xs" :disabled="!running || busy" @click="saveAll">Save world</button>
    </div>

    <form class="cmd-row" @submit.prevent="say">
      <input
        v-model="broadcast"
        :disabled="!running"
        placeholder="Broadcast a message to all players…"
      />
      <button class="btn sm" type="submit" :disabled="!running || !broadcast.trim()">
        <Icon name="send" :size="13" /> Say
      </button>
    </form>

    <div class="transcript">
      <div v-if="!exchanges.length" class="muted small transcript-empty">
        Responses appear here, newest first.
      </div>
      <div v-for="x in exchanges" :key="x.id" class="exchange" :class="{ failed: x.failed }">
        <div class="exchange-cmd mono">&gt; {{ x.command }}</div>
        <pre class="exchange-out">{{ x.output }}</pre>
      </div>
    </div>
  </div>
</template>

<style scoped>
.rcon {
  display: flex;
  flex-direction: column;
  gap: 0.6rem;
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
.quick {
  gap: 0.35rem;
}
.transcript {
  display: flex;
  flex-direction: column;
  gap: 0.5rem;
  max-height: 380px;
  overflow: auto;
}
.transcript-empty {
  padding: 0.5rem 0;
}
.exchange {
  border: 1px solid var(--border);
  border-radius: 8px;
  background: var(--bg-soft);
  padding: 0.5rem 0.6rem;
}
.exchange.failed {
  border-color: rgba(255, 107, 107, 0.35);
}
.exchange-cmd {
  font-size: 11.5px;
  color: var(--primary);
  margin-bottom: 0.25rem;
}
.exchange-out {
  margin: 0;
  font-family: var(--mono);
  font-size: 11.5px;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  color: var(--text-dim);
  user-select: text;
}
.exchange.failed .exchange-out {
  color: var(--danger);
}
</style>
