# AGENTS.md

## Project

Anvil is a Minecraft server manager: Go core + Wails v3 GUI + Cobra CLI.
Module path: `github.com/loopthread/anvil`; Go 1.26 (`go.mod`).

## Compatibility

Anvil is under active, fast-paced development and makes **no backwards-compatibility promises until the first release**. Prefer changing APIs, database schemas, on-disk layouts and generated code over keeping legacy code paths or compatibility shims. Data migrations will be introduced when the initial release is made.

## Commands

- Build desktop binary: `go build .` (embeds `frontend/dist`, so build the frontend first)
- Build headless/server binary: `go build -tags server -o anvil-server .` (or `task build:server`, which writes `bin/anvil-server`)
- Frontend (from `frontend/`): `pnpm install` then `pnpm build` (`vue-tsc` type-check, then Vite)
- Dev GUI: `task dev` (Wails; Vite on port 9245, override with `WAILS_VITE_PORT`)
- Tests: `go test -tags server . ./internal/core/... ./internal/cli/... ./internal/state/... ./internal/web/...`
- Vet: `go vet -tags server . ./internal/core/... ./internal/cli/... ./internal/state/... ./internal/web/...`
- Web UI: `anvil web --addr 127.0.0.1:8080` (token from `--token`, `ANVIL_WEB_TOKEN`, or `<data>/web-token`)
- Docker image: `docker build -t anvil -f build/docker/Dockerfile.server .` (multi-stage: Node builds the frontend, Go builds `server,web`)
- Generate Wails bindings from the repo root: `wails3 generate bindings -clean=true -ts -i`
- Release builds: `scripts/release.sh server|desktop|linux-packages|checksums|smoke` (CI in `.github/workflows/release.yml` calls the same script on `v*` tags; version is stamped via `-X …/internal/cli.Version`, `VITE_ANVIL_VERSION`, and `scripts/release.sh stamp` for packaging metadata — restore stamped files with `git checkout -- build/<file>`). The source commit is stamped via `-X …/internal/cli.Commit` (`scripts/release.sh`, the Dockerfiles and the `build/*/Taskfile.yml` BUILD_FLAGS all pass it). Linux/arm64 desktop needs an arm64 Docker host (see the `desktop-linux-arm64` job). Publishing goes through the shared `loopthread/workflows` `publish.yml` workflow: stable releases come from `v*` tags, and pushes to `main` run `.github/workflows/nightly.yml`, which republishes the moving `unstable` prerelease. Every release carries `manifest.json`, which the updater treats as authoritative for version, commit and asset checksums.

Plain `go test ./...` fails on machines without Wails' GTK/WebKit development libraries, because `internal/gui/services` imports Wails. CI (`.github/workflows/ci.yml`) therefore only vets/tests the server-tagged core, CLI, state and headless entrypoint, then builds the headless binary.

The CLI parses `--data-dir` only during command execution, so state init happens in `PersistentPreRunE`; do not call `state.Init` before flags are parsed.

## Releases

- Every commit and PR title follows Conventional Commits (`feat:`, `fix:`, ...).
  PR titles become commit messages on squash merge.
- `release-please` owns version bumps and `CHANGELOG.md` via the shared
  `loopthread/workflows` workflow. Never hand-edit versions. Merging its
  release PR only lands the bump; a stable release publishes only when a
  maintainer pushes the `vX.Y.Z` tag manually.
- Pushes to `main` that change code publish the moving `unstable`
  prerelease; stable releases are published by the shared `publish.yml` workflow on tag push.

## Architecture

- `internal/core/*` is the shared library and must not import Wails, Cobra, or frontend packages.
- `internal/cli`, `internal/gui/services`, and `internal/state` are thin adapters over core.
- Desktop vs server entrypoints are split by build tag in `gui_run.go` (`!server`) and `gui_run_server.go` (`server`).
- GUI services are registered in `gui_run.go`; add new services there.
- Global runtime state lives in `internal/state` (`state.Init`).
- `internal/core/procreg` is the on-disk process registry; `serverproc.Manager` owns process state and uses it so CLI and GUI processes can share running servers.
- `internal/core/safepath` guards archive extraction; use `safepath.Join` for any zip/tar entry name.
- `internal/core/progress` publishes structured task events on the event bus; the GUI bridges them to the frontend as `anvil:progress` and the CLI renders them to stderr.
- `internal/core/modmeta` reads mod jar metadata (Fabric/Quilt/Forge/NeoForge) and hashes; `internal/core/mods` owns each instance's mods directory.
- `internal/core/update` checks GitHub Releases for Anvil itself: `stable` follows tags, opt-in `unstable` follows the moving prerelease rebuilt from `main`. Raw binaries self-replace after SHA256 verification; packaged (.deb/.rpm, NSIS, .app) and Docker installs notify only. CLI is `anvil update`, GUI is `UpdateService` (registered in `gui_run.go` and `internal/web/server.go`); `check_app_updates`/`update_channel` live in Settings. The running version/commit reach it via `state.AppVersion`/`AppCommit`, set by the entrypoints from the stamped `internal/cli` vars before `state.Init`.
- Native file/folder dialogs live in `internal/gui/services` (desktop only); the import logic itself is in `internal/core/modpack/import.go`.
- `internal/web` serves the browser UI (`anvil web`): a JSON RPC bridge over the same GUI services, SSE progress events and token auth. `frontend/src/lib/web.ts` switches the Vue app to that transport when the server injects `window.__ANVIL_WEB__`; keep the web service map in `internal/web/server.go` in sync with `gui_run.go`.
- Headless builds compile the GUI service layer only because dialogs are stubbed under `-tags server`; the web UI replaces them with `FileService` + `PathPicker` and `/api/upload`.

## Data and persistence

- Data dir resolves via `--data-dir`, then `ANVIL_DATA_DIR`, then a saved override in `<config>/anvil/location.toml` (written when the GUI changes the data directory), then the OS default.
- Layout (`config.Paths`): `config.toml`, `anvil.db`, `instances/`, `java/`, `cache/`, `backups/`, `run/` (process registry), `logs/` (persisted server output). The generated web login token lives in `web-token`.
- SQLite uses `modernc.org/sqlite` (pure Go). Schema migrations are in `internal/core/store/store.go`; add backward-compatible columns with `ALTER TABLE ... ADD COLUMN` (errors ignored).
- Instance config is also written as TOML (`instance.toml`).
- `WriteServerProperties` merges Anvil-managed keys (`server-port`, RCON settings, `motd`) into an existing `server.properties`; it must never overwrite the whole file.

## Minecraft versions and Java

- Minecraft versions come from Mojang's version manifest (`internal/core/instance/versions.go`). The GUI lists releases through `InstanceService.MCVersions`.
- Since 2026 Minecraft uses year-based versions (`26.1`, `26.3`, …); `26.x` requires Java 25.
- Prefer `instance.ResolveRequiredJava(ctx, mc)` (Mojang metadata) over the `RequiredJava(mc)` heuristic, which is only a fallback when the network is unavailable.
- Do not add loaders without a real installer in `instance.InstallServer`; only vanilla, Fabric, Quilt, Forge and NeoForge are supported.

## Modpacks

- Modrinth is the only modpack provider (`internal/core/providers/modrinth`); it needs no API key.
- Provider is inferred at runtime by probing `GetVersions`; there is no stored provider field.

## Frontend

- `frontend/src/App.vue` is the shell (sidebar + view routing); screens live in `frontend/src/views/`, reusable pieces in `frontend/src/components/`, shared state/helpers in `frontend/src/lib/`, and design tokens in `frontend/src/styles.css`.
- `frontend/src/lib/store.ts` holds the shared instance store (status polling, Minecraft version list); use it instead of duplicating state.

## Generated code

- `frontend/bindings/` is generated by Wails but committed. Do not hand-edit; regenerate with `wails3 generate bindings -clean=true -ts -i` after changing Go service signatures.
- `frontend/dist/` is build output and gitignored.

## Icons

- `icons/icon.svg` is the canonical icon and the only source of truth for the artwork (organization convention: `docs/repository-conventions.md` in the private agents repo). It must stay a real vector SVG — never embed a bitmap.
- Variants live in `icons/` (`icon-mark.svg`, `icon-favicon.svg`). Platform artifacts (`png/`, `appicon.png`, `.ico`, `.icns`) are generated from the canonical art and are never edited by hand; `frontend/public/anvil.svg` is a copy of `icon-favicon.svg`.
- Regeneration steps are in `icons/README.md`; build tooling keeps its own copies under `build/` where Wails expects them. `build/windows/icon.ico`, `build/darwin/icons.icns` and `build/darwin/Assets.car` are generated by every build (`generate:icons`) and gitignored — never commit them.

## Build artifacts

- Do not commit binaries. `.gitignore` covers `bin/` and `anvil.exe`, but **not** the Linux `anvil` or `anvil-server` binaries: `go build .` writes `anvil` in the repo root, so delete it after building.
- Non-desktop (iOS/Android) targets were removed; do not re-add them.

## Quirks

- Instance creation skips server install when `SkipServerInstall` is true (used by modpack install).
- A restore never deletes before it can replace: the archive is extracted into a `.restore-*` directory beside `server/`, the live world is backed up first (so a restore is undoable), and only then are the archive's top-level entries swapped in by rename. A failed or corrupt restore leaves `server/` untouched. `backup_keep` (default 10, 0 = keep all) is enforced after each successful backup, which is what stops scheduled backups from filling the disk.
- The desktop quit flow lives in `quit_prompt.go`: a `WindowClosing` hook cancels the close and asks via a native dialog, and `Options.ShouldQuit` routes Cmd+Q/menu quit back through `window.Close()` so there is one prompt. `confirmed`/`stopping` guard the hook — without them the app can either quit mid-stop or be left unclosable. Server logs rotate at 5 MB keeping one `.1` generation; `crash-*.log` reports are capped at 10 per instance; `cache/uploads` and `cache/downloads` are swept by age (`fsutil.Sweep`).
- Update restart: `state.RequestRestart` is installed by `gui_run.go`, `quit_prompt.requestRestart` quits, and `quitPrompt.afterShutdown` (Wails `PostShutdown`) relaunches the executable captured at startup. Never call `os.Executable()` at relaunch time: after a self-replace on Linux it resolves to the deleted old inode.
- Server jars and installer jars go through `internal/core/jarcache` (`<data>/cache/jars`): objects are addressed by SHA-256, keyed per source, re-verified on every reuse, and evicted by LRU under `jar_cache_mb`. `CopyInto` always copies out — never move or hardlink a cache object into an instance, and never run an installer from the cache, because installers write beside themselves.
- The Minecraft EULA is never accepted implicitly: `eula.txt` is written `true` only by `Manager.AcceptEULA` (GUI prompt, `--accept-eula`, or `anvil instance accept-eula`), and `Manager.Start` refuses an instance whose record and `eula.txt` both lack an acceptance. An existing `eula=true` is adopted and recorded, so hand-edited files keep working. Bump `EULAURL` rather than inventing new acceptance state.
- Java runtimes live in stable per-major slots under `<data>/java/runtimes/temurin-<major>/`, each with a `runtime.json`; `java.Manager.List()` reads them.
- RCON password/port come from the instance record; `RCONEnabled` (`rcon_enabled`) drives the managed `enable-rcon` key, and `rconClient`/`SendCommand` refuse with `ErrRCONDisabled` when it is off. Vanilla RCON always listens on every interface, so disabling it is the only way to close the port; a cross-process stop then falls back to a signal.
- Web auth is one token: `handleLogin` is rate limited per client (`login.go`: 10 failures, then 5 minutes), the session cookie holds the token itself, and it is only marked `Secure` when the request is TLS (`r.TLS` or `X-Forwarded-Proto`) because Anvil serves plain HTTP. A 401 from `/api/call` or `/api/upload` makes the frontend reload into the login screen.
- The web bridge is an allowlist (`internal/web/methods.go`): a service method must be listed there to be callable over HTTP, so a new method is not exposed by default. `TestWebMethodsMatchServices` fails if the list and the registered services drift. Desktop-only `Pick*` helpers stay off it; the browser uses `FileService.ListPath` instead.
- Process state is not only in memory: `serverproc` consults `procreg` under `<data>/run`. A server started by another process (or a crashed GUI/CLI) is still visible, stoppable and loggable.
- `anvil instance start` runs in the foreground and blocks until the server stops; `anvil instance stop` from another terminal stops it.
- Server output is persisted to `<data>/logs/<id>.log`; `Logs` falls back to tailing that file when no local process handle exists.
- `anvil gui` launches the desktop app: `main.go` intercepts a leading `gui` argument before Cobra sees it.
