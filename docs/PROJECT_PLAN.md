# Anvil — Project Plan

> Minecraft server manager in Go with a Wails v3 GUI and a headless CLI.
> Status: planning. Decisions below reflect the choices confirmed so far.

## 0. Decision log (confirmed)

| Area | Decision |
|---|---|
| Module path | `codeberg.org/loopthread/anvil` |
| GUI framework | Vue 3 + TypeScript + Vite (Wails v3 template) |
| CLI shape | One binary, subcommands (`anvil`, `anvil instance …`) |
| Persistence | SQLite (index) + TOML manifests per instance |
| Java provider | Eclipse Temurin only (8/17/21, amd64+arm64) |
| MVP scope | Instances + Java + vanilla/Forge/Fabric server control |
| Config format | TOML |
| Data directory | Configurable, default OS user data dir (`ANVIL_DATA_DIR` / `--data-dir`) |
| Server control | stdin/stdout pipe + RCON |
| CurseForge auth | Ship a default shared API key, overridable |
| License | MIT |

Still open (see §9).

---

## 1. Goals & non-goals

### Goals
- One codebase, shared core: GUI (Wails) and CLI never diverge.
- Reproducible, isolated instances (own dir, own config, own Java).
- First-class modpacks: search, import, update, sync, export across CurseForge, Modrinth, FTB, Technic, ATLauncher.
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
│  ┌──────────────┐  ┌──────────────┐  ┌─────────────────┐  │
│  │ GUI (Wails)  │  │ CLI (cobra)  │  │ HTTP (server)   │  │
│  │ Vue frontend │  │ progress UI  │  │ optional web UI │  │
│  └──────┬───────┘  └──────┬───────┘  └────────┬────────┘  │
│         │                 │                   │           │
│         └─────────────────┴───────────────────┘           │
│                           │                               │
│              internal/core  (shared library)               │
│  instance · java · serverproc · modpack · download · store │
└────────────────────────────────────────────────────────────┘
```

- `internal/core` must not import Wails, cobra, or frontend packages.
- GUI/CLI/HTTP are thin adapters over core.
- Core communicates via an event bus (`internal/core/events`) so progress/logs stream to any frontend.

### Build variants
- **Desktop** (default tags, CGO): GUI + CLI in one binary.
- **Headless** (`-tags server`): pure-Go binary, CLI + HTTP server, no GUI deps. Used for Linux servers / Docker.

---

## 3. Repository layout

```
anvil/
├── main.go                        # entrypoint + subcommand dispatch
├── go.mod                         # codeberg.org/loopthread/anvil
├── internal/
│   ├── core/
│   │   ├── config/                # app config, data-dir resolution
│   │   ├── store/                 # SQLite schema + repos
│   │   ├── instance/              # instance model + lifecycle
│   │   ├── java/                  # Temurin discovery/download/extract
│   │   ├── serverproc/            # process manager, console, RCON
│   │   ├── modpack/               # provider interface + install/update/sync/export
│   │   ├── providers/
│   │   │   ├── curseforge/
│   │   │   ├── modrinth/
│   │   │   ├── ftb/
│   │   │   ├── technic/
│   │   │   └── atlauncher/
│   │   ├── download/              # HTTP downloader, cache, checksums
│   │   └── events/                # pub/sub for progress/logs
│   ├── cli/commands/              # cobra commands
│   └── gui/services/              # Wails-bound service structs
├── frontend/                      # Vue 3 + TS + Vite
├── docs/
│   └── PROJECT_PLAN.md
├── build/                         # Wails build assets (existing)
└── tests/                         # integration/e2e (optional)
```

---

## 4. Data directory & persistence

### Resolution order
1. `--data-dir` flag
2. `ANVIL_DATA_DIR` env var
3. OS default:
   - Windows: `%AppData%/Anvil`
   - Linux: `$XDG_DATA_HOME/anvil` (fallback `~/.local/share/anvil`)
   - macOS: `~/Library/Application Support/Anvil`

### Layout
```
<data>/
  config.toml                 # global settings
  anvil.db                    # SQLite (instances, java, cache index, tasks)
  instances/
    <id>/
      instance.toml           # name, mc version, loader, java, ports, memory
      server/                 # minecraft server root (cwd for the process)
        mods/, config/, world/, logs/, server.properties
  java/
    temurin/<version>-<arch>/
  cache/
    downloads/                # content-addressed by sha256
    modpacks/
```

### SQLite (modernc.org/sqlite, pure Go)
Tables: `instances`, `java_runtimes`, `modpacks`, `installed_mods`, `download_cache`, `tasks`, `settings`.
Instance files remain authoritative for per-instance config; DB is the index/search layer.

### TOML
Used for `config.toml` and `instance.toml` (human-editable, commented).

---

## 5. Core domain model

```go
type Instance struct {
    ID          string
    Name        string
    MCVersion   string
    Loader      LoaderKind // vanilla | forge | fabric | quilt | neoforge
    LoaderVer   string
    JavaID      string     // FK to java_runtimes
    Port        int        // server port
    RCONPort    int
    RCONPass    string     // generated
    MemoryMB    int
    CreatedAt   time.Time
    UpdatedAt   time.Time
}

type JavaRuntime struct {
    ID       string
    Vendor   string // temurin
    Version  string // "21.0.4+7"
    Major    int    // 8/17/21
    Arch     string
    Path     string
}

type Modpack struct {
    ID        string // provider:project:version or local hash
    Provider  ProviderKind
    ProjectID string
    VersionID string
    Name      string
    MCVersion string
    Loader    LoaderKind
}
```

---

## 6. Feature milestones

### M0 — Bootstrap (1–2 weeks)
- Rename module to `codeberg.org/loopthread/anvil`.
- Scaffold package layout (§3), remove demo `GreetService`.
- Add MIT `LICENSE`, `.golangci.yml`, GitHub/Codeberg CI (build + test + lint).
- Frontend: replace demo with app shell + nav.
- Deliverable: `anvil` builds GUI+CLI; `anvil --version`, `anvil instance list` (empty).

### M1 — Instances, Java, server control (MVP) (3–6 weeks)
- Data dir resolution + config.toml.
- SQLite store + instance CRUD.
- Temurin download/extract/verify for 8/17/21 (amd64/arm64, win/linux/mac).
- Java version selection by MC version/loader.
- Instance creation wizard: pick MC version, loader, auto-download server jar (vanilla/Forge/Fabric installers).
- Process manager: start/stop/restart, stdin pipe, stdout/stderr log capture, crash detection, auto-restart toggle.
- Console view (GUI + CLI `instance console`).
- RCON client for status/players/say.
- Memory/CPU basic stats.
- Deliverable: create and run a vanilla/Forge/Fabric server end-to-end.

### M2 — Modpacks: Modrinth + CurseForge (7–11 weeks)
- Provider interface: `Search`, `GetProject`, `GetVersions`, `DownloadVersion`, `Install`.
- Modrinth `.mrpack` import (index + overrides).
- CurseForge modpack zip (manifest.json) import.
- Install pipeline: resolve deps, download mods, write instance, first-run.
- Update/sync: detect newer versions, reconcile mods, remove orphans.
- Export instance → modpack (Modrinth/CurseForge formats).
- Progress events + UI.
- Deliverable: search→install→run a Modrinth/CurseForge pack.

### M3 — FTB, Technic, ATLauncher + ops (12–16 weeks)
- FTB/Technic/ATLauncher providers.
- RCON command palette, player management, whitelist/ops.
- Backups (world zip, scheduled), restore.
- Log search/filter, crash reports.
- Multi-instance dashboard.
- Deliverable: feature parity across all five providers.

### M4 — Polish & release (17–20 weeks)
- Auto-update (app + Java + loaders).
- Packaging: Windows installer/MSIX, Linux (deb/rpm/appimage), macOS dmg.
- Docker image for headless server mode.
- Docs + onboarding.
- Test coverage ≥ 70% on core.

---

## 7. Provider interface (sketch)

```go
type Provider interface {
    ID() ProviderKind
    Search(ctx, query, filters) ([]Project, error)
    GetProject(ctx, id) (Project, error)
    GetVersions(ctx, projectID, mcVersion, loader) ([]Version, error)
    Download(ctx, version, dest) (DownloadResult, error) // streams progress via events
    Install(ctx, instance, version) error
    CheckUpdate(ctx, instance) (Version, bool, error)
}
```

Each provider lives in `internal/core/providers/<name>` and registers itself. Modpack format parsers (`.mrpack`, CurseForge manifest) live alongside.

---

## 8. CLI surface (cobra)

```
anvil [--data-dir PATH]
anvil version
anvil gui
anvil serve [--host --port]            # HTTP/web mode
anvil instance list
anvil instance create --name --mc --loader [--modpack ID]
anvil instance start|stop|restart|delete ID
anvil instance console ID
anvil instance send ID "say hello"
anvil instance backup ID
anvil java list
anvil java install --major 21
anvil java remove ID
anvil modpack search QUERY [--provider]
anvil modpack install ID --instance
anvil modpack update ID
anvil modpack export INSTANCE --format modrinth|curseforge
```

GUI binds the same core methods via Wails services; long operations return task IDs and stream progress via events.

---

## 9. Open decisions (need input before/during implementation)

1. **Mod loader matrix**: support Quilt/NeoForge in MVP or v1.1?
2. **Backups**: include in M3 or defer? Storage format (zip vs tar+zstd)?
3. **Auto-update mechanism**: self-update binary vs OS package manager only?
4. **Remote management**: should CLI be able to manage a GUI instance over local socket, or always direct?
5. **Telemetry/crash reporting**: opt-in? none?
6. **Localization**: English-only v1?
7. **Java download mirror**: Temurin API vs direct adoptium.net; offline/air-gapped support?

---

## 10. Risks & mitigations

- **CurseForge rate limits / API changes** → cache aggressively, abstract provider, allow user key override, retry with backoff.
- **Java extraction platform quirks** → use archive libs, verify checksums, test in CI on all OSes.
- **Process zombies / port conflicts** → process groups, PID tracking, graceful shutdown, port pre-check.
- **Large downloads / partial failures** → resumable downloads, content-addressed cache, transactional install with rollback.
- **CGO & cross-compilation** → prefer pure-Go deps (modernc sqlite); document Docker cross-build path.
- **Modpack license/redistribution** → never rehost mods; always download from origin.

---

## 11. Testing strategy

- Unit tests: parsers, version comparison, config, RCON protocol, provider mappers (mocked HTTP).
- Integration: temp data dir, real SQLite, fake HTTP servers (httptest) for providers.
- E2E smoke: create vanilla instance, start, query status via RCON, stop; run in CI on Windows+Linux.
- Frontend: component tests (Vitest) for key views; binding mocks.

---

## 12. Definition of done (per milestone)

- Code compiles on all target platforms.
- Tests pass in CI.
- Docs updated (README + changelog).
- No demo/placeholder code remains.
- Manual smoke test recorded in milestone notes.
