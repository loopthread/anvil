// Central re-exports of the generated Wails bindings plus small helpers.
//
// In the web UI the binding modules are replaced by an HTTP-backed proxy (see
// ./web.ts); the exported names and call shapes stay the same.
import * as wailsInstanceService from "../../bindings/github.com/loopthread/anvil/internal/gui/services/instanceservice";
import * as wailsModpackService from "../../bindings/github.com/loopthread/anvil/internal/gui/services/modpackservice";
import * as wailsBackupService from "../../bindings/github.com/loopthread/anvil/internal/gui/services/backupservice";
import * as wailsJavaService from "../../bindings/github.com/loopthread/anvil/internal/gui/services/javaservice";
import * as wailsConfigService from "../../bindings/github.com/loopthread/anvil/internal/gui/services/configservice";
import * as wailsProgressService from "../../bindings/github.com/loopthread/anvil/internal/gui/services/progressservice";
import * as wailsSettingsService from "../../bindings/github.com/loopthread/anvil/internal/gui/services/settingsservice";
import * as wailsModsService from "../../bindings/github.com/loopthread/anvil/internal/gui/services/modsservice";
import * as wailsUpdateService from "../../bindings/github.com/loopthread/anvil/internal/gui/services/updateservice";
import { isWeb, webServices } from "./web";

export const InstanceService: typeof wailsInstanceService = isWeb
  ? webServices.InstanceService
  : wailsInstanceService;
export const ModpackService: typeof wailsModpackService = isWeb
  ? webServices.ModpackService
  : wailsModpackService;
export const BackupService: typeof wailsBackupService = isWeb
  ? webServices.BackupService
  : wailsBackupService;
export const JavaService: typeof wailsJavaService = isWeb ? webServices.JavaService : wailsJavaService;
export const ConfigService: typeof wailsConfigService = isWeb
  ? webServices.ConfigService
  : wailsConfigService;
export const ProgressService: typeof wailsProgressService = isWeb
  ? webServices.ProgressService
  : wailsProgressService;
export const SettingsService: typeof wailsSettingsService = isWeb
  ? webServices.SettingsService
  : wailsSettingsService;
export const ModsService: typeof wailsModsService = isWeb ? webServices.ModsService : wailsModsService;
export const UpdateService: typeof wailsUpdateService = isWeb ? webServices.UpdateService : wailsUpdateService;

export { LoaderKind } from "../../bindings/github.com/loopthread/anvil/internal/core/instance/models";
export type {
  CreateRequest,
  Instance,
  PlayerList,
  PropertiesDoc,
  PropertyLine,
  PropertySpec,
} from "../../bindings/github.com/loopthread/anvil/internal/core/instance/models";
export type { Backup } from "../../bindings/github.com/loopthread/anvil/internal/core/backup/models";
export type {
  Content as ServerFileContent,
  Entry as ServerFileEntry,
} from "../../bindings/github.com/loopthread/anvil/internal/core/serverfiles/models";
export type {
  Project as ModpackProject,
  Version as ModpackVersion,
} from "../../bindings/github.com/loopthread/anvil/internal/core/modpack/models";
export type { Runtime as JavaRuntime, UpdateInfo as JavaUpdateInfo } from "../../bindings/github.com/loopthread/anvil/internal/core/java/models";
export type { Settings as AnvilSettings } from "../../bindings/github.com/loopthread/anvil/internal/core/settings/models";
export type { Status as AppUpdateStatus } from "../../bindings/github.com/loopthread/anvil/internal/core/update/models";
export type { Entry as ModEntry } from "../../bindings/github.com/loopthread/anvil/internal/core/mods/models";
export type {
  ImportSummary,
  PrismInfo,
  ServerPackInfo,
} from "../../bindings/github.com/loopthread/anvil/internal/core/modpack/models";

/** Turn whatever the backend threw into a readable one-line message. */
export function errorMessage(e: unknown): string {
  if (e == null) return "Unknown error";
  if (typeof e === "string") return e.replace(/^Error:\s*/, "");
  if (e instanceof Error) return e.message;
  if (typeof e === "object" && "message" in e) {
    return String((e as { message: unknown }).message);
  }
  return String(e);
}
