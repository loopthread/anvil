# Anvil frontend

Vue 3 + TypeScript + Vite UI for Anvil, the Minecraft server manager.

## Structure

- `src/App.vue` — app shell: sidebar navigation, top bar, view routing.
- `src/views/` — top-level screens (Dashboard, Instances, Modpacks, Java, Settings) plus the web-only `LoginView`.
- `src/components/` — reusable UI (instance detail, console, players, RCON, backups, dialogs…).
- `src/lib/` — shared state, formatting helpers, toasts, confirm dialogs, progress store, bindings wrapper and the web transport switch (`web.ts`).
- `src/styles.css` — design tokens and global styles.
- `bindings/` — generated Wails bindings. Do not edit; regenerate with
  `wails3 generate bindings -clean=true -ts -i` from the repo root.

## Commands

```sh
pnpm install        # install dependencies
pnpm dev            # Vite dev server (used by `wails3 dev`)
pnpm build          # type-check (vue-tsc) + production build into dist/
```

The desktop app (and the `server,web` build) embeds `frontend/dist`, so run
`pnpm build` before `go build .` unless the Wails dev workflow already handled it.

The same build also runs in a browser: when the frontend is served by
`anvil web`, the server injects `window.__ANVIL_WEB__` and `src/lib/web.ts`
switches service calls from the Wails bindings to the HTTP transport.
