# Anvil — Project Plan

> Minecraft server manager: shared Go core with a Wails v3 desktop GUI and a
> headless Cobra CLI.
> Status: M0–M3 and M5–M6 complete; M4 (release polish) in progress.
> Pre-release: no backwards compatibility is promised until the first release
> (see AGENTS.md).

## Decisions

| Area | Decision |
|---|---|
| Module | `github.com/loopthread/anvil` |
| GUI | Vue 3 + TypeScript + Vite on Wails v3 |
| CLI | One binary: `anvil`, `anvil gui`, `anvil instance\|java\|modpack …` |
| Loaders | Vanilla, Fabric, Quilt, Forge, NeoForge via their official installers |
| Persistence | SQLite index + TOML per instance; instance files stay authoritative |
| Java | Eclipse Temurin JREs, one stable runtime slot per major version |
| Server control | stdin/stdout pipes + RCON + on-disk process registry |
| Modpacks | Modrinth |
| Web UI | Browser frontend over HTTP, SSE progress and a single login token (no multi-user accounts) |
| Self-update | GitHub Releases: `stable` follows tags, opt-in `unstable` is rebuilt from every push to main; raw binaries self-replace after SHA256 verification, packaged installs (.deb/.rpm, NSIS, .app, Docker) notify only |
| Data directory | `--data-dir`, `ANVIL_DATA_DIR`, a saved GUI override (`location.toml`), or the OS user data dir |
| License | MIT |

## Goals

- One codebase: the GUI and CLI never diverge.
- Reproducible, isolated instances with managed Java runtimes.
- First-class Modrinth modpacks.
- Cross-platform: Windows/Linux (amd64), macOS (arm64).

Non-goals for now: a multi-tenant hosting control plane, multi-user web
accounts, mod development tooling, Bedrock servers and OS-level service
installation.

## Architecture

- `internal/core` is the shared library and must not import Wails, Cobra or
  frontend code; `internal/cli`, `internal/gui/services` and `internal/state`
  are thin adapters over it.
- Core communicates through `internal/core/events`. `internal/core/progress`
  publishes structured task events (stage, bytes/files, step counts, phase,
  cancellation); the CLI renders them and the GUI forwards them to Vue.
- Long-running work (downloads, extraction, installs, backups, exports) runs
  with a cancellable context owned by its progress task.
- Running servers are described on disk (`internal/core/procreg`), so CLI and
  GUI processes can see, stop and read each other's servers.
- `internal/core/safepath` guards every zip/tar entry written by extraction.

Build variants: desktop (default tags, GUI + CLI) and headless
(`-tags server`, CLI + web server, no GUI dependencies; add `web` to embed the
frontend in the binary). The headless build can also serve the web UI.

## Repository layout

```
anvil/
  main.go                 # entrypoint; no args or "gui" launches the GUI
  gui_run.go              # desktop entry (!server)
  gui_run_server.go       # headless entry (server)
  internal/
    core/                 # shared library
      archive/ download/ events/ fsutil/ httpx/ progress/  # I/O and progress plumbing
      backup/ config/ instance/ java/ modpack/ mods/ modmeta/ settings/
      procreg/ providers/ rcon/ safepath/ serverfiles/ serverproc/ store/
    cli/                  # Cobra commands + terminal progress renderer
    gui/services/         # Wails-bound services (dialogs desktop only)
    web/                  # HTTP bridge for the browser UI
    state/                # global wiring (state.Init)
  frontend/               # Vue 3 + TS + Vite (src/{views,components,lib})
  docs/
```

The data directory layout (`config.Paths`) is documented in README.md.

## Milestones

### M0 — Bootstrap (done)
Module layout, MIT license, app shell and navigation.

### M1 — Instances, Java, server control (done)
Instance CRUD, SQLite store, Temurin JRE download/verification/extraction,
Mojang-driven Java selection, vanilla/Fabric/Quilt/Forge/NeoForge installers,
process manager (start/stop/restart, crash detection), console, RCON and CPU/RAM
stats.

### M2 — Modpacks (done)
Provider interface for Modrinth, `.mrpack` install, update/sync/export,
progress reporting.

### M3 — Operations and polish (done)
Player management and whitelist/ops, backups (manual and scheduled) with
restore and crash-report viewer, log search and persisted logs, dashboard,
multi-process registry, config file browser and `server.properties` editor.

### M4 — Release polish (in progress)
- App self-update: implemented (`internal/core/update`). Checks GitHub
  Releases on GUI/web startup (24h-throttled, opt-out in Settings) and via
  `anvil update [--check] [--channel stable|unstable]`. The `unstable`
  channel tracks the moving prerelease that `.github/workflows/unstable.yml`
  rebuilds from every push to main that changes code (version
  `<base>-unstable.<date>.<sha>`, base from `.release-please-manifest.json`,
  commit stamped at build time). Raw binaries verify SHA256SUMS/the asset
  digest and replace themselves; packaged and Docker installs only get a
  release-page link. Java update checking is implemented
  (`java.Manager.CheckUpdates`, surfaced in Settings); loader updates are not.
- Packaging/release pipeline (`.github/workflows/release.yml`, builds via
  `scripts/release.sh`): merging the release-please release PR tags
  `vX.Y.Z` and builds server binaries
  (all targets, CGO=0), desktop binaries via the wails-cross Docker image
  (linux/arm64 on a native ARM runner), Linux .deb/.rpm, a Windows NSIS
  installer and a macOS .app/.dmg (native runners), publishes a multi-arch
  Docker image to GHCR and creates a GitHub Release through the shared
  `publish.yml` workflow with `manifest.json` and `SHA256SUMS.txt`.
  `workflow_dispatch` with a version input is a publish-nothing dry run.
  Artifacts are unsigned (no signing certificates configured); integrity
  rests on TLS to GitHub plus the per-release SHA256SUMS.txt the updater
  verifies. Pushes to main additionally publish the `unstable` prerelease
  (`.github/workflows/unstable.yml`, raw archives only). Linux
  AppImage/AUR packaging tasks exist but are not wired into the release
  workflow.
- Docker image for headless server mode: `build/docker/Dockerfile.server`
  builds the frontend in a Node stage and embeds it in the `server,web`
  binary; `task build:docker` / `task run:docker`.
- Documentation and onboarding: README, AGENTS.md and this plan are current.
- Core test coverage: every core package has tests except `httpx`, including
  `safepath`, `procreg`, `serverproc`, `instance`, `java`, `progress`,
  `download`, `archive`, `store`, `backup`, `config`, `rcon`, the modpack
  parser/exporter and the Modrinth provider.

### M5 — Mod management and local imports (done)
- Mod jar metadata (`fabric.mod.json`, `quilt.mod.json`, `mods.toml`,
  `mcmod.info`) with loader and client/server side detection.
- A Mods tab for modded instances: enable/disable, add, remove, and Modrinth
  identification by file hash.
- Prism Launcher instance import (desktop GUI only), skipping client-only mods.
- Server pack zip import with best-effort MC/loader detection.

### M6 — Web UI (done, single-user)
- `anvil web` serves the frontend from the headless build; `-tags server,web`
  embeds it so the binary stays self-contained (the desktop build always embeds
  it).
- The Vue app keeps its components and bindings but switches to an HTTP
  transport (`/api/call`) with SSE progress (`/api/events`) when the server
  injects `window.__ANVIL_WEB__` into index.html.
- Token login page; the token comes from `--token` / `ANVIL_WEB_TOKEN` or is
  generated once into `<data>/web-token`. Loopback is the default listen
  address.
- Server-side path picker plus file uploads replace the native dialogs in the
  browser.
- Multi-user accounts are explicitly out of scope; WebSocket is unnecessary
  because events are one-way (SSE reconnects on its own).

## Open decisions

1. Telemetry/crash reporting: opt-in, or none? (currently none)
2. Offline/air-gapped support: import a download cache instead of fetching.

## Testing

- Unit and integration tests:
  `go test -tags server . ./internal/core/... ./internal/cli/... ./internal/state/... ./internal/web/...`
  (the CI scope; the GUI service layer needs Wails' GTK/WebKit libraries, so it
  is excluded).
- Integration tests use a temp data dir, real SQLite and fake HTTP providers.
- Manual E2E smoke: create a vanilla instance, start it, query RCON, stop it.
- Frontend: `pnpm build` type-checks with `vue-tsc` and builds; component tests
  (Vitest) are still planned.

## Definition of done

- Compiles on all target platforms and tests pass.
- Documentation reflects the change.
- No placeholder or demo code remains.
- A manual smoke test is recorded.
