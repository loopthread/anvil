// Anvil self-update state: the startup check (backend-throttled to once a
// day, silent on dev builds and when disabled in Settings) plus manual
// check/install actions from Settings.
import { reactive } from "vue";
import { UpdateService, errorMessage } from "./api";
import type { AppUpdateStatus } from "./api";
import { confirmAction } from "./confirm";
import { isWeb } from "./web";
import { toast } from "./toast";

interface AppUpdatesState {
  status: AppUpdateStatus | null;
  checking: boolean;
  applying: boolean;
  error: string;
  dismissedFor: string; // LatestVersion the banner was dismissed for
}

const state = reactive<AppUpdatesState>({
  status: null,
  checking: false,
  applying: false,
  error: "",
  dismissedFor: "",
});
let inflight: Promise<void> | null = null;
let pendingForce: Promise<void> | null = null;

export function useAppUpdates() {
  return state;
}

/** Refresh the update status. Concurrent calls share one request. */
export function checkAppUpdates(force = false): Promise<void> {
  if (inflight) {
    if (!force) return inflight;
    // A forced check (for example after changing the update channel) must
    // not reuse an older in-flight result. Coalesce repeated forced callers.
    if (!pendingForce) {
      pendingForce = inflight.then(() => {
        pendingForce = null;
        return checkAppUpdates(true);
      });
    }
    return pendingForce;
  }
  state.checking = true;
  const request = (async () => {
    try {
      state.status = force ? await UpdateService.CheckNow() : await UpdateService.Check();
      state.error = "";
    } catch (e) {
      // Offline or GitHub trouble: keep the previous status.
      state.error = errorMessage(e);
      if (force) toast(errorMessage(e), "error");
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

/** Install the available update in place, then offer to restart into it. */
export async function applyAppUpdate(): Promise<void> {
  if (state.applying) return;
  state.applying = true;
  try {
    state.status = await UpdateService.Apply();
    // Only the desktop app can relaunch itself; a web server is restarted by
    // whatever runs it.
    if (!isWeb) {
      const restart = await confirmAction({
        title: "Restart Anvil?",
        message: "The update is installed. Restart Anvil now to use the new version?",
        confirmLabel: "Restart",
        cancelLabel: "Later",
      });
      if (restart.ok) {
        try {
          await UpdateService.Restart();
        } catch {
          // The app is shutting down; the call may not come back.
        }
        return;
      }
    }
    toast("Anvil updated. Restart Anvil to use the new version.", "success", 8000);
  } catch (e) {
    const msg = errorMessage(e);
    // Packaged installs cannot self-install; send the user to the release.
    if (msg.includes("package manager") || msg.includes("container image")) {
      openReleasePage();
    } else {
      toast(msg, "error");
    }
  } finally {
    state.applying = false;
  }
}

export function openReleasePage(): void {
  const url = state.status?.LatestURL;
  if (url) window.open(url, "_blank", "noopener");
}

/** Drop known status (used when automatic checks are turned off). */
export function clearAppUpdates(): void {
  state.status = null;
  state.error = "";
}

export function dismissAppUpdate(): void {
  state.dismissedFor = state.status?.LatestVersion ?? "";
}

export function appUpdateBannerVisible(): boolean {
  const s = state.status;
  return !!s?.Available && s.LatestVersion !== state.dismissedFor;
}
