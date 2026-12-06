# Anvil — Project Plan

> Minecraft server manager in Go with a Wails v3 GUI and a headless CLI.
> Status: M0–M3 implemented; M4 (packaging, auto-update, release) in progress.
> Sections below are kept up to date with the implementation.

## 0. Decision log (confirmed)

| Area | Decision |
|---|---|
| Module path | `codeberg.org/loopthread/anvil` |
| GUI framework | Vue 3 + TypeScript + Vite (Wails v3) |
| CLI shape | One binary, subcommands (`anvil`, `anvil instance …`) |
| Loaders | Vanilla, Fabric, Forge (official installers); no Quilt/NeoForge yet |
| Persistence | SQLite (index) + TOML manifests per instance |
| Java provider | Eclipse Temurin only (8/17/21/25, amd64+arm64) |
| MVP scope | Instances + Java + vanilla/Forge/Fabric server control |
| Config format | TOML |
| Data directory | Configurable, default OS user data dir (`ANVIL_DATA_DIR` / `--data-dir`) |
| Server control | stdin/stdout pipe + RCON + on-disk process registry |
| CurseForge auth | `CURSEFORGE_API_KEY` environment variable (no shipped key) |
| License | MIT |

Remaining open questions are in §9.

---

## 1. Goals & non-goals

### Goals
- One codebase, shared core: GUI (Wails) and CLI never diverge.
- Reproducible, isolated instances (own dir, own config, own Java).
- First-class modpacks: search, import, update, sync, export across CurseForge and Modrinth.
- Zero host Java dependency: Anvil downloads/manages Temurin.
- Cross-platform: Windows/Linux (amd64), macOS (arm64).

### Non-goals (v1)
- Hosting/multi-tenant web control plane.
- Mod development tooling.
- Bedrock edition servers.
- Automatic OS-level service installation (may revisit).

---

## 2. High-level architecture

```
┌────────────────────────────────────────────────────────────┐
│                    anvil (single binary)                   │
│  main.go: dispatch by subcommand                           │
│  ┌──────────────┐  ┌──────────────────────────┐            │
│  │ GUI (Wails)  │  │ CLI (cobra)              │            │
│  │ Vue frontend │  │ progress + console output│            │
│  └──────┬───────┘  └────────────┬─────────────┘            │
│         │                       │                          │
│         └───────────┬───────────┘                          │
│                     │                                      │
│              internal/core  (shared library)               │
│ instance · java · serverproc · procreg · modpack · store   │
└────────────────────────────────────────────────────────────┘
```

- `internal/core` must not import Wails, cobra, or frontend packages.
- GUI/CLI are thin adapters over core.
- Core communicates via an event bus (`internal/core/events`) so progress/logs
  can stream to any frontend.
- Running server processes are described on disk (`internal/core/procreg`,
  `<data>/run`), so separate CLI and GUI processes can see, stop and read the
  logs of each other's servers.

### Build variants
- **Desktop** (default tags): GUI + CLI in one binary.
- **Headless** (`-tags server`): CLI-only binary, no GUI dependencies. Used for
  Linux servers / Docker. (There is no HTTP/web server mode yet.)

---

## 3. Repository layout

```
anvil/
├── main.go                        # entrypoint + subcommand dispatch
├── gui_run.go                     # desktop entrypoint (!server)
├── gui_run_server.go              # headless entrypoint (server)
├── go.mod                         # codeberg.org/loopthread/anvil
├── internal/
│   ├── core/
│   │   ├── backup/                # world zip backups, restore, scheduler
│   │   ├── config/                # data-dir resolution, paths
│   │   ├── events/                # pub/sub for progress/logs
│   │   ├── instance/              # instance model, lifecycle, installers, versions
│   │   ├── java/                  # Temurin discovery/download/extract
│   │   ├── modpack/               # provider interface + install/update/sync/export
│   │   ├── procreg/               # on-disk process registry (PID files)
│   │   ├── providers/
│   │   │   ├── curseforge/
│   │   │   └── modrinth/
│   │   ├── rcon/                  # RCON client
│   │   ├── safepath/              # archive path-traversal guard
│   │   ├── serverproc/            # process manager, logs, registry integration
│   │   └── store/                 # SQLite schema
│   ├── cli/commands/              # cobra commands
│   ├── gui/services/              # Wails-bound service structs
│   └── state/                     # global runtime wiring
├── frontend/                      # Vue 3 + TS + Vite
│   ├── src/{views,components,lib}/
│   └── bindings/                  # generated Wails bindings
├── docs/
│   └── PROJECT_PLAN.md
└── build/                         # Wails build assets
```

---

## 4. Data directory & persistence

### Resolution order
1. `--data-dir` flag
2. `ANVIL_DATA_DIR` env var
3. OS default (via `adrg/xdg`):
   - Windows: `%AppData%/Anvil`
   - Linux: `$XDG_DATA_HOME/anvil` (fallback `~/.local/share/anvil`)
   - macOS: `~/Library/Application Support/Anvil`

### Layout
```
<data>/
  anvil.db                    # SQLite (instances, mods, java, modpacks)
  instances/
    <id>/
      instance.toml           # name, mc version, loader, ports
      server/                 # minecraft server root (cwd for the process)
        mods/, config/, world/, logs/, server.properties
  java/
    temurin/<version>-<arch>/
  cache/
    downloads/                # installer and server jar downloads
    modpacks/                 # provider metadata cache
    exports/                  # exported modpack archives
  backups/
    <id>/                     # world backup zips
  run/
    <id>.json                 # live process registry entry
  logs/
    <id>.log                  # persisted server console output
```

### SQLite (modernc.org/sqlite, pure Go)
Tables: `instances`, `java_runtimes`, `modpacks`, `installed_mods`,
`download_cache`. Instance files remain authoritative for per-instance config;
the DB is the index/search layer. Migrations are additive `ALTER TABLE`
statements in `internal/core/store/store.go`.

### TOML
Used for `instance.toml` (human-editable). `config.toml` is reserved for global
settings (`config.Paths.Config`) but not yet written.

---

## 5. Core domain model

```go
type Instance struct {
    ID                  string
    Name                string
    MCVersion           string
    Loader              LoaderKind // vanilla | forge | fabric
    LoaderVersion       string
    JavaID              string     // FK to java runtimes on disk
    Port                int        // server port
    RCONPort            int        // port + 10
    RCONPassword        string     // generated with crypto/rand
    MemoryMB            int
    ModpackID           string
    ModpackVersion      string
    BackupIntervalHours int
    CreatedAt           time.Time
    UpdatedAt           time.Time
}

type Runtime struct { // core/java
    ID      string
    Vendor  string // temurin
    Version string
    Major   int    // 8/17/21/25
    Arch    string
    Path    string
}
```

Modpack project/version models live in `internal/core/modpack/modpack.go`.

---

## 6. Feature milestones

### M0 — Bootstrap ✅
- Module rename, package layout, MIT license, app shell + nav.

### M1 — Instances, Java, server control ✅
- Data dir resolution; SQLite store + instance CRUD.
- Temurin download/extract/verify for 8/17/21/25 (amd64/arm64, win/linux/mac).
- Java version selection from Mojang metadata (heuristic fallback).
- Instance creation: pick MC version, loader, auto-download server jar
  (vanilla/Fabric/Forge installers).
- Process manager: start/stop/restart, stdin pipe, stdout/stderr capture,
  crash detection, auto-restart support.
- Console (GUI + CLI `instance console`), RCON client, CPU/RAM stats.

### M2 — Modpacks: Modrinth + CurseForge ✅
- Provider interface: `Search`, `GetVersions`, `Install`, `CheckUpdate`.
- Modrinth `.mrpack` import (index + overrides).
- CurseForge modpack zip (manifest.json) import.
- Install pipeline, update/sync, export to both formats.
- Progress events.

### M3 — Operations & polish ✅
- RCON command palette, player management, whitelist/ops.
- Backups (world zip, scheduled), restore, crash report viewer.
- Log search/filter, persisted logs.
- Multi-instance dashboard.
- On-disk process registry for multi-process CLI/GUI operation.

### M4 — Polish & release (in progress)
- Auto-update (app + Java + loaders) — not started.
- Packaging: Windows installer/MSIX, Linux (deb/rpm/appimage), macOS dmg — pending.
- Docker image for headless server mode — pending.
- Docs + onboarding — README and this plan updated.
- Test coverage ≥ 70% on core — early (safepath, procreg, serverproc,
  instance helpers covered).

---

## 7. Provider interface

```go
type Provider interface {
    ID() ProviderKind
    Search(ctx context.Context, f SearchFilters) ([]Project, error)
    GetVersions(ctx context.Context, projectID, mcVersion string, loader instance.LoaderKind) ([]Version, error)
    Install(ctx context.Context, serverDir string, v Version, progress func(string)) error
    CheckUpdate(ctx context.Context, inst instance.Instance) (Version, bool, error)
}
```

Each provider lives in `internal/core/providers/<name>`. Modpack format
parsers (`.mrpack`, CurseForge manifest) live in the provider `Install`
implementations.

---

## 8. CLI surface (cobra)

```
anvil [--data-dir PATH] [gui]
anvil version

anvil instance list
anvil instance create --name --mc [--loader --loader-version --port --memory]
anvil instance start|stop|restart|delete ID
anvil instance send ID "command"
anvil instance logs ID
anvil instance console ID
anvil instance backups ID
anvil instance backup ID
anvil instance restore ID [--file PATH]
anvil instance players ID
anvil instance rcon ID "command"
anvil instance crashlogs ID

anvil java list
anvil java install [--major 8|17|21|25]
anvil java remove ID

anvil modpack search QUERY [--provider --mc --loader --limit]
anvil modpack versions PROJECT-ID [--provider --mc --loader]
anvil modpack install PROVIDER PROJECT-ID VERSION-ID [--name --port --memory]
anvil modpack update INSTANCE-ID
anvil modpack sync INSTANCE-ID
anvil modpack export INSTANCE-ID [--format modrinth|curseforge] [--out PATH]
```

The GUI binds the same core methods via Wails services
(`InstanceService`, `ModpackService`, `BackupService`, `JavaService`).

---

## 9. Open decisions

1. ~~Mod loader matrix~~ → resolved: vanilla, Fabric, Forge only for now.
2. ~~Backups~~ → resolved: included (M3), zip format.
3. **Auto-update mechanism**: self-update binary vs OS package manager only?
4. **Remote management**: local multi-process control is solved by `procreg`;
   managing instances on another host is still open.
5. **Telemetry/crash reporting**: opt-in? none? (currently none)
6. ~~Localization~~ → English only for v1.
7. **Offline/air-gapped support**: Java and server jars are downloaded on
   demand; no offline cache import yet.

---

## 10. Risks & mitigations

- **CurseForge rate limits / API changes** → provider abstraction, caching,
  user-supplied key, clear runtime errors.
- **Java extraction platform quirks** → checksum verification, rollback on
  failure, path-traversal guard.
- **Process zombies / port conflicts** → process registry with PID start-time
  validation, zombie detection, graceful shutdown then terminate/kill, port
  stored per instance.
- **Large downloads / partial failures** → content cache for Java archives,
  cleanup of partial downloads and half-created instances.
- **CGO & cross-compilation** → prefer pure-Go deps (modernc sqlite); document
  Docker cross-build path.
- **Modpack license/redistribution** → never rehost mods; always download from
  origin.
- **Archive path traversal** → all zip/tar extraction goes through
  `internal/core/safepath`.

---

## 11. Testing strategy

- Unit tests: `safepath` (traversal), `procreg` (stale/corrupt entries,
  liveness), `serverproc` (external process stop, log tailing), `instance`
  (version comparisons, Java selection, slug, server.properties merge).
- Planned: modpack parsers, provider mappers with `httptest`, config, RCON.
- Integration: temp data dir, real SQLite, fake HTTP servers for providers.
- E2E smoke: create vanilla instance, start, query status via RCON, stop; CI on
  Windows+Linux.
- Frontend: component tests (Vitest) for key views; binding mocks.

Run with `go test ./...`.

---

## 12. Definition of done (per milestone)

- Code compiles on all target platforms.
- Tests pass in CI.
- Docs updated (README + changelog).
- No demo/placeholder code remains.
- Manual smoke test recorded in milestone notes.
