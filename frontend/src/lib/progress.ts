// Live progress for long-running backend operations.
//
// The Go backend publishes task events; the Wails bridge forwards them as the
// "anvil:progress" event. This store keeps the tasks around briefly after they
// finish so both the inline bars and the activity dock can show the outcome.
import { reactive } from "vue";
import { Events } from "@wailsio/runtime";
import { ProgressService, errorMessage } from "./api";
import { isWeb, subscribeProgress } from "./web";
import { toast } from "./toast";

export type TaskPhase = "start" | "progress" | "done" | "error" | "canceled";
export type TaskStatus = "running" | "done" | "error" | "canceled";

/** Payload of one progress event (mirrors core/progress.Event). */
export interface TaskEvent {
  taskId: string;
  kind: string;
  phase: TaskPhase;
  title: string;
  detail: string;
  instanceId?: string;
  current: number;
  total: number;
  unit: string;
  step: number;
  steps: number;
  cancelable: boolean;
  canceling: boolean;
  error?: string;
  at: number;
}

export interface Task extends TaskEvent {
  speed: number; // units per second
  eta: number; // seconds remaining, 0 when unknown
  finishedAt: number;
}

interface ProgressState {
  tasks: Record<string, Task>;
  order: string[]; // newest first
}

const state = reactive<ProgressState>({ tasks: {}, order: [] });
const samples = new Map<string, { at: number; current: number; detail: string; rate: number }>();
const timers = new Map<string, number>();
let initialized = false;

export function useProgress() {
  return state;
}

/** Subscribe to backend progress events. Safe to call more than once. */
export function initProgressEvents(): void {
  if (initialized) return;
  initialized = true;
  const apply = (data: TaskEvent | null) => {
    if (data && data.taskId) applyEvent(data);
  };
  if (isWeb) {
    subscribeProgress((data) => apply(data as TaskEvent));
  } else {
    Events.On("anvil:progress", (ev) => apply(ev.data as TaskEvent | null));
  }
}

function applyEvent(ev: TaskEvent) {
  const { speed, eta } = trackRate(ev);
  const existing = state.tasks[ev.taskId];
  const task: Task = { ...existing, ...ev, speed, eta, finishedAt: 0 };
  if (isFinal(ev.phase)) task.finishedAt = Date.now();
  state.tasks[ev.taskId] = task;
  if (!existing) state.order.unshift(ev.taskId);
  if (isFinal(ev.phase)) scheduleRemoval(ev.taskId);
  // Keep the store bounded even if something goes wrong with removal.
  while (state.order.length > 24) {
    const id = state.order.pop();
    if (id) forget(id);
  }
}

function trackRate(ev: TaskEvent): { speed: number; eta: number } {
  const now = performance.now() / 1000;
  const s = samples.get(ev.taskId);
  if (!s || s.detail !== ev.detail || ev.current < s.current) {
    samples.set(ev.taskId, { at: now, current: ev.current, detail: ev.detail, rate: 0 });
    return { speed: 0, eta: 0 };
  }
  const dt = now - s.at;
  if (dt >= 0.1) {
    const inst = (ev.current - s.current) / dt;
    s.rate = s.rate <= 0 ? inst : s.rate * 0.7 + inst * 0.3;
    s.at = now;
    s.current = ev.current;
  }
  const eta = ev.total > 0 && s.rate > 0 ? Math.max(0, (ev.total - ev.current) / s.rate) : 0;
  return { speed: s.rate, eta };
}

function scheduleRemoval(id: string) {
  const prev = timers.get(id);
  if (prev) window.clearTimeout(prev);
  // The dock keeps the latest outcome around a while so it can be read on
  // demand; errors stay longer than successes.
  const ttl = state.tasks[id]?.phase === "done" ? 15000 : 60000;
  timers.set(
    id,
    window.setTimeout(() => dismissTask(id), ttl),
  );
}

function forget(id: string) {
  const timer = timers.get(id);
  if (timer) window.clearTimeout(timer);
  timers.delete(id);
  samples.delete(id);
  delete state.tasks[id];
  const idx = state.order.indexOf(id);
  if (idx !== -1) state.order.splice(idx, 1);
}

export function dismissTask(id: string): void {
  forget(id);
}

export function clearFinished(): void {
  for (const id of [...state.order]) {
    const t = state.tasks[id];
    if (t && isFinal(t.phase)) forget(id);
  }
}

export function isFinal(phase: TaskPhase): boolean {
  return phase === "done" || phase === "error" || phase === "canceled";
}

export function taskStatus(t: Task): TaskStatus {
  if (t.phase === "done") return "done";
  if (t.phase === "error") return "error";
  if (t.phase === "canceled") return "canceled";
  return "running";
}

/** The newest task matching one of kinds (and an instance, if given). */
export function taskFor(kinds: string | string[], instanceId?: string): Task | null {
  const list = Array.isArray(kinds) ? kinds : [kinds];
  let best: Task | null = null;
  for (const id of state.order) {
    const t = state.tasks[id];
    if (!t || !list.includes(t.kind)) continue;
    if (instanceId !== undefined && t.instanceId !== instanceId) continue;
    if (!best || t.at > best.at) best = t;
  }
  return best;
}

export function activeTasks(): Task[] {
  return state.order
    .map((id) => state.tasks[id])
    .filter((t): t is Task => !!t && !isFinal(t.phase))
    .sort((a, b) => b.at - a.at);
}

export function finishedTasks(): Task[] {
  return state.order
    .map((id) => state.tasks[id])
    .filter((t): t is Task => !!t && isFinal(t.phase))
    .sort((a, b) => b.finishedAt - a.finishedAt);
}

export async function cancelTask(id: string): Promise<void> {
  const t = state.tasks[id];
  if (t) t.canceling = true;
  try {
    await ProgressService.Cancel(id);
  } catch (e) {
    // The operation may have finished between the click and the request.
    const current = state.tasks[id];
    if (current && !isFinal(current.phase)) {
      current.canceling = false;
      toast(errorMessage(e), "error");
    }
  }
}

/** Icon name for a task kind (see components/Icon.vue). */
export function taskIcon(kind: string): string {
  switch (kind) {
    case "instance-create":
      return "plus";
    case "instance-delete":
      return "trash";
    case "server-stop":
      return "stop";
    case "java-install":
    case "java-remove":
      return "coffee";
    case "server-install":
      return "download";
    case "modpack-install":
      return "package";
    case "modpack-update":
      return "refresh";
    case "modpack-sync":
      return "restart";
    case "modpack-export":
      return "upload";
    case "modpack-import":
      return "download";
    case "backup-create":
    case "backup-restore":
      return "archive";
    default:
      return "zap";
  }
}
