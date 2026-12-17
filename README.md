<p align="center">
  <img src="icons/icon.svg" width="96" height="96" alt="Anvil icon" />
</p>

# Anvil — Minecraft Server Manager

[![Loopthread activity](https://loopthread.dev/api/badge.svg)](https://loopthread.dev/)

A Prism Launcher-style manager for the **server** side of Minecraft. Create
isolated server instances, install vanilla, Fabric, Quilt, Forge or NeoForge
servers and Modrinth modpacks, and run them with Java runtimes Anvil downloads
and manages for you — from a desktop app, a CLI, or a browser.

## Install

Download the latest release from
[GitHub Releases](https://github.com/loopthread/anvil/releases/latest).
There are two builds:

- **Desktop** (the GUI and the CLI in one binary):
  - Windows (x86_64): `anvil-<version>-windows-amd64.exe`, an NSIS installer
  - macOS (Apple Silicon): `anvil-<version>-macos-arm64.dmg`
  - Linux (x86_64): `anvil-<version>-linux-x86_64.AppImage` or
    `anvil-<version>-linux-x86_64.tar.gz`
  - Linux (arm64): `anvil-<version>-linux-arm64.AppImage` or
    `anvil-<version>-linux-arm64.tar.gz`

  The `.tar.gz` archive contains the runnable `anvil` binary.
- **Headless server** (`anvil-<version>-server-…`): the CLI and web UI with
  no GUI dependencies, for Windows, Linux and macOS on amd64 and arm64. A
  bare `anvil` prints help instead of opening a window. The archive's
  binary is named `anvil-server`; put it on your PATH as `anvil` to use
  the examples below.

Stable desktop releases cover Windows x86_64, macOS arm64 and Linux
x86_64 and arm64.

Requirements and notes:

- **No Java on the host.** Anvil downloads the Temurin JRE your Minecraft
  version needs, so creating your first instance needs an internet
  connection (it also downloads the server jar and loader installers, and
  Modrinth features need it whenever you use them).
- **Linux desktop** needs the GTK 4 and WebKitGTK 6.0 runtime libraries
  (the AppImage bundles what it needs; the `.tar.gz` binary uses the system
  libraries).
- **Windows:** the installer includes the WebView2 bootstrapper.
- Downloads are **unsigned** (the macOS app is ad-hoc signed). Every
  release carries `SHA256SUMS.txt` and a `manifest.json` with asset
  checksums if you want to verify a download.

### Docker

A published server image (web UI embedded) is available from GHCR:

```sh
docker pull ghcr.io/loopthread/anvil:latest
docker run -p 8080:8080 -v anvil-data:/data ghcr.io/loopthread/anvil:latest web --addr 0.0.0.0:8080
```

The login token is printed in the container logs on startup (see
[Web UI](#web-ui)), and your data persists in the `anvil-data` volume. The
CLI works the same way: `docker run --rm -v anvil-data:/data ghcr.io/loopthread/anvil:latest instance list`.

Raw-binary installs (the headless server and Linux `.tar.gz` desktop build)
can update themselves with `anvil update`; packaged installs (the Windows
installer, macOS `.dmg` and Linux AppImage) and Docker installs are notified
and linked to the release instead.

## Quick start

```sh
anvil instance create --name myserver --mc 26.3 --loader vanilla --port 25565 \
  --accept-eula                     # accept https://aka.ms/MinecraftEULA
anvil instance list                  # the ID is printed by create and list
anvil instance start ID              # foreground; Ctrl+C stops the server

# In another terminal: stop the same server
anvil instance stop ID

# GUI (desktop binary)
anvil        # desktop app
anvil gui    # same, explicit
```

Creating an instance downloads the server and the required Java runtime
automatically. Without `--accept-eula` the server stays stopped until you
accept the Minecraft EULA — in the GUI when prompted, with
`anvil instance accept-eula ID`, or with `anvil instance start --accept-eula` —
and Anvil records when you accepted.

## Features

- **Isolated instances**: each server has its own directory, configuration,
  port and memory setting, and shares the managed Java runtimes.
- **Loaders**: vanilla, Fabric, Quilt, Forge and NeoForge, installed
  through their official installers. Minecraft and Java versions come from
  Mojang's version manifest, so new releases appear automatically.
- **No host Java needed**: Anvil downloads and manages its own Temurin JREs
  (Java 8, 11, 17, 21 and 25 as required by the chosen Minecraft version),
  one stable runtime slot per major version.
- **Shared download cache**: a server jar or loader installer is downloaded
  once and reused by every instance that needs it, within a configurable
  size budget.
- **Modpacks**: search, install, update, sync and export Modrinth modpacks
  (`.mrpack`); the GUI also imports Prism Launcher instances and server
  pack zips.
- **Mod management** (GUI): per-instance mod list with enable/disable, add
  and remove, and Modrinth identification of local jars.
- **Backups**: world zips, restore, and per-instance scheduled backups with
  retention (10 kept by default) so they cannot fill the disk. A restore
  backs up the world it replaces before swapping the archive in.
- **Console, logs and players**: live console with search and level
  filtering, persisted and rotated logs, a crash report viewer, and RCON
  commands with player management (kick/ban/op/whitelist). RCON can be
  turned off per instance; player management and remote commands then need
  it re-enabled. Note that when RCON is on, vanilla servers listen on
  every network interface.
- **One shared state**: the GUI, CLI and web UI see the same instances, and
  a server started in one place can be attached to, stopped and logged
  from another.
- **Safe shutdown**: closing the desktop app asks what to do with running
  servers — stop them cleanly or leave them running.
- **Progress you can cancel**: downloads, installs, backups and exports
  report progress and can be cancelled from the GUI or with Ctrl+C in the
  CLI.
- **Self-update**: Anvil checks GitHub Releases on startup (daily at most;
  opt out in Settings). The stable channel follows tagged releases; the
  opt-in unstable channel tracks new builds from `main` pushes that change
  code. Raw binaries install in place after checksum verification, and the
  desktop app offers to restart into the new version; installer, `.dmg`,
  AppImage and Docker installs link to the release instead.

## GUI

The desktop app mirrors the CLI in five sections:

- **Dashboard** — instance cards with live status, uptime, CPU and RAM, plus start/stop/restart.
- **Instances** — create instances; console (search, level filter, pause, autoscroll, command history); mods for modded instances; players; RCON transcript with quick commands and broadcasts; backups, scheduled backups, restore and crash reports; `server.properties` editor and config file browser.
- **Modpacks** — search Modrinth, pick a version, install as a new instance, then update/sync/export installed packs; import Prism instances or server pack zips.
- **Java** — list, install, update and remove the Temurin JREs Anvil uses.
- **Settings** — instance defaults, Java and Anvil update checks (channel picker and manual check/install), the data directory, and the web session (sign out).

Long-running operations show progress inline where they were started and in
the activity dock in the bottom-right corner, with a cancel button.

## Web UI

The same interface runs in a browser, served by the headless build:

```sh
anvil web --addr 127.0.0.1:8080
```

The login token comes from `--token`, `ANVIL_WEB_TOKEN`, or is generated on
first run and saved as `web-token` in the data directory. The startup output
prints the URL and the token. The server binds loopback by default — put it
behind a TLS reverse proxy before exposing it to a network; anyone who can
reach it and knows the token can manage your servers. Failed logins are
rate limited (10 attempts, then a 5-minute lockout per client).

## CLI overview

```
anvil [--data-dir PATH] version
anvil update [--check] [--channel stable|unstable]
anvil gui                     # desktop binary only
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

## Data directory

Everything Anvil creates lives in one data directory: settings, the
instance index, worlds, backups, managed Java runtimes, logs and the web
token. It defaults to the OS user data directory, and can be overridden
with `--data-dir`, `ANVIL_DATA_DIR`, or changed in GUI Settings (remembered
for the next start). Backing up this directory backs up your servers.

```
<data>/
  config.toml           # app settings (defaults, update checks)
  anvil.db              # SQLite index (instances, mods, modpacks)
  instances/<id>/       # instance.toml + server/ (the Minecraft server root)
  java/runtimes/        # managed Temurin JREs, one slot per major version
  backups/<id>/         # world backup zips
  cache/                # shared download cache (jars, installers, uploads)
  run/<id>.json         # live process registry (PID, log path)
  logs/<id>.log         # persisted server console output
  web-token             # login token for the web UI (generated on first run)
```

Global settings are edited in GUI Settings: instance defaults (port,
memory, loader), the download cache size budget (2048 MiB by default), and
the Java/Anvil update checks and channel.

## Troubleshooting

- **A server will not start:** it may be waiting on the Minecraft EULA.
  Accept it with `anvil instance accept-eula ID` (or `--accept-eula` at
  create/start, or in the GUI), then check `anvil instance logs ID` and
  `anvil instance crashlogs ID` for the actual error.
- **Lost the web login token:** the token is printed on every `anvil web`
  startup and saved in `<data>/web-token`. To rotate it, stop the web
  server, delete that file, and start it again.
- **Player management and RCON commands do nothing:** RCON is probably off
  for that instance. Enable it with `anvil instance set-rcon ID on`; the
  change applies on the next start.

## Development

Building from source, tests, and the release process are documented for
maintainers in [AGENTS.md](AGENTS.md). Release history is in
[CHANGELOG.md](CHANGELOG.md).

## License

MIT
