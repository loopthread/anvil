# AGENTS.md

## Project

Anvil is a Minecraft server manager: Go core + Wails v3 GUI + Cobra CLI.

- `main` is protected: work on a branch and open a PR (squash-merged); do
  not push to `main` directly.
- Instruction sources beyond this file: `README.md` (user-facing),
  `frontend/README.md`, and `icons/README.md`. `docs/PROJECT_PLAN.md` is a
  historical plan whose header/status predate 0.1.0 — trust code and
  workflows over it where they disagree.

## Compatibility and user data

- 0.1.0 is released. No compatibility promise is documented beyond SemVer
  release tags (see Releases), but
  treat existing on-disk user data as real: instance directories,
  `server.properties`, backups and the database. Prefer additive
  migrations over format breaks (see Data).

## Commands

- Frontend first (the desktop binary and `server,web` builds embed
  `frontend/dist`): from `frontend/`, `pnpm install` then `pnpm build`
  (`vue-tsc` type-check, then Vite).
- Desktop: `go build .`. Headless: `go build -tags server -o anvil-server .`
  (`task build:server` writes `bin/anvil-server` with `server,production`
  tags; `task build:web` writes the same path with `server,web`, embedding
  the frontend in a single binary).
- Dev GUI: `task dev` (Wails; Vite on port 9245, override with
  `WAILS_VITE_PORT`).
- Tests/vet: `go test -tags server . ./internal/core/... ./internal/cli/... ./internal/state/... ./internal/web/...`
  (same scope for `go vet`). Single test:
  `go test -tags server -run TestWebMethodsMatchServices ./internal/web/`.
- Plain `go test ./...` fails without Wails' GTK/WebKit development
  libraries because `internal/gui/services` imports Wails; CI uses the
  server-tagged scope above. There is no lint config — vet, tests, and the
  frontend build are the verification steps.
- Web UI: `anvil web --addr 127.0.0.1:8080` (token from `--token`,
  `ANVIL_WEB_TOKEN`, or `<data>/web-token`; a plain `-tags server` build
  serves the `--assets` dir, default `frontend/dist`, from disk).
- Docker image: `docker build -t anvil -f build/docker/Dockerfile.server .`
  (multi-stage: Node builds the frontend, Go builds `server,web`; keep the
  runtime base glibc-capable — the downloaded Temurin JRE will not exec on
  `distroless/static`).
- Regenerate Wails bindings from the repo root after changing service
  signatures: `wails3 generate bindings -clean=true -ts -i`.
- Local release builds: `scripts/release.sh stamp|frontend|server|desktop|desktop-linux|checksums|verify|smoke|all`
  (`desktop` builds the unstable raw desktop archives; `desktop-linux` builds
  the stable Linux `.tar.gz` + AppImage pair; CI's `release.yml` and
  `unstable.yml` call the same script; see Releases).
- Docs-only changes (root `*.md`, `docs/**`) skip CI/unstable code jobs
  by design (`changes` gate) — skipped checks on a docs PR are expected.
  Nested Markdown (e.g. `icons/README.md`, `frontend/README.md`) counts
  as code.
- The CLI parses `--data-dir` only during command execution: `state.Init`
  runs in `PersistentPreRunE` (and in `gui_run.go` for the GUI). Do not
  call `state.Init` before flags are parsed.

## Architecture

- `internal/core/*` is the shared library and must not import Wails,
  Cobra, or frontend packages. `internal/cli`, `internal/gui/services`
  and `internal/state` are thin adapters over core.
- Entrypoints split by build tag: `gui_run.go` (`!server`, embeds
  `frontend/dist`, registers GUI services — add new services there),
  `web_assets.go` (`server,web`, embeds `frontend/dist` for headless), and
  `gui_run_server.go` (`server`, where a bare `anvil` prints help).
  `main.go` intercepts a leading `gui` argument before Cobra sees it.
  Headless builds compile the GUI service layer only because dialogs are
  stubbed under `-tags server`; the web UI replaces them with
  `FileService` + `PathPicker` and `/api/upload`.
- Global runtime state lives in `internal/state` (`state.Init`).
  `state.AppVersion`/`AppCommit` are set from `cli.Version`/
  `cli.EffectiveCommit()` before `state.Init` (CLI: `PersistentPreRunE`;
  GUI: `gui_run.go`) — the updater reads them.
- `internal/core/procreg` is the on-disk process registry and
  `serverproc.Manager` owns process state through it, so a server started
  by another process (or a crashed GUI/CLI) is still visible, stoppable
  and loggable from the CLI or GUI.
- `internal/core/safepath` guards archive extraction; always use
  `safepath.Join` for zip/tar entry names.
- `internal/core/progress` publishes structured task events on the event
  bus; the GUI bridges them to the frontend as `anvil:progress` and the
  CLI renders them to stderr.
- `internal/web` serves the browser UI (`anvil web`): a JSON-RPC bridge
  over the same GUI services, SSE progress events and token auth.
  `frontend/src/lib/web.ts` switches the Vue app to that transport when
  the server injects `window.__ANVIL_WEB__`; keep all registrations in
  sync: `gui_run.go`, `webServices()` in `internal/web/server.go`, and
  `frontend/src/lib/web.ts` plus its `api.ts` exports (`FileService` is
  web-only in the latter two). Shared instance state lives in
  `frontend/src/lib/store.ts` — reuse it, don't duplicate.
- `internal/core/update`: `stable` follows tags; opt-in `unstable`
  follows the moving prerelease rebuilt from `main`. Stable desktop assets
  use the exact release-contract §8 names (`anvil-<version>-windows-amd64.exe`,
  `-macos-arm64.dmg`, `-linux-{x86_64,arm64}.{AppImage,tar.gz}`); unstable
  desktop builds keep the raw `-desktop-<os>-<arch>` archives. Raw binaries
  (server, stable Linux desktop `.tar.gz`, unstable archives) self-replace
  after SHA256 verification against `manifest.json`; packaged Linux AppImage,
  Windows installer, macOS `.dmg` and Docker installs notify only. CLI is
  `anvil update`; GUI is `UpdateService` (in `gui_run.go` and
  `internal/web/server.go`); settings live in GUI Settings.

## Data and persistence

- Data dir resolves via `--data-dir`, then `ANVIL_DATA_DIR`, then a saved
  override in `<config>/anvil/location.toml` (written when the GUI changes
  the data directory), then the OS default.
- Layout (`config.Paths`): `config.toml`, `anvil.db`,
  `instances/<id>/` (`instance.toml` + `server/`), `java/runtimes/`, `cache/`,
  `backups/`, `run/` (process registry), `logs/` (persisted server
  output). The generated web login token lives in `web-token`.
- SQLite uses `modernc.org/sqlite` (pure Go). Schema migrations are in
  `internal/core/store/store.go`; add columns with
  `ALTER TABLE ... ADD COLUMN` (errors ignored) — additive only, per
  Compatibility above.
- `WriteServerProperties` merges Anvil-managed keys (`server-port`, RCON
  settings, `motd`) into an existing `server.properties`; it must never
  overwrite the whole file.

## Minecraft, Java, and modpacks

- Minecraft versions come from Mojang's version manifest
  (`internal/core/instance/versions.go`).
- Prefer `instance.ResolveRequiredJava(ctx, mc)` (Mojang metadata) over
  the `RequiredJava(mc)` heuristic, which is only a fallback when the
  network is unavailable.
- Do not add loaders without a real installer in `instance.InstallServer`;
  only vanilla, Fabric, Quilt, Forge and NeoForge are supported.
- Modrinth is the only modpack provider
  (`internal/core/providers/modrinth`) and needs no API key. The provider
  is inferred at runtime by probing `GetVersions`; there is no stored
  provider field.
- `internal/core/modmeta` reads mod jar metadata (Fabric/Quilt/Forge/
  NeoForge) and hashes; `internal/core/mods` owns each instance's mods
  directory. Native file/folder dialogs live in `internal/gui/services`
  (desktop only); the import logic itself is in
  `internal/core/modpack/import.go`.

## Generated code, icons, and artifacts

- `frontend/bindings/` is generated by Wails but committed — do not
  hand-edit; regenerate after changing Go service signatures (see
  Commands). `frontend/dist/` is build output and gitignored.
- `icons/icon.svg` is the canonical icon and only source of truth
  (organization convention: `docs/repository-conventions.md` in the
  private agents repo). It must stay a real vector SVG — never embed a
  bitmap. `icons/README.md` lists the variants, generated platform
  artifacts, and regeneration steps — never hand-edit the artifacts.
  `build/windows/icon.ico`, `build/darwin/icons.icns` and
  `build/darwin/Assets.car` are generated by every build and
  gitignored — never commit them.
- Do not commit binaries: `.gitignore` covers `bin/` and `anvil.exe`,
  but not the Linux `anvil`/`anvil-server` that `go build` writes in the
  repo root — delete them after building. Non-desktop (iOS/Android)
  targets were removed; do not re-add them.

## Releases

- Every commit and PR title follows Conventional Commits; PR titles
  become commit messages on squash merge.
- `release-please` owns version bumps and `CHANGELOG.md` via the shared
  `loopthread/workflows` workflow — never hand-edit versions or the
  changelog. The binary's version is build-stamped (`-X
  …/internal/cli.Version`/`Commit`, `VITE_ANVIL_VERSION`, and
  `scripts/release.sh stamp` for packaging metadata; restore stamped
  files with `git checkout -- build/<file>`). The `0.1.0-dev` defaults
  in code and `frontend/package.json` are dev fallbacks, not release
  sources. Stamp puts the numeric `X.Y.Z` core in the Windows numeric
  fields (`info.json` `file_version`, `INFO_PRODUCTVERSION`) because
  NSIS appends `.0` for `VIFileVersion`; full version elsewhere.
- Merging the release PR only lands the bump; a stable release publishes
  only when a maintainer pushes the `vX.Y.Z` tag manually — agents never
  push release tags. Pushes to `main` that change code publish the
  moving `unstable` prerelease (`unstable.yml`); stable releases are
  published by the shared `publish.yml` workflow on tag push. Every
  release carries `manifest.json`, which the updater treats as
  authoritative for version, commit and asset checksums.
- Stable desktop releases publish exactly the release-contract §8 matrix:
  Windows x86_64 NSIS installer `anvil-<version>-windows-amd64.exe`,
  macOS arm64 `anvil-<version>-macos-arm64.dmg`, and Linux
  `anvil-<version>-linux-{x86_64,arm64}.AppImage` + `.tar.gz` (the `.tar.gz`
  contains `anvil`). No raw Windows/macOS archives, `.deb`/`.rpm` packages,
  or other desktop architectures are published. Server binaries keep
  `anvil-<version>-server-<os>-<arch>`; unstable publishes raw
  `anvil-<version>-desktop-<os>-<arch>` archives only.
- Release builds go through `scripts/release.sh` (see Commands). The
  source commit is stamped via `-X …/internal/cli.Commit` everywhere
  (script, Dockerfiles, `build/*/Taskfile.yml` BUILD_FLAGS). Linux/arm64
  desktop needs a native arm64 host — or `ALLOW_CROSS_EMULATION=1` with
  binfmt/QEMU for the unstable raw archives (see `desktop-linux-arm64` in
  `release.yml`, which builds the stable AppImage + `.tar.gz` on
  `ubuntu-24.04-arm`). The checksums job runs `scripts/release.sh verify`
  to enforce the exact stable asset matrix before publishing.

## Quirks

- Instance creation skips server install when `SkipServerInstall` is
  true (used by modpack install).
- A restore never deletes before it can replace: extract into a
  `.restore-*` directory beside `server/`, back up the live world first
  (undoable), then swap the archive's top-level entries in by rename; a
  failed or corrupt restore leaves `server/` untouched. `backup_keep`
  (default 10, 0 = keep all) is enforced after each successful backup.
- The desktop quit flow lives in `quit_prompt.go`: a `WindowClosing`
  hook cancels the close and asks via a native dialog, and
  `Options.ShouldQuit` routes Cmd+Q/menu quit back through
  `window.Close()` so there is one prompt. `confirmed`/`stopping` guard
  the hook — without them the app can either quit mid-stop or be left
  unclosable.
- Server logs rotate at 5 MB keeping one `.1` generation; `crash-*.log`
  reports are capped at 10 per instance; `cache/uploads` and
  `cache/downloads` are swept by age (`fsutil.Sweep`).
- Update restart: `state.RequestRestart` is installed by `gui_run.go`,
  `quit_prompt.requestRestart` quits, and `quitPrompt.afterShutdown`
  (Wails `PostShutdown`) relaunches the executable captured at startup.
  Never call `os.Executable()` at relaunch time: after a self-replace on
  Linux it resolves to the deleted old inode.
- Server jars and installer jars go through `internal/core/jarcache`
  (`<data>/cache/jars`): objects are addressed by SHA-256, keyed per
  source, re-verified on every reuse, and evicted by LRU under
  `jar_cache_mb`. `CopyInto` always copies out — never move or hardlink
  a cache object into an instance, and never run an installer from the
  cache, because installers write beside themselves.
- The Minecraft EULA is never accepted implicitly: `eula.txt` is written
  `true` only by `Manager.AcceptEULA` (GUI prompt, `--accept-eula`, or
  `anvil instance accept-eula`), and `Manager.Start` refuses an instance
  whose record and `eula.txt` both lack an acceptance. An existing
  `eula=true` is adopted and recorded, so hand-edited files keep
  working. Bump `EULAURL` rather than inventing new acceptance state.
- Java runtimes live in stable per-major slots under
  `<data>/java/runtimes/temurin-<major>/`, each with a `runtime.json`;
  `java.Manager.List()` reads them.
- RCON password/port come from the instance record; `RCONEnabled`
  (`rcon_enabled`) drives the managed `enable-rcon` key, and
  `rconClient`/`SendCommand` refuse with `ErrRCONDisabled` when it is
  off. Vanilla RCON always listens on every interface, so disabling it
  is the only way to close the port; a cross-process stop then falls
  back to a signal.
- Web auth is one token: `handleLogin` is rate limited per client
  (`login.go`: 10 failures, then 5 minutes), the session cookie holds
  the token itself, and it is only marked `Secure` when the request is
  TLS (`r.TLS` or `X-Forwarded-Proto`) because Anvil serves plain HTTP.
  A 401 from `/api/call` or `/api/upload` makes the frontend reload into
  the login screen.
- The web bridge is an allowlist (`internal/web/methods.go`): a service
  method must be listed there to be callable over HTTP, so a new method
  is not exposed by default. `TestWebMethodsMatchServices` fails if the
  list and the registered services drift. Desktop-only `Pick*` helpers
  stay off it; the browser uses `FileService.ListPath` instead.
- `anvil instance start` runs in the foreground and blocks until the
  server stops; `anvil instance stop` from another terminal stops it.
- Server output is persisted to `<data>/logs/<id>.log`; `Logs` falls
  back to tailing that file when no local process handle exists.
