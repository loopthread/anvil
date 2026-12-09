# Anvil — Project Plan

> Minecraft server manager: shared Go core with a Wails v3 desktop GUI and a
> headless Cobra CLI.
> Status: M0–M3 and M5 complete; M4 (release polish) in progress; M6 (web UI)
> planned.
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
| Data directory | `--data-dir`, `ANVIL_DATA_DIR`, a saved GUI override (`location.toml`), or the OS user data dir |
| License | MIT |

## Goals

- One codebase: the GUI and CLI never diverge.
- Reproducible, isolated instances with managed Java runtimes.
- First-class Modrinth modpacks.
- Cross-platform: Windows/Linux (amd64), macOS (arm64).

Non-goals for now: a multi-tenant hosting control plane, mod development
tooling, Bedrock servers and OS-level service installation.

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
(`-tags server`, CLI only, no GUI dependencies). The headless build is planned
to also serve a web UI.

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
    gui/services/         # Wails-bound services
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
- App self-update: not started. Java update checking is implemented
  (`java.Manager.CheckUpdates`, surfaced in Settings); loader updates are not.
- Packaging: Wails-generated tasks exist for Windows NSIS/MSIX, Linux
  AppImage/deb/rpm/AUR and macOS dmg (`task package`), but there is no release
  pipeline or published artifact yet.
- Docker image for headless server mode: `build/docker/Dockerfile.server` with
  `task build:docker` / `task run:docker`; not yet in CI or documented in the
  README.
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

### M6 — Web UI (planned)
- Serve a web equivalent of the desktop app from the headless/server build, so
  an Anvil host can be managed remotely from a browser.
- Reuse the existing Vue frontend and add an HTTP/WebSocket transport over the
  GUI service layer instead of the Wails bindings.
- Authentication, and clear rules for multiple users touching the same
  instances, before it listens on a network interface.

## Open decisions

1. Auto-update mechanism: self-update the binary or defer to OS package managers?
2. Web UI transport and auth model: HTTP/WebSocket bridge over the services;
   single-user token vs. accounts and per-instance permissions?
3. Telemetry/crash reporting: opt-in, or none? (currently none)
4. Offline/air-gapped support: import a download cache instead of fetching.

## Testing

- Unit and integration tests:
  `go test -tags server . ./internal/core/... ./internal/cli/... ./internal/state/...`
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
