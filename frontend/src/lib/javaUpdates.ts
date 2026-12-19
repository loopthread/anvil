// Periodic Temurin update checks for installed Java runtimes.
//
// Results come from the backend, which caches Adoptium lookups briefly, so a
// check is cheap enough to repeat while the app is open.
import { reactive } from "vue";
import { JavaService, errorMessage } from "./api";
import type { JavaUpdateInfo } from "./api";
import { useSettings } from "./settings";

const CHECK_INTERVAL = 30 * 60 * 1000;
// Ignore repeated triggers (mount, focus, ...) inside this window.
const MIN_GAP = 2 * 60 * 1000;

interface JavaUpdatesState {
  byMajor: Record<number, JavaUpdateInfo>;
  checking: boolean;
  checkedAt: number;
  error: string;
}

const state = reactive<JavaUpdatesState>({
  byMajor: {},
  checking: false,
  checkedAt: 0,
  error: "",
});
let timer: number | undefined;
let inflight: Promise<void> | null = null;
let pendingForce: Promise<void> | null = null;

export function useJavaUpdates() {
  return state;
}

export function availableJavaUpdates(): JavaUpdateInfo[] {
  return Object.values(state.byMajor).filter((u) => u.Available);
}

/** Refresh update info. Concurrent calls share one request. */
export function checkJavaUpdates(force = false): Promise<void> {
  if (!force && !useSettings().values.CheckJavaUpdates) return Promise.resolve();
  if (inflight) {
    if (!force) return inflight;
    // A forced check after an update must not reuse stale in-flight results.
    // Queue one fresh check after it, coalescing repeated forced callers.
    if (!pendingForce) {
      pendingForce = inflight.then(() => {
        pendingForce = null;
        return checkJavaUpdates(true);
      });
    }
    return pendingForce;
  }
  if (!force && state.checkedAt && Date.now() - state.checkedAt < MIN_GAP) {
    return Promise.resolve();
  }
  state.checking = true;
  const request = (async () => {
    try {
      const list = (await JavaService.CheckUpdates()) ?? [];
      const next: Record<number, JavaUpdateInfo> = {};
      for (const u of list) next[u.Major] = u;
      state.byMajor = next;
      state.checkedAt = Date.now();
      state.error = "";
    } catch (e) {
      // Offline or provider trouble: keep the previous results.
      state.error = errorMessage(e);
    }
  })();
  inflight = request;
  const clear = () => {
    if (inflight === request) {
      inflight = null;
      state.checking = false;
    }
  };
  void request.then(clear, clear);
  return request;
}

export function startJavaUpdateChecks(intervalMs = CHECK_INTERVAL): void {
  void checkJavaUpdates();
  if (timer) return;
  timer = window.setInterval(() => void checkJavaUpdates(), intervalMs);
}

export function stopJavaUpdateChecks(): void {
  if (timer) {
    window.clearInterval(timer);
    timer = undefined;
  }
}

/** Drop known update info (used when automatic checks are turned off). */
export function clearJavaUpdates(): void {
  state.byMajor = {};
  state.checkedAt = 0;
}
