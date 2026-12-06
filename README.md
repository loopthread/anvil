# Anvil — Minecraft Server Manager

A Prism Launcher-style manager for the **server** side of Minecraft.

Written in **Go**, with a **Wails v3** desktop GUI and a **headless CLI** for servers.
Manages vanilla server jars, Java runtimes (Eclipse Temurin), and mod packs (CurseForge, Modrinth).

## Features

- One codebase, shared core: GUI (Wails) and CLI never diverge.
- Reproducible, isolated server instances (own directory, own config, own Java).
- Modpacks: search, import, update, sync, export.
- Backups: world zip backups, restore, scheduled backups.
- RCON: command palette, player management (kick/ban/op/whitelist).
- Zero host Java dependency: Anvil downloads and manages its own Temurin runtimes.
- Cross-platform: Windows/Linux (amd64), macOS (arm64).

## Quick start

```sh
# CLI
anvil instance list
anvil java install --major 21
anvil instance create --name myserver --mc 1.21.1 --loader vanilla --port 25565
anvil instance start myserver

# GUI
anvil
```

## Build

```sh
# Desktop (GUI + CLI)
go build .

# Headless server binary
go build -tags server -o anvil-server .
```

Or use the Wails task runner:

```sh
task build
task build:server
```

## Data directory

Defaults to the OS user data directory. Override with `--data-dir` or `ANVIL_DATA_DIR`.

## License

MIT
