#!/usr/bin/env bash
# Release builds for Anvil: server binaries, stable desktop artifacts,
# unstable raw desktop archives, checksums, verification and a local smoke
# test. CI (.github/workflows/release.yml and unstable.yml) calls into this
# script so local and CI builds cannot drift apart.
#
# Stable desktop artifacts follow release-contract §8 exactly:
#   Windows amd64: anvil-<version>-windows-amd64.exe (NSIS installer)
#   macOS arm64:   anvil-<version>-macos-arm64.dmg
#   Linux amd64:   anvil-<version>-linux-x86_64.AppImage + .tar.gz
#   Linux arm64:   anvil-<version>-linux-arm64.AppImage + .tar.gz
# The unstable channel is unchanged: it publishes raw
# anvil-<version>-desktop-<os>-<arch> archives only.
#
# Usage:
#   scripts/release.sh <mode> [mode...]
#
# Modes:
#   stamp           Rewrite the version in packaging metadata files
#                   (build/config.yml, windows/info.json, darwin/Info.plist,
#                   linux nfpm.yaml, NSIS wails_tools.nsh). Modifies tracked
#                   files: restore with `git checkout -- build/` afterwards.
#                   Only needed before running the Taskfile packaging tasks.
#   frontend        Build frontend/dist with the release version baked in.
#   server          Cross-compile the headless server (-tags server,web,
#                   CGO_ENABLED=0) for $SERVER_TARGETS and archive each as
#                   anvil-<version>-server-<os>-<arch>.tar.gz (.zip for windows).
#   desktop         Cross-compile unstable raw desktop binaries for
#                   $DESKTOP_TARGETS inside the wails-cross Docker image (see
#                   build/docker/Dockerfile.cross) and archive each as
#                   anvil-<version>-desktop-<os>-<arch>.
#   desktop-linux   Build the stable Linux desktop pair (contract-named
#                   .tar.gz + AppImage) for the native Linux architecture
#                   (or $LINUX_TARGET, which must match the host).
#   checksums       Write SHA256SUMS.txt over dist-release/.
#   verify          Verify dist-release/ contains exactly the stable release
#                   asset matrix (server binaries + §8 desktop artifacts).
#   smoke           Run the host server binary (version, help, instance
#                   list, web login round-trip) and file-type-check every
#                   artifact in dist-release/.
#   all             frontend + server + unstable desktop archives + checksums.
#
# Environment:
#   VERSION           Version to stamp, without leading "v"
#                     (default: latest git tag, else 0.1.0-dev).
#   COMMIT            Source commit to stamp for the self-updater's unstable
#                     channel (default: HEAD from git when available).
#   SERVER_TARGETS    Space-separated GOOS/GOARCH list (default: all six
#                     supported targets).
#   DESKTOP_TARGETS   Same, for unstable desktop builds.
#   LINUX_TARGET      GOOS/GOARCH target for desktop-linux (default: host
#                     GOOS/GOARCH; only linux/amd64 and linux/arm64).
#   CROSS_IMAGE       Docker image for desktop builds. Default: local
#                     "wails-cross" if present, else built from
#                     build/docker/Dockerfile.cross. Set explicitly (e.g.
#                     ghcr.io/wailsapp/wails-cross:latest) to reuse a
#                     pre-pulled upstream image; note upstream build.sh
#                     predates the VERSION stamp supported by ours.
#   SKIP_FRONTEND=1   Reuse an existing frontend/dist.
#   OUT_DIR           Artifact directory (default: dist-release).
#
# Signing is intentionally out of scope: desktop/macOS/Windows artifacts
# are unsigned (macOS .app bundles get an ad-hoc signature from the
# darwin packaging task).

set -euo pipefail
cd "$(dirname "$0")/.."

OUT_DIR="${OUT_DIR:-dist-release}"
DEFAULT_TARGETS="linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64 windows/arm64"
SERVER_TARGETS="${SERVER_TARGETS:-$DEFAULT_TARGETS}"
DESKTOP_TARGETS="${DESKTOP_TARGETS:-$DEFAULT_TARGETS}"
MODULE="github.com/loopthread/anvil"

resolve_version() {
    if [ -n "${VERSION:-}" ]; then
        printf '%s' "$VERSION"
        return
    fi
    local tag
    # Only semver release tags count: the moving `unstable` tag must
    # never be resolved as the release version.
    tag="$(git describe --tags --abbrev=0 --match 'v[0-9]*.[0-9]*.[0-9]*' 2>/dev/null || true)"
    tag="${tag#v}"
    printf '%s' "${tag:-0.1.0-dev}"
}
VERSION="$(resolve_version)"
case "$VERSION" in
    v*) VERSION="${VERSION#v}" ;;
esac
if ! printf '%s' "$VERSION" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+([-+][0-9A-Za-z.-]+)?$'; then
    echo "error: VERSION '$VERSION' is not a semver (expected e.g. 0.2.0 or 0.2.0-rc1)" >&2
    exit 1
fi
COMMIT="${COMMIT:-$(git rev-parse HEAD 2>/dev/null || true)}"
LDFLAGS_VERSION="-X ${MODULE}/internal/cli.Version=${VERSION}"
if [ -n "$COMMIT" ]; then
    LDFLAGS_VERSION="${LDFLAGS_VERSION} -X ${MODULE}/internal/cli.Commit=${COMMIT}"
fi

log() { printf '\n==> %s\n' "$*"; }

ensure_frontend() {
    if [ "${SKIP_FRONTEND:-}" = "1" ] && [ -d frontend/dist ]; then
        log "frontend: reusing existing frontend/dist (SKIP_FRONTEND=1)"
        return
    fi
    log "frontend: building dist (version v${VERSION})"
    (cd frontend && pnpm install --frozen-lockfile)
    (cd frontend && VITE_ANVIL_VERSION="v${VERSION}" pnpm build)
}

# Packed tracked files carry their own version copies for installers;
# stamp them all from $VERSION in one place.
mode_stamp() {
    log "stamp: setting packaging metadata version to ${VERSION}"
    # The two Windows numeric version fields must not carry a -dev/-rc
    # suffix: project.nsi appends ".0" to INFO_PRODUCTVERSION for
    # VIFileVersion/VIProductVersion (X.X.X.X), and info.json's fixed
    # file_version is numeric too. Stamp those with the X.Y.Z core;
    # keep the full VERSION everywhere a free-form string is accepted.
    local version_core="${VERSION%%[-+]*}"
    sed -i.bak -E "s/^  version: \".*\"/  version: \"${VERSION}\"/" build/config.yml
    sed -i.bak -E "s/\"file_version\": \".*\"/\"file_version\": \"${version_core}\"/" build/windows/info.json
    sed -i.bak -E "s/\"ProductVersion\": \".*\"/\"ProductVersion\": \"${VERSION}\"/" build/windows/info.json
    sed -i.bak -E "s/^version: \".*\"/version: \"${VERSION}\"/" build/linux/nfpm/nfpm.yaml
    sed -i.bak -E "s/(!define INFO_PRODUCTVERSION ).*/\1\"${version_core}\"/" build/windows/nsis/wails_tools.nsh
    rm -f build/config.yml.bak build/windows/info.json.bak build/linux/nfpm/nfpm.yaml.bak build/windows/nsis/wails_tools.nsh.bak
    # Info.plist has no XML prolog, so plist parsers reject it; stamp the
    # <string> following each version key with sed instead.
    sed -i.bak -E "/CFBundle(ShortVersionString|Version)/{n;s|<string>[^<]*</string>|<string>${VERSION}</string>|;}" build/darwin/Info.plist
    rm -f build/darwin/Info.plist.bak
    echo "stamp: metadata modified; restore with: git checkout -- build/"
}

archive() { # archive <stage-dir> <binary-name> <os> <dest-base>
    local stage="$1" os="$3" dest="$4"
    mkdir -p "$OUT_DIR"
    rm -f "${OUT_DIR}/${dest}.tar.gz" "${OUT_DIR}/${dest}.zip"
    if [ "$os" = "windows" ]; then
        # python3's zipfile keeps this dependency-free (no `zip` binary needed).
        python3 - "$stage" "$2" "${OUT_DIR}/${dest}.zip" <<'PY'
import sys, zipfile
stage, name, dest = sys.argv[1], sys.argv[2], sys.argv[3]
with zipfile.ZipFile(dest, "w", zipfile.ZIP_DEFLATED) as z:
    z.write(f"{stage}/{name}", name)
PY
    else
        tar -czf "${OUT_DIR}/${dest}.tar.gz" -C "$stage" "$2"
    fi
}

mode_server() {
    ensure_frontend
    mkdir -p "$OUT_DIR"
    local target os arch ext bin dest
    for target in $SERVER_TARGETS; do
        os="${target%%/*}"; arch="${target##*/}"
        ext=""; [ "$os" = "windows" ] && ext=".exe"
        bin="anvil-server${ext}"
        dest="anvil-${VERSION}-server-${os}-${arch}"
        log "server: building ${target} -> ${OUT_DIR}/${dest}"
        CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build \
            -tags "server,web" -trimpath -buildvcs=false \
            -ldflags "-s -w ${LDFLAGS_VERSION}" \
            -o "${OUT_DIR}/.${bin}.${os}-${arch}" .
        local stage="${OUT_DIR}/.stage-${dest}"
        rm -rf "$stage"; mkdir -p "$stage"
        mv "${OUT_DIR}/.${bin}.${os}-${arch}" "$stage/${bin}"
        archive "$stage" "$bin" "$os" "$dest"
        rm -rf "$stage"
        rm -f "${OUT_DIR}/${dest}"
    done
}

cross_image() {
    if [ -n "${CROSS_IMAGE:-}" ]; then
        printf '%s' "$CROSS_IMAGE"; return
    fi
    if docker image inspect wails-cross >/dev/null 2>&1; then
        printf '%s' "wails-cross"; return
    fi
    log "desktop: building wails-cross image from build/docker/Dockerfile.cross (one-time, ~800MB pull)"
    docker build -t wails-cross -f build/docker/Dockerfile.cross build/docker
    printf '%s' "wails-cross"
}

run_desktop_cross_build() { # <image> <os> <arch> [platform_args]
    local image="$1" os="$2" arch="$3" platform_args="${4:-}"
    local ext=""; [ "$os" = "windows" ] && ext=".exe"
    local built="bin/anvil-${os}-${arch}${ext}"
    rm -f "$built"
    docker run --rm ${platform_args} -v "$(pwd):/app" \
        -e APP_NAME=anvil -e VERSION="$VERSION" -e COMMIT="$COMMIT" \
        "$image" "$os" "$arch"
    # build.sh names output bin/<app>-<goos>-<goarch><ext>
    [ -f "$built" ] || { echo "error: expected $built after docker build" >&2; exit 1; }
}

mode_desktop() {
    ensure_frontend
    mkdir -p "$OUT_DIR" bin
    local image target os arch ext dest
    image="$(cross_image)"
    log "desktop: using cross-compile image ${image}"
    for target in $DESKTOP_TARGETS; do
        os="${target%%/*}"; arch="${target##*/}"
        ext=""; [ "$os" = "windows" ] && ext=".exe"
        dest="anvil-${VERSION}-desktop-${os}-${arch}"
        log "desktop: building ${target} -> ${OUT_DIR}/${dest}"
        # Linux desktop targets link the host's GTK/WebKit with gcc, so they
        # only cross-compile when the Docker host arch matches (darwin and
        # windows targets use the image's Zig wrappers and always work).
        # A mismatched host can still build via QEMU (--platform) when the
        # image is multi-arch and binfmt emulation is registered.
        local platform_args=""
        if [ "$os" = "linux" ]; then
            local host_arch; host_arch="$(docker info --format '{{.Architecture}}' 2>/dev/null || true)"
            case "$host_arch" in x86_64) host_arch=amd64 ;; aarch64) host_arch=arm64 ;; esac
            if [ -n "$host_arch" ] && [ "$host_arch" != "$arch" ]; then
                if [ "${ALLOW_CROSS_EMULATION:-}" = "1" ]; then
                    platform_args="--platform linux/${arch}"
                else
                    echo "error: linux/${arch} desktop build needs a ${arch} Docker host (this host: ${host_arch})." >&2
                    echo "  Use an arm64 runner for linux/arm64 (see release.yml desktop-linux-arm64), exclude it via DESKTOP_TARGETS, or set ALLOW_CROSS_EMULATION=1 with binfmt registered." >&2
                    exit 1
                fi
            fi
        fi
        run_desktop_cross_build "$image" "$os" "$arch" "$platform_args"
        local built="bin/anvil-${os}-${arch}${ext}"
        local stage="${OUT_DIR}/.stage-${dest}"
        rm -rf "$stage"; mkdir -p "$stage"
        cp "$built" "$stage/anvil${ext}"
        archive "$stage" "anvil${ext}" "$os" "$dest"
        rm -rf "$stage"
    done
}

ensure_desktop_file() {
    [ -f build/linux/anvil.desktop ] && return
    log "desktop-linux: generating build/linux/anvil.desktop"
    wails3 generate .desktop -name anvil -exec anvil -icon anvil -outputfile build/linux/anvil.desktop -categories Development\; 2>/dev/null \
        || printf '[Desktop Entry]\nName=Anvil\nExec=anvil\nIcon=anvil\nType=Application\nCategories=Development;\n' > build/linux/anvil.desktop
}

mode_desktop_linux() {
    command -v wails3 >/dev/null 2>&1 || { echo "error: wails3 is required for desktop-linux (go install github.com/wailsapp/wails/v3/cmd/wails3@v3.0.0)" >&2; exit 1; }
    local target="${LINUX_TARGET:-linux/$(go env GOARCH)}"
    local os="${target%%/*}" arch="${target##*/}"
    [ "$os" = "linux" ] || { echo "error: LINUX_TARGET must be linux/amd64 or linux/arm64 (got '$target')" >&2; exit 1; }
    local contract_arch
    case "$arch" in
        amd64) contract_arch="x86_64" ;;
        arm64) contract_arch="arm64" ;;
        *) echo "error: LINUX_TARGET must be linux/amd64 or linux/arm64 (got '$target')" >&2; exit 1 ;;
    esac
    local host_arch; host_arch="$(go env GOARCH)"
    if [ "$arch" != "$host_arch" ]; then
        echo "error: desktop-linux must run natively (target $target, host GOARCH $host_arch)" >&2
        exit 1
    fi
    ensure_frontend
    ensure_desktop_file
    mkdir -p "$OUT_DIR" bin
    local image; image="$(cross_image)"
    log "desktop-linux: building ${target} with ${image}"
    run_desktop_cross_build "$image" "$os" "$arch"
    local built="bin/anvil-linux-${arch}"
    local dest="anvil-${VERSION}-linux-${contract_arch}"
    local stage="${OUT_DIR}/.stage-${dest}"
    rm -rf "$stage"; mkdir -p "$stage"
    rm -f "${OUT_DIR}/${dest}.tar.gz" "${OUT_DIR}/${dest}.AppImage"
    cp "$built" "$stage/anvil"
    chmod +x "$stage/anvil"
    cp build/appicon.png "$stage/anvil.png"
    log "desktop-linux: archiving ${OUT_DIR}/${dest}.tar.gz"
    tar -czf "${OUT_DIR}/${dest}.tar.gz" -C "$stage" anvil
    local tool_arch
    case "$arch" in
        amd64) tool_arch="x86_64" ;;
        arm64) tool_arch="aarch64" ;;
    esac
    local generated="${OUT_DIR}/anvil-${tool_arch}.AppImage"
    rm -f "$generated"
    log "desktop-linux: building ${OUT_DIR}/${dest}.AppImage"
    # wails3 generate appimage derives the AppImage name from the binary name
    # and host GOARCH, so desktop-linux is restricted to a native runner.
    APPIMAGE_EXTRACT_AND_RUN=1 wails3 generate appimage \
        -binary "$stage/anvil" \
        -icon "$stage/anvil.png" \
        -desktopfile "build/linux/anvil.desktop" \
        -outputdir "$OUT_DIR" \
        -builddir "build/linux/appimage/build"
    [ -f "$generated" ] || { echo "error: expected $generated after AppImage build" >&2; exit 1; }
    mv "$generated" "${OUT_DIR}/${dest}.AppImage"
    rm -rf "$stage"
}

sha256_file() { # sha256_file <file> -> "<hash>  <name>"
    if command -v sha256sum >/dev/null 2>&1; then
        sha256sum "$1"
    else
        shasum -a 256 "$1"
    fi
}

mode_checksums() {
    [ -d "$OUT_DIR" ] || { echo "error: $OUT_DIR missing" >&2; exit 1; }
    log "checksums: writing ${OUT_DIR}/SHA256SUMS.txt"
    rm -f "${OUT_DIR}/SHA256SUMS.txt"
    local f base
    for f in "$OUT_DIR"/*; do
        [ -f "$f" ] || continue
        base="$(basename "$f")"
        [ "$base" = "SHA256SUMS.txt" ] && continue
        (cd "$OUT_DIR" && sha256_file "$base") >> "${OUT_DIR}/SHA256SUMS.txt"
    done
    cat "${OUT_DIR}/SHA256SUMS.txt"
}

mode_verify() {
    [ -d "$OUT_DIR" ] || { echo "error: $OUT_DIR missing" >&2; exit 1; }
    local expected=(
        "anvil-${VERSION}-server-linux-amd64.tar.gz"
        "anvil-${VERSION}-server-linux-arm64.tar.gz"
        "anvil-${VERSION}-server-darwin-amd64.tar.gz"
        "anvil-${VERSION}-server-darwin-arm64.tar.gz"
        "anvil-${VERSION}-server-windows-amd64.zip"
        "anvil-${VERSION}-server-windows-arm64.zip"
        "anvil-${VERSION}-windows-amd64.exe"
        "anvil-${VERSION}-macos-arm64.dmg"
        "anvil-${VERSION}-linux-x86_64.AppImage"
        "anvil-${VERSION}-linux-x86_64.tar.gz"
        "anvil-${VERSION}-linux-arm64.AppImage"
        "anvil-${VERSION}-linux-arm64.tar.gz"
    )
    local missing=() extra=() e f base found
    for e in "${expected[@]}"; do
        [ -f "${OUT_DIR}/${e}" ] || missing+=("$e")
    done
    for f in "$OUT_DIR"/*; do
        [ -f "$f" ] || continue
        base="$(basename "$f")"
        case "$base" in
            SHA256SUMS.txt|manifest.json) continue ;;
        esac
        found=""
        for e in "${expected[@]}"; do
            if [ "$base" = "$e" ]; then found=1; break; fi
        done
        [ -n "$found" ] || extra+=("$base")
    done
    if [ "${#missing[@]}" -gt 0 ] || [ "${#extra[@]}" -gt 0 ]; then
        [ "${#missing[@]}" -eq 0 ] || echo "error: missing stable release artifacts: ${missing[*]}" >&2
        [ "${#extra[@]}" -eq 0 ] || echo "error: unexpected stable release artifacts: ${extra[*]}" >&2
        exit 1
    fi
    log "verify: stable release artifact matrix matches release-contract §8 (${#expected[@]} files)"
}

mode_smoke() {
    local host_os host_arch
    host_os="$(go env GOOS)"; host_arch="$(go env GOARCH)"
    local server_archive="${OUT_DIR}/anvil-${VERSION}-server-${host_os}-${host_arch}"
    [ -f "${server_archive}.tar.gz" ] || [ -f "${server_archive}.zip" ] || {
        echo "error: no server archive for host ${host_os}/${host_arch} in ${OUT_DIR}; run 'release.sh server' first" >&2; exit 1; }
    local tmp; tmp="$(mktemp -d)"
    # Expand $tmp now: the EXIT trap runs after this function's locals are gone.
    trap "rm -rf $tmp" EXIT
    log "smoke: extracting ${server_archive}"
    if [ -f "${server_archive}.tar.gz" ]; then
        tar -xzf "${server_archive}.tar.gz" -C "$tmp"
    else
        python3 -c "import zipfile,sys; zipfile.ZipFile(sys.argv[1]).extractall(sys.argv[2])" "${server_archive}.zip" "$tmp"
    fi
    local bin="${tmp}/anvil-server"
    [ -x "$bin" ] || bin="${tmp}/anvil-server.exe"
    [ -x "$bin" ] || { echo "error: server binary not found in archive" >&2; exit 1; }

    log "smoke: $bin version (expect v${VERSION})"
    local got; got="$("$bin" version)"
    echo "  $got"
    [ "$got" = "anvil ${VERSION}" ] || { echo "error: version mismatch: got '$got', want 'anvil ${VERSION}'" >&2; exit 1; }

    log "smoke: instance list on a fresh data dir"
    mkdir -p "$tmp/data"
    "$bin" --data-dir "$tmp/data" instance list

    log "smoke: web UI login round-trip"
    local port=18099
    "$bin" --data-dir "$tmp/data" web --addr "127.0.0.1:${port}" --token smoke-token >"$tmp/web.log" 2>&1 &
    local pid=$!
    # shellcheck disable=SC2064
    trap "kill $pid 2>/dev/null; rm -rf $tmp" EXIT
    local i ok=""
    for i in $(seq 1 30); do
        if curl -fsS "http://127.0.0.1:${port}/api/session" >/dev/null 2>&1; then ok=1; break; fi
        sleep 0.5
    done
    [ -n "$ok" ] || { echo "error: web server did not come up; log:" >&2; cat "$tmp/web.log" >&2; exit 1; }
    curl -fsS "http://127.0.0.1:${port}/api/session"; echo
    curl -fsS -X POST "http://127.0.0.1:${port}/api/login" \
        -H 'Content-Type: application/json' -d '{"token":"smoke-token"}' -o /dev/null -w 'login http=%{http_code}\n'
    curl -fsS "http://127.0.0.1:${port}/" | grep -q "__ANVIL_WEB__" \
        && echo "  index.html carries the web marker" \
        || { echo "error: embedded frontend marker missing from index" >&2; exit 1; }
    kill "$pid" 2>/dev/null || true
    trap "rm -rf $tmp" EXIT

    if command -v file >/dev/null 2>&1; then
        log "smoke: artifact file types"
        local f desc
        for f in "$OUT_DIR"/*; do
            [ -f "$f" ] || continue
            case "$(basename "$f")" in
                SHA256SUMS.txt) continue ;;
                *.tar.gz|*.zip|*.exe|*.dmg|*.AppImage)
                    desc="$(file -b "$f")"; echo "  $(basename "$f"): $desc" ;;
                *)
                    desc="$(file -b "$f")"; echo "  $(basename "$f"): $desc" ;;
            esac
        done
    fi
    log "smoke: OK"
}

main() {
    local modes=("$@")
    [ "${#modes[@]}" -gt 0 ] || { echo "usage: scripts/release.sh <stamp|frontend|server|desktop|desktop-linux|checksums|verify|smoke|all>..." >&2; exit 2; }
    local mode
    for mode in "${modes[@]}"; do
        case "$mode" in
            stamp) mode_stamp ;;
            frontend) ensure_frontend ;;
            server) mode_server ;;
            desktop) mode_desktop ;;
            desktop-linux) mode_desktop_linux ;;
            checksums) mode_checksums ;;
            verify) mode_verify ;;
            smoke) mode_smoke ;;
            all) mode_server; mode_desktop; mode_checksums ;;
            *) echo "error: unknown mode '$mode'" >&2; exit 2 ;;
        esac
    done
}

main "$@"
