#!/usr/bin/env bash
set -euo pipefail

APP_NAME="${APP_NAME:-DogWallet}"
BIN_NAME="${BIN_NAME:-dogwallet}"
BUNDLE_ID="${BUNDLE_ID:-com.dogwallet.native}"
VERSION="${VERSION:-v1.0.0}"
MAIN_PKG="${MAIN_PKG:-./cmd/wallet}"
DIST_DIR="${DIST_DIR:-dist}"
BUILD_TIME="$(date -u +"%Y-%m-%dT%H:%M:%SZ")"

LDFLAGS_COMMON="-s -w -X 'main.Version=${VERSION}' -X 'main.BuildTime=${BUILD_TIME}'"
LDFLAGS_WINDOWS="${LDFLAGS_COMMON} -H=windowsgui"

mkdir -p "${DIST_DIR}"

log() {
    echo -e "\033[1;32m[BUILD]\033[0m $*"
}

warn() {
    echo -e "\033[1;33m[WARN]\033[0m $*"
}

write_macos_plist() {
    local plist_path="$1"
    local clean_ver="${VERSION#v}"
    # Keep release qualifiers in the archive name and window title.
    clean_ver="${clean_ver%%[-+]*}"
    if [[ ! "$clean_ver" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
        clean_ver="0.0.0"
    fi
    cat > "${plist_path}" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>CFBundleName</key>
    <string>${APP_NAME}</string>
    <key>CFBundleDisplayName</key>
    <string>${APP_NAME}</string>
    <key>CFBundleIdentifier</key>
    <string>${BUNDLE_ID}</string>
    <key>CFBundleVersion</key>
    <string>${clean_ver}</string>
    <key>CFBundleShortVersionString</key>
    <string>${clean_ver}</string>
    <key>CFBundlePackageType</key>
    <string>APPL</string>
    <key>CFBundleExecutable</key>
    <string>${BIN_NAME}</string>
    <key>LSMinimumSystemVersion</key>
    <string>12.0</string>
    <key>NSHighResolutionCapable</key>
    <true/>
    <key>NSSupportsAutomaticGraphicsSwitching</key>
    <true/>
</dict>
</plist>
EOF
}

package_macos_app() {
    local arch_label="$1"
    local binary_src="$2"
    local stage_dir="${DIST_DIR}/stage-macos-${arch_label}"
    local app_bundle="${stage_dir}/${APP_NAME}.app"

    rm -rf "${stage_dir}"
    mkdir -p "${app_bundle}/Contents/MacOS" "${app_bundle}/Contents/Resources"

    cp "${binary_src}" "${app_bundle}/Contents/MacOS/${BIN_NAME}"
    chmod +x "${app_bundle}/Contents/MacOS/${BIN_NAME}"
    write_macos_plist "${app_bundle}/Contents/Info.plist"

    if [[ -f "assets/icon.icns" ]]; then
        cp "assets/icon.icns" "${app_bundle}/Contents/Resources/icon.icns"
    fi

    # Optional local bundle integrity for internal macOS QA only.
    if [[ "${MACOS_ADHOC:-0}" == "1" ]]; then
        codesign --force --sign - --timestamp=none "${app_bundle}"
        codesign --verify --strict "${app_bundle}"
    fi

    local out_zip="${DIST_DIR}/${APP_NAME}-${VERSION}-macos-${arch_label}.zip"
    rm -f "${out_zip}"
    (cd "${stage_dir}" && zip -r -q "../$(basename "${out_zip}")" "${APP_NAME}.app")
    rm -rf "${stage_dir}"
    log "已生成 macOS 安装包: ${out_zip}"
}

build_macos() {
    local bin_arm64="${DIST_DIR}/${BIN_NAME}-darwin-arm64"
    local bin_amd64="${DIST_DIR}/${BIN_NAME}-darwin-amd64"

    log "编译 macOS Apple Silicon (darwin/arm64)..."
    CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -mod=readonly -trimpath -ldflags="${LDFLAGS_COMMON}" -o "${bin_arm64}" "${MAIN_PKG}"

    log "编译 macOS Intel (darwin/amd64)..."
    CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 go build -mod=readonly -trimpath -ldflags="${LDFLAGS_COMMON}" -o "${bin_amd64}" "${MAIN_PKG}"

    package_macos_app "arm64" "${bin_arm64}"
    package_macos_app "amd64" "${bin_amd64}"

    if command -v lipo >/dev/null 2>&1; then
        local bin_univ="${DIST_DIR}/${BIN_NAME}-darwin-universal"
        log "检测到 lipo，正在合并 macOS Universal Binary..."
        lipo -create -output "${bin_univ}" "${bin_arm64}" "${bin_amd64}"
        package_macos_app "universal" "${bin_univ}"
        rm -f "${bin_univ}"
    else
        warn "当前非 macOS 环境（无 lipo 工具），已跳过 Universal Binary 合并"
    fi

    rm -f "${bin_arm64}" "${bin_amd64}"
}

build_windows() {
    for arch in amd64 arm64; do
        local stage_dir="${DIST_DIR}/stage-win-${arch}"
        local exe_path="${stage_dir}/${APP_NAME}.exe"
        rm -rf "${stage_dir}"
        mkdir -p "${stage_dir}"

        log "编译 Windows (${arch}, 无控制台 GUI 模式)..."
        CGO_ENABLED=0 GOOS=windows GOARCH="${arch}" go build -mod=readonly -trimpath -ldflags="${LDFLAGS_WINDOWS}" -o "${exe_path}" "${MAIN_PKG}"

        local out_zip="${DIST_DIR}/${APP_NAME}-${VERSION}-windows-${arch}.zip"
        rm -f "${out_zip}"
        (cd "${stage_dir}" && zip -r -q "../$(basename "${out_zip}")" "${APP_NAME}.exe")
        rm -rf "${stage_dir}"
        log "已生成 Windows 安装包: ${out_zip}"
    done
}

build_linux() {
    for arch in amd64 arm64; do
        local stage_dir="${DIST_DIR}/stage-linux-${arch}"
        local bin_path="${stage_dir}/${BIN_NAME}"
        rm -rf "${stage_dir}"
        mkdir -p "${stage_dir}"

        log "编译 Linux (${arch})..."
        CGO_ENABLED=0 GOOS=linux GOARCH="${arch}" go build -mod=readonly -trimpath -ldflags="${LDFLAGS_COMMON}" -o "${bin_path}" "${MAIN_PKG}"
        chmod +x "${bin_path}"

        cat > "${stage_dir}/${BIN_NAME}.desktop" <<EOF
[Desktop Entry]
Name=${APP_NAME}
Exec=${BIN_NAME}
Type=Application
Categories=Finance;Utility;
Terminal=false
EOF

        local out_tar="${DIST_DIR}/${APP_NAME}-${VERSION}-linux-${arch}.tar.gz"
        rm -f "${out_tar}"
        tar -czf "${out_tar}" -C "${stage_dir}" "${BIN_NAME}" "${BIN_NAME}.desktop"
        rm -rf "${stage_dir}"
        log "已生成 Linux 安装包: ${out_tar}"
    done
}

TARGET="${1:-all}"
case "${TARGET}" in
    macos) build_macos ;;
    windows) build_windows ;;
    linux) build_linux ;;
    all) build_macos; build_windows; build_linux ;;
    *) echo "用法: $0 [macos|windows|linux|all]"; exit 1 ;;
esac
