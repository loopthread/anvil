<p align="center">
  <img src="icons/icon.svg" width="96" height="96" alt="Anvil icon" />
</p>

# Anvil — Minecraft Server Manager

A Prism Launcher-style manager for the **server** side of Minecraft.

A shared Go core with a **Wails v3** desktop GUI, a **Cobra** CLI, and a
browser UI served by the headless build. Manages vanilla, Fabric, Quilt, Forge
and NeoForge servers, Eclipse Temurin Java runtimes, and modpacks from Modrinth.

> **Early development:** Anvil is under active, fast-paced development and makes
> no backwards-compatibility promises until the first release. APIs, data
> formats and on-disk layouts may change without migration until then.

## Features

- **One core**: the GUI and CLI are thin adapters over the same `internal/core` code.
- **Isolated instances**: each server has its own directory, config and port, and references a shared managed Java runtime.
- **Loaders**: vanilla, Fabric, Quilt, Forge and NeoForge (installed through their official installers).
- **No host Java needed**: Anvil downloads and manages its own Temurin JREs
  (Java 8, 11, 17, 21 and 25 as required), one stable runtime slot per major version.
- **Shared download cache**: a server jar or loader installer is downloaded once
  and reused by every instance of the same version, within a configurable size
  budget.
- **Current Minecraft versions**: the version list and required Java come from
  Mojang's version manifest, so new releases (including the year-based `26.x`
  line) appear automatically.
- **Live progress**: downloads, extraction, installs, backups and exports report
  progress with speed and ETA, and can be cancelled from the GUI or with Ctrl+C
  in the CLI.
- **Modpacks**: search, install, update, sync and export (Modrinth `.mrpack`),
  plus local imports from Prism Launcher instances and server pack zips.
- **Mod management**: per-instance mod list with enable/disable, add and remove,
  and Modrinth identification of local jars.
- **Backups**: world zips, restore and per-instance scheduled backups, with
  retention so they cannot fill the disk. A restore stages the archive beside
  the server, backs up what it replaces first, and leaves mods and jars alone.
- **EULA on your terms**: Anvil never accepts the Minecraft EULA for you. A new
  server stays stopped until you accept it, in the app or with
  `anvil instance accept-eula`, and Anvil records who accepted and when.
- **RCON**: command palette, player management (kick/ban/op/whitelist), broadcasts.
  Vanilla RCON always listens on every interface, so it can be turned off per
  instance; player management and remote commands then need it re-enabled.
- **Logs**: live console with search and level filtering, persisted and rotated,
  crash report viewer with the report count kept bounded.
- **Multi-process safe**: the CLI and the GUI can see, attach to and stop each
  other's running servers through an on-disk PID registry.
- **Safe shutdown**: closing the desktop app asks what to do with running
  servers — stop them cleanly or leave them running — instead of killing them
  or abandoning them silently.
- **Web UI**: the headless build serves the same interface in a browser with
  token login, a server-side path picker and file uploads.
- **Self-update**: checks GitHub Releases on startup (at most once a day;
  opt out in Settings). The stable channel follows tagged releases; the
  opt-in unstable channel tracks builds from every push to `main` that changes code. Raw
  binaries install in place after SHA256 verification and the desktop app
  offers to restart into the new version; packaged installs
  (`.deb`/`.rpm`, Windows installer, macOS `.app`, Docker) link to the
  release instead.
- **Cross-platform**: Windows/Linux (amd64), macOS (arm64).

## Quick start

```sh
# CLI
anvil instance create --name myserver --mc 26.3 --loader vanilla --port 25565 \
  --accept-eula                     # accept https://aka.ms/MinecraftEULA
anvil instance list                  # the ID is printed by create and list
anvil java install --major 25
anvil instance start ID             # foreground; Ctrl+C stops the server

# In another terminal: stop the same server
anvil instance stop ID

# GUI
anvil        # desktop app
anvil gui    # same, explicit
```

## CLI overview

```
anvil [--data-dir PATH] version
anvil update [--check] [--channel stable|unstable]
anvil gui
anvil instance list
anvil instance create --name N --mc V [--loader vanilla|fabric|quilt|forge|neoforge]
                      [--loader-version V] [--port N] [--memory MB] [--accept-eula]
                      [--no-rcon]
anvil instance start|stop|restart|delete ID
anvil instance accept-eula ID
anvil instance set-rcon ID on|off
anvil instance send ID "command"
anvil instance logs ID
anvil instance console ID
anvil instance backups ID
anvil instance backup ID
anvil instance restore ID [--file BACKUP.zip]
anvil instance players ID
anvil instance rcon ID "command"
anvil instance crashlogs ID
anvil instance props get ID [key]
anvil instance props set ID key=value
anvil java list
anvil java install [--major 8|11|17|21|25]
anvil java remove ID
anvil modpack search QUERY [--mc V] [--loader L] [--limit N]
anvil modpack versions PROJECT-ID [--mc V] [--loader L]
anvil modpack install PROJECT-ID VERSION-ID [--name N] [--port N] [--memory MB]
anvil modpack update INSTANCE-ID
anvil modpack sync INSTANCE-ID
anvil modpack export INSTANCE-ID [--out PATH]
anvil web [--addr HOST:PORT] [--token T] [--assets DIR]
```

## GUI

The desktop app mirrors the CLI, organized in five sections:

- **Dashboard** — instance cards with live status, uptime, CPU and RAM, plus start/stop/restart.
- **Instances** — create instances; console (search, level filter, pause, autoscroll,
  command history); mods for modded instances (enable/disable, add, remove); players
  (online list, kick/ban/op/whitelist, whitelist on/off/list); RCON transcript with
  quick commands and broadcasts; backups, scheduled backups, restore, crash reports;
  server.properties editor and config file browser.
- **Modpacks** — search Modrinth, pick a version, install as a new
  instance, then update/sync/export installed packs; import Prism instances or
  server pack zips.
- **Java** — list, install, update and remove the Temurin JREs Anvil uses.
- **Settings** — instance defaults, Java and Anvil update checks (channel
  picker and manual check/install), the data directory and the web session
  (sign out).

Long-running operations appear inline where they were started and in the
activity dock in the bottom-right corner, with a cancel button.

## Web UI

The same interface runs in a browser, served by the headless build:

```sh
anvil web --addr 127.0.0.1:8080
```

The login token comes from `--token`, `ANVIL_WEB_TOKEN`, or is generated on
first run and saved as `web-token` in the data directory; the server prints the
URL and token at startup, and the browser asks for it on a login page. The
server binds loopback by default - put it behind a TLS reverse proxy before
exposing it to a network. Failed logins are rate limited (10 attempts, then a
5-minute lockout per client), and the session cookie is `HttpOnly`,
`SameSite=Strict` and marked `Secure` when the request really arrives over TLS.
The browser API is an explicit allowlist of service methods, so a new method is
not reachable from the web just by being exported.
`task build:web` builds a single binary with the
frontend embedded; a plain `-tags server` build serves `frontend/dist` from disk.

### Docker

The server image embeds the web UI, so it runs as a single container:

```sh
docker build -t anvil -f build/docker/Dockerfile.server .
docker run -p 8080:8080 -v anvil-data:/data anvil web --addr 0.0.0.0:8080
```

The token is printed in the container logs (or pass `--token`). The CLI works the
same way: `docker run --rm -v anvil-data:/data anvil instance list`.

## Build

Requirements:

- Go 1.26 or newer
- Node.js 22+ and pnpm (CI uses Node 24 and pnpm 12)
- The Wails v3 CLI (`wails3`) for dev builds and regenerating bindings

```sh
# Frontend first: the desktop binary embeds frontend/dist.
cd frontend && pnpm install && pnpm build && cd ..

# Desktop (GUI + CLI)
go build .

# Headless server binary (CLI + web server, no GUI dependencies)
go build -tags server -o anvil-server .

# Headless server binary with the web UI embedded (single file)
go build -tags server,web -o anvil-server .
```

Or use the Wails task runner:

```sh
task dev         # run the desktop app in development mode
task build
task build:server
task build:web   # headless binary with the web UI embedded
```

### Releasing

Pushing a `vX.Y.Z` tag runs `.github/workflows/release.yml`: it builds
server and desktop binaries for every OS/arch (desktop via the
`wails-cross` Docker cross-compile image), Linux `.deb`/`.rpm` packages, a
Windows NSIS installer and a macOS `.app`/`.dmg`, publishes a multi-arch
Docker image to GHCR (`ghcr.io/loopthread/anvil`), and publishes everything
through the shared `loopthread/workflows` `publish.yml` workflow as a GitHub
Release with `manifest.json` and `SHA256SUMS.txt`. Tags are created by
`release-please`: merge its release PR to cut a release. A
`workflow_dispatch` run with a `version` input performs the same builds
without publishing (dry run).
Pushes to `main` that change code also run `.github/workflows/nightly.yml`, which rebuilds
the raw server/desktop archives and replaces the moving `unstable`
prerelease — the opt-in unstable self-update channel.
All builds are driven by `scripts/release.sh`, which can also be run
locally (`scripts/release.sh server|desktop|linux-packages|checksums|smoke`).
Release artifacts are currently **unsigned**; the updater verifies downloads
against the checksums in the release's `manifest.json` (falling back to
`SHA256SUMS.txt` for older releases) over TLS.

## Data directory

Defaults to the OS user data directory. Override with `--data-dir` or
`ANVIL_DATA_DIR`, or change it in the GUI Settings (remembered for the next
start).

```
<data>/
  config.toml           # app settings (defaults, update checks)
  anvil.db              # SQLite index (instances, mods, modpacks)
  instances/<id>/       # instance.toml + server/ (the Minecraft server root)
  java/runtimes/        # managed Temurin JREs, one slot per major version
  backups/<id>/         # world backup zips
  cache/                # downloads, modpack exports and web uploads
  run/<id>.json         # live process registry (PID, log path)
  logs/<id>.log         # persisted server console output
  web-token             # login token for the web UI (generated on first run)
```

## Testing

```sh
go test -tags server . ./internal/core/... ./internal/cli/... ./internal/state/... ./internal/web/...
```

Plain `go test ./...` needs Wails' GTK/WebKit development libraries for the GUI
service layer, which is why CI uses the server-tagged scope above. The frontend
is checked by `pnpm build` (`vue-tsc` then Vite).

## License

MIT
