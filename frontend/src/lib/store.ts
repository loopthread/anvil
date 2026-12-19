import { computed, reactive } from "vue";
import { InstanceService, errorMessage } from "./api";
import { eulaAccepted } from "./eula";
import type { Instance } from "./api";

export interface InstanceStatus {
  instance_id?: string;
  running?: boolean;
  pid?: number;
  started_at?: string;
  exit_code?: number;
  has_exited?: boolean;
}

export interface InstanceStats {
  running?: boolean;
  pid?: number;
  cpu_percent?: number;
  rss_bytes?: number;
}

interface StoreState {
  instances: Instance[];
  statuses: Record<string, InstanceStatus>;
  stats: Record<string, InstanceStats>;
  selectedId: string;
  loading: boolean;
  error: string;
  mcVersions: string[];
  mcSnapshots: string[];
  mcVersionsLoading: boolean;
  mcVersionsError: string;
}

const state = reactive<StoreState>({
  instances: [],
  statuses: {},
  stats: {},
  selectedId: "",
  loading: true,
  error: "",
  mcVersions: [],
  mcSnapshots: [],
  mcVersionsLoading: false,
  mcVersionsError: "",
});

let pollTimer: number | undefined;
let mcVersionsPromise: Promise<void> | null = null;

export function useInstanceStore() {
  return state;
}

export function isRunning(id: string): boolean {
  return !!state.statuses[id]?.running;
}

export function statusOf(id: string): InstanceStatus {
  return state.statuses[id] ?? {};
}

export function statsOf(id: string): InstanceStats {
  return state.stats[id] ?? {};
}

export const runningCount = computed(
  () => state.instances.filter((i) => state.statuses[i.ID]?.running).length,
);

let refreshSeq = 0;

export async function refreshInstances(showLoading = true): Promise<void> {
  const seq = ++refreshSeq;
  if (showLoading) state.loading = true;
  try {
    const list = (await InstanceService.ListInstances()) ?? [];
    // Only the newest refresh may update state; a slower earlier response
    // must not overwrite newer data or clear the loading state of a newer one.
    if (seq !== refreshSeq) return;
    state.instances = list;
    state.error = "";
    if (state.selectedId && !state.instances.some((i) => i.ID === state.selectedId)) {
      state.selectedId = "";
    }
    // Drop status/stats cached for instances that no longer exist.
    const ids = new Set(state.instances.map((i) => i.ID));
    for (const id of Object.keys(state.statuses)) {
      if (!ids.has(id)) delete state.statuses[id];
    }
    for (const id of Object.keys(state.stats)) {
      if (!ids.has(id)) delete state.stats[id];
    }
    await refreshStatuses();
  } catch (e) {
    if (seq === refreshSeq) state.error = errorMessage(e);
  } finally {
    if (seq === refreshSeq) state.loading = false;
  }
}

let statusSeq = 0;

/**
 * Refresh status and stats. Each round is tagged; only the newest round may
 * commit results, so a poll that started before an action cannot overwrite
 * the state loaded after it.
 */
export function refreshStatuses(): Promise<void> {
  const seq = ++statusSeq;
  const ids = state.instances.map((i) => i.ID);
  return (async () => {
    const results = await Promise.all(
      ids.map(async (id) => {
        try {
          const [st, stats] = await Promise.all([
            InstanceService.Status(id),
            InstanceService.Stats(id),
          ]);
          return {
            id,
            status: (st ?? {}) as InstanceStatus,
            stats: (stats ?? {}) as InstanceStats,
          };
        } catch {
          // Transient: an instance may vanish while we poll.
          return null;
        }
      }),
    );
    if (seq !== statusSeq) return;
    const live = new Set(state.instances.map((i) => i.ID));
    for (const result of results) {
      if (!result || !live.has(result.id)) continue;
      state.statuses[result.id] = result.status;
      state.stats[result.id] = result.stats;
    }
  })();
}

export function startPolling(intervalMs = 4000): void {
  if (pollTimer) return;
  pollTimer = window.setInterval(refreshStatuses, intervalMs);
}

export function stopPolling(): void {
  if (pollTimer) {
    window.clearInterval(pollTimer);
    pollTimer = undefined;
  }
}

export type InstanceAction = "start" | "stop" | "restart";

/** Past-tense labels for the action toasts. */
export const INSTANCE_ACTION_LABEL: Record<InstanceAction, string> = {
  start: "Started",
  stop: "Stopped",
  restart: "Restarted",
};

/** Start, stop or restart an instance and refresh its cached status. */
export async function controlInstance(id: string, action: InstanceAction): Promise<void> {
  // The backend refuses to start a server whose EULA is not accepted. Say why
  // here too, so every entry point (dashboard, list, detail) explains it
  // instead of surfacing the raw refusal.
  if (action !== "stop") {
    const instance = state.instances.find((i) => i.ID === id);
    if (instance && !eulaAccepted(instance)) {
      throw new Error(
        `Accept the Minecraft EULA for “${instance.Name}” before starting it — open the instance to do that.`,
      );
    }
  }
  if (action === "start") await InstanceService.StartInstance(id);
  else if (action === "stop") await InstanceService.StopInstance(id);
  else await InstanceService.RestartInstance(id);
  await refreshStatuses();
}

/**
 * Load the Minecraft release list from Mojang's manifest (cached for the
 * session). Year-based versions like 26.3 show up automatically.
 */
export function loadMCVersions(force = false): Promise<void> {
  if (!force && state.mcVersions.length) return Promise.resolve();
  if (mcVersionsPromise) return mcVersionsPromise;
  state.mcVersionsLoading = true;
  mcVersionsPromise = (async () => {
    try {
      const list = (await InstanceService.MCVersions()) ?? [];
      // Both lists keep Mojang's order (newest first). Releases drive the
      // default pickers; snapshots are opt-in.
      state.mcVersions = list.filter((v) => v.Type === "release").map((v) => v.ID);
      state.mcSnapshots = list.filter((v) => v.Type === "snapshot").map((v) => v.ID);
      state.mcVersionsError = "";
    } catch (e) {
      state.mcVersionsError = errorMessage(e);
    } finally {
      state.mcVersionsLoading = false;
      mcVersionsPromise = null;
    }
  })();
  return mcVersionsPromise;
}
