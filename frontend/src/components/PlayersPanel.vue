<script setup lang="ts">
import { computed, onMounted, ref, watch } from "vue";
import { InstanceService, errorMessage } from "../lib/api";
import type { PlayerList } from "../lib/api";
import type { MenuItem } from "../lib/menu";
import { isRunning, refreshInstances, useInstanceStore } from "../lib/store";
import { toast } from "../lib/toast";
import ActionMenu from "./ActionMenu.vue";
import Icon from "./Icon.vue";
import Modal from "./Modal.vue";

const props = defineProps<{ instanceId: string }>();

type PlayerAction =
  | "kick"
  | "ban"
  | "pardon"
  | "op"
  | "deop"
  | "whitelistAdd"
  | "whitelistRemove";

const players = ref<PlayerList | null>(null);
const loading = ref(false);
const busy = ref("");
const error = ref("");
const playerName = ref("");
const action = ref<PlayerAction>("kick");
const reason = ref("");
const whitelistOut = ref("");
const prompt = ref<{ player: string; action: "kick" | "ban"; reason: string } | null>(null);

const store = useInstanceStore();

const running = computed(() => isRunning(props.instanceId));
const instance = computed(() => store.instances.find((i) => i.ID === props.instanceId));
const rconEnabled = computed(() => instance.value?.RCONEnabled ?? true);
const online = computed(() => players.value?.players ?? []);
const needsReason = computed(() => action.value === "kick" || action.value === "ban");

async function loadPlayers() {
  if (!running.value || !rconEnabled.value) return;
  loading.value = true;
  error.value = "";
  try {
    players.value = await InstanceService.Players(props.instanceId);
  } catch (e) {
    error.value = errorMessage(e);
  } finally {
    loading.value = false;
  }
}

async function apply(act: PlayerAction, player: string, reasonText?: string) {
  if (busy.value) return;
  const name = player.trim();
  if (!name) {
    toast("Enter a player name first", "error");
    return;
  }
  busy.value = `${act}:${name}`;
  error.value = "";
  try {
    switch (act) {
      case "kick":
        await InstanceService.Kick(props.instanceId, name, reasonText ?? reason.value);
        break;
      case "ban":
        await InstanceService.Ban(props.instanceId, name, reasonText ?? reason.value);
        break;
      case "pardon":
        await InstanceService.Pardon(props.instanceId, name);
        break;
      case "op":
        await InstanceService.Op(props.instanceId, name);
        break;
      case "deop":
        await InstanceService.Deop(props.instanceId, name);
        break;
      case "whitelistAdd":
        await InstanceService.WhitelistAdd(props.instanceId, name);
        break;
      case "whitelistRemove":
        await InstanceService.WhitelistRemove(props.instanceId, name);
        break;
    }
    toast(`${label(act)} ${name}`, "success");
    await loadPlayers();
  } catch (e) {
    error.value = errorMessage(e);
    toast(error.value, "error");
  } finally {
    busy.value = "";
  }
}

function label(act: PlayerAction): string {
  switch (act) {
    case "kick":
      return "Kicked";
    case "ban":
      return "Banned";
    case "pardon":
      return "Pardoned";
    case "op":
      return "Opped";
    case "deop":
      return "Deopped";
    case "whitelistAdd":
      return "Whitelisted";
    case "whitelistRemove":
      return "Removed from whitelist:";
  }
}

function rowMenu(player: string): MenuItem[] {
  return [
    { label: "Op", icon: "key", disabled: !!busy.value, onSelect: () => apply("op", player) },
    { label: "Deop", icon: "key", disabled: !!busy.value, onSelect: () => apply("deop", player) },
    { label: "Kick…", icon: "x", disabled: !!busy.value, onSelect: () => openPrompt(player, "kick") },
    {
      label: "Ban…",
      icon: "alert",
      danger: true,
      disabled: !!busy.value,
      onSelect: () => openPrompt(player, "ban"),
    },
  ];
}

function openPrompt(player: string, act: "kick" | "ban") {
  prompt.value = { player, action: act, reason: "" };
}

async function submitPrompt() {
  const p = prompt.value;
  if (!p) return;
  prompt.value = null;
  await apply(p.action, p.player, p.reason);
}

async function applyForm() {
  await apply(action.value, playerName.value);
}

async function whitelist(cmd: "on" | "off" | "list") {
  error.value = "";
  try {
    if (cmd === "on") {
      await InstanceService.WhitelistOn(props.instanceId);
      whitelistOut.value = "Whitelist enabled.";
    } else if (cmd === "off") {
      await InstanceService.WhitelistOff(props.instanceId);
      whitelistOut.value = "Whitelist disabled.";
    } else {
      whitelistOut.value = (await InstanceService.WhitelistList(props.instanceId)) ?? "";
    }
  } catch (e) {
    error.value = errorMessage(e);
  }
}

async function setRCON(enabled: boolean) {
  if (busy.value) return;
  busy.value = enabled ? "rcon-on" : "rcon-off";
  error.value = "";
  try {
    await InstanceService.SetRCONEnabled(props.instanceId, enabled);
    await refreshInstances(false);
    players.value = null;
    toast(
      enabled
        ? "RCON enabled — restart the server to apply"
        : "RCON disabled — restart the server to apply",
      "success",
    );
    if (enabled) await loadPlayers();
  } catch (e) {
    error.value = errorMessage(e);
    toast(error.value, "error");
  } finally {
    busy.value = "";
  }
}

watch(running, (isOn) => {
  if (isOn) loadPlayers();
});

onMounted(loadPlayers);
</script>

<template>
  <div class="players">
    <div v-if="!rconEnabled" class="card-pad panel">
      <div class="spread">
        <h3>RCON is off</h3>
        <button class="btn primary xs" :disabled="!!busy" @click="setRCON(true)">
          <span v-if="busy === 'rcon-on'" class="spinner" />
          <Icon v-else name="play" :size="12" />
          Enable RCON
        </button>
      </div>
      <p class="hint">
        Player management, remote commands and stopping a server started by another Anvil
        process need RCON. Enabling it opens port
        <span class="mono">{{ instance?.RCONPort ?? "—" }}</span> on every interface; restart
        the server to apply.
      </p>
    </div>

    <template v-else>
    <div class="card-pad panel">
      <div class="spread">
        <div class="row">
          <h3>Online players</h3>
          <span v-if="players" class="badge info">{{ players.online }}/{{ players.max }}</span>
        </div>
        <button class="btn xs ghost" :disabled="!running || loading" @click="loadPlayers">
          <Icon name="refresh" :size="12" /> Refresh
        </button>
      </div>

      <div v-if="!running" class="hint">Start the server to see and manage players.</div>
      <div v-else-if="loading && !players" class="muted small loading">
        <span class="spinner" /> Loading players…
      </div>
      <div v-else-if="!online.length" class="muted small empty">No players online.</div>
      <ul v-else class="player-list">
        <li v-for="p in online" :key="p">
          <span class="player-name">{{ p }}</span>
          <ActionMenu size="xs" :items="rowMenu(p)" :label="`Actions for ${p}`" />
        </li>
      </ul>
    </div>

    <div class="card-pad panel">
      <h3>Player administration</h3>
      <form class="manage-row" @submit.prevent="applyForm">
        <input v-model="playerName" placeholder="Player name" :disabled="!running" />
        <select v-model="action" :disabled="!running" aria-label="Player action">
          <option value="kick">Kick</option>
          <option value="ban">Ban</option>
          <option value="pardon">Pardon</option>
          <option value="op">Op</option>
          <option value="deop">Deop</option>
          <option value="whitelistAdd">Whitelist add</option>
          <option value="whitelistRemove">Whitelist remove</option>
        </select>
        <input
          v-if="needsReason"
          v-model="reason"
          placeholder="Reason (optional)"
          :disabled="!running"
        />
        <button class="btn primary sm" type="submit" :disabled="!running || !playerName.trim()">
          <span v-if="busy" class="spinner" />
          Apply
        </button>
      </form>

      <div class="section-divider" />

      <div class="spread">
        <h3>Whitelist</h3>
        <div class="row">
          <button class="btn xs" :disabled="!running" @click="whitelist('on')">On</button>
          <button class="btn xs" :disabled="!running" @click="whitelist('off')">Off</button>
          <button class="btn xs" :disabled="!running" @click="whitelist('list')">List</button>
        </div>
      </div>
      <pre v-if="whitelistOut" class="wl-out">{{ whitelistOut }}</pre>
      <div v-else class="muted small">Whitelist contents will appear here.</div>

      <div class="section-divider" />

      <div class="spread">
        <span class="muted small">
          RCON is on: player management and remote commands need it, and it listens on every
          interface.
        </span>
        <button class="btn xs ghost" :disabled="!!busy" @click="setRCON(false)">
          <span v-if="busy === 'rcon-off'" class="spinner" />
          Turn off
        </button>
      </div>
    </div>
    </template>

    <div v-if="error" class="error-box">{{ error }}</div>

    <Modal
      v-if="prompt"
      :title="`${prompt.action === 'kick' ? 'Kick' : 'Ban'} ${prompt.player}`"
      @close="prompt = null"
    >
      <label class="field">
        <span>Reason (optional)</span>
        <input v-model="prompt.reason" placeholder="Shown to the player" />
      </label>
      <template #footer>
        <button class="btn ghost" @click="prompt = null">Cancel</button>
        <button
          class="btn"
          :class="prompt.action === 'ban' ? 'danger-solid' : 'primary'"
          @click="submitPrompt"
        >
          {{ prompt.action === "kick" ? "Kick" : "Ban" }}
        </button>
      </template>
    </Modal>
  </div>
</template>

<style scoped>
.players {
  display: flex;
  flex-direction: column;
  gap: 0.7rem;
}
.panel {
  border: 1px solid var(--border);
  border-radius: var(--radius);
  background: var(--bg-soft);
}
.panel h3 {
  font-size: 0.85rem;
  font-weight: 600;
  margin-bottom: 0.55rem;
}
.spread h3 {
  margin-bottom: 0;
}
.player-list {
  list-style: none;
  margin: 0.55rem 0 0;
  padding: 0;
}
.player-list li {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 0.5rem;
  padding: 0.35rem 0;
  border-top: 1px solid var(--border);
}
.player-name {
  font-family: var(--mono);
  font-size: 0.82rem;
}
.manage-row {
  display: flex;
  gap: 0.45rem;
  flex-wrap: wrap;
}
.manage-row input {
  flex: 1;
  min-width: 130px;
}
.section-divider {
  height: 1px;
  margin: 0.8rem 0 0.7rem;
  background: var(--border);
}
.wl-out {
  margin: 0.55rem 0 0;
  padding: 0.55rem;
  max-height: 160px;
  overflow: auto;
  background: #05070b;
  border: 1px solid var(--border);
  border-radius: 7px;
  font-family: var(--mono);
  font-size: 11px;
  white-space: pre-wrap;
  color: var(--text-dim);
  user-select: text;
}
.empty {
  padding: 0.4rem 0;
}
</style>
