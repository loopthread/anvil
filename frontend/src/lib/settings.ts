// Global Anvil settings, shared by every view.
import { reactive } from "vue";
import { SettingsService, errorMessage } from "./api";
import type { AnvilSettings } from "./api";

export function settingsDefaults(): AnvilSettings {
  return {
    CurseForgeAPIKey: "",
    DefaultPort: 25565,
    DefaultMemoryMB: 2048,
    DefaultLoader: "vanilla",
    DefaultMCVersion: "",
    CheckJavaUpdates: true,
  };
}

interface SettingsState {
  values: AnvilSettings;
  dataDir: string;
  savedDataDir: string;
  defaultDataDir: string;
  restartRequired: boolean;
  envCurseForgeKey: boolean;
  loaded: boolean;
  loading: boolean;
  error: string;
}

const state = reactive<SettingsState>({
  values: settingsDefaults(),
  dataDir: "",
  savedDataDir: "",
  defaultDataDir: "",
  restartRequired: false,
  envCurseForgeKey: false,
  loaded: false,
  loading: false,
  error: "",
});
let inflight: Promise<void> | null = null;

export function useSettings() {
  return state;
}

/** Load the settings once; later calls reuse the result. */
export function loadSettings(force = false): Promise<void> {
  if (!force && state.loaded) return Promise.resolve();
  if (inflight) return inflight;
  state.loading = true;
  inflight = (async () => {
    try {
      const [values, dataDirInfo, envKey] = await Promise.all([
        SettingsService.Get(),
        SettingsService.DataDirInfo(),
        SettingsService.EnvCurseForgeKey(),
      ]);
      state.values = values ?? settingsDefaults();
      state.dataDir = dataDirInfo?.Current ?? "";
      state.savedDataDir = dataDirInfo?.Saved ?? "";
      state.defaultDataDir = dataDirInfo?.Default ?? "";
      state.restartRequired = !!dataDirInfo?.RestartRequired;
      state.envCurseForgeKey = !!envKey;
      state.error = "";
      state.loaded = true;
    } catch (e) {
      state.error = errorMessage(e);
    } finally {
      state.loading = false;
      inflight = null;
    }
  })();
  return inflight;
}

export async function saveSettings(next: AnvilSettings): Promise<AnvilSettings> {
  const saved = await SettingsService.Save(next);
  state.values = saved;
  state.loaded = true;
  return saved;
}

/** Refresh just the data-directory state after a location change. */
export async function refreshDataDir(): Promise<void> {
  const info = await SettingsService.DataDirInfo();
  state.dataDir = info?.Current ?? "";
  state.savedDataDir = info?.Saved ?? "";
  state.defaultDataDir = info?.Default ?? "";
  state.restartRequired = !!info?.RestartRequired;
}

/** Remember a data directory for the next start ("" restores the default). */
export async function setDataDir(dir: string): Promise<void> {
  await SettingsService.SetDataDir(dir);
  await refreshDataDir();
}

/** Open the native folder picker; returns "" when cancelled. */
export async function pickDataDir(): Promise<string> {
  return (await SettingsService.PickDataDir()) ?? "";
}
