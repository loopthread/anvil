# Anvil icon

Source of truth for the Anvil app icon. Edit `anvil-icon.vectorcraft` in
VectorCraft (it holds the 512x512 artboard), then re-export the derived files.

## Files

| File | What it is |
| --- | --- |
| `anvil-icon.vectorcraft` | Editable VectorCraft source document |
| `anvil-icon.svg` | Full icon (tile + glow), 512x512 |
| `anvil-mark.svg` | Anvil mark only, transparent background, 512x512 |
| `appicon.png` | 1024x1024 master used by `wails3 generate icons` |
| `png/anvil-icon-*.png` | PNG ladder, 16 to 1024 px |
| `anvil-icon.ico` | Windows icon (16, 24, 32, 48, 64, 128, 256) |
| `anvil-icon.icns` | macOS icon (16 to 1024, including @2x) |

## Regenerating

From VectorCraft, export SVG and the PNG ladder (`export` with `format: svg`,
and `format: png` with `width` 16..1024) from `anvil-icon.vectorcraft`, hiding
the `Background`, `Halo` and `Rim Light` objects for the mark. `appicon.png`
is a copy of `png/anvil-icon-1024.png`.

The `.ico` and `.icns` are packed from the PNG ladder (PNG-compressed entries):

```powershell
python pack_icons.py icons   # or: wails3 generate icons -input icons/appicon.png ...
```

The Wails build consumes `build/appicon.png` (copy of `appicon.png`) and
generates `build/windows/icon.ico` and `build/darwin/icons.icns` from it.
