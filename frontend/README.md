# Anvil frontend

Vue 3 + TypeScript + Vite UI for Anvil, the Minecraft server manager.

## Structure

- `src/App.vue` — app shell: sidebar navigation, top bar, view routing.
- `src/views/` — top-level screens (Dashboard, Instances, Modpacks, Java, Settings).
- `src/components/` — reusable UI (instance detail, console, players, RCON, backups, dialogs…).
- `src/lib/` — shared state, formatting helpers, toasts, confirm dialogs, progress store, bindings wrapper.
- `src/styles.css` — design tokens and global styles.
- `bindings/` — generated Wails bindings. Do not edit; regenerate with
  `wails3 generate bindings -clean=true -ts -i` from the repo root.

## Commands

```sh
pnpm install        # install dependencies
pnpm dev            # Vite dev server (used by `wails3 dev`)
pnpm build          # type-check (vue-tsc) + production build into dist/
```

The desktop app embeds `frontend/dist`, so run `pnpm build` before `go build .`
unless the Wails dev workflow already handled it.
