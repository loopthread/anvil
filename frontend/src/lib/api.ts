// Central re-exports of the generated Wails bindings plus small helpers.
import * as InstanceService from "../../bindings/codeberg.org/loopthread/anvil/internal/gui/services/instanceservice";
import * as ModpackService from "../../bindings/codeberg.org/loopthread/anvil/internal/gui/services/modpackservice";
import * as BackupService from "../../bindings/codeberg.org/loopthread/anvil/internal/gui/services/backupservice";
import * as JavaService from "../../bindings/codeberg.org/loopthread/anvil/internal/gui/services/javaservice";
import * as ConfigService from "../../bindings/codeberg.org/loopthread/anvil/internal/gui/services/configservice";
import * as ProgressService from "../../bindings/codeberg.org/loopthread/anvil/internal/gui/services/progressservice";
import * as SettingsService from "../../bindings/codeberg.org/loopthread/anvil/internal/gui/services/settingsservice";
import * as ModsService from "../../bindings/codeberg.org/loopthread/anvil/internal/gui/services/modsservice";

export { InstanceService, ModpackService, BackupService, JavaService, ConfigService, ProgressService, SettingsService, ModsService };

export { LoaderKind } from "../../bindings/codeberg.org/loopthread/anvil/internal/core/instance/models";
export type {
  CreateRequest,
  Instance,
  PlayerList,
  PropertiesDoc,
  PropertyLine,
  PropertySpec,
} from "../../bindings/codeberg.org/loopthread/anvil/internal/core/instance/models";
export type { Backup } from "../../bindings/codeberg.org/loopthread/anvil/internal/core/backup/models";
export type {
  Content as ServerFileContent,
  Entry as ServerFileEntry,
} from "../../bindings/codeberg.org/loopthread/anvil/internal/core/serverfiles/models";
export type {
  Project as ModpackProject,
  Version as ModpackVersion,
} from "../../bindings/codeberg.org/loopthread/anvil/internal/core/modpack/models";
export type { Runtime as JavaRuntime, UpdateInfo as JavaUpdateInfo } from "../../bindings/codeberg.org/loopthread/anvil/internal/core/java/models";
export type { Settings as AnvilSettings } from "../../bindings/codeberg.org/loopthread/anvil/internal/core/settings/models";
export type { Entry as ModEntry } from "../../bindings/codeberg.org/loopthread/anvil/internal/core/mods/models";
export type {
  ImportSummary,
  PrismInfo,
  ServerPackInfo,
} from "../../bindings/codeberg.org/loopthread/anvil/internal/core/modpack/models";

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
