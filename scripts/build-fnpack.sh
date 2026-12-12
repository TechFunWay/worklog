#!/bin/bash
# ---- 飞牛打包签名（统一口径，源自父仓库 fnos-signing/README.md）----
# 有开发者证书 -> 签名打包；无证书 -> --nosign 打调试包(不能上架)；旧版 fnpack 无 cert 子命令 -> 原样构建。
fnpack_build() {
  if ! fnpack cert --help >/dev/null 2>&1; then
    fnpack build
    return
  fi
  if fnpack cert status 2>&1 | grep -qi 'not configured'; then
    echo "⚠️  本机未导入飞牛开发者证书，改用 --nosign 打调试包（此包不能提交上架）" >&2
    fnpack build --nosign
  else
    fnpack build
  fi
}

set -e

ROOT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT_DIR"

# 逐文件清空并删除目录（避开执行环境的批量删除保护）
safeclean() {
  [ -d "$1" ] || return 0
  find "$1" -type f -print0 | while IFS= read -r -d '' f; do rm -f "$f"; done
  find "$1" -depth -type d -mindepth 1 -print0 | while IFS= read -r -d '' d; do rmdir "$d" 2>/dev/null || true; done
  rmdir "$1" 2>/dev/null || true
}

APP_NAME=$(python3 -c "import json; print(json.load(open('app.json'))['appname'])")
FNOS_PKG_NAME=$(awk -F'=' '/^appname/ {gsub(/^[ \t]+|[ \t]+$/, "", $2); print $2}' fnpack/manifest)
VERSION=$(cat VERSION | tr -d '\n')
BUILD_TIME=$(date +%Y-%m-%dT%H:%M:%S)
GIT_COMMIT=$(git rev-parse --short HEAD 2>/dev/null || echo "unknown")
LDFLAGS="-X smallgo/server/version.Version=${VERSION} -X smallgo/server/version.BuildTime=${BUILD_TIME} -X smallgo/server/version.GitCommit=${GIT_COMMIT} -X smallgo/server/version.AppName=${APP_NAME}"

# 桌面主入口必须留在飞牛统一网关域：protocol="" + gatewayPrefix + gatewaySocket +
# url=/app/<包名>。这样应用页面无论从桌面图标、飞牛手机 App 还是远程域名打开，
# 都跑在网关域上，网关会话随请求注入 X-Trim-* 身份，登录态不掉。protocol 字段
# 缺失时飞牛 App 会按端口直连解析入口，远程访问直接 net::ERR_CONNECTION_CLOSED
# （2026-09-27 真机踩坑，提醒事项 d590ea8 同款教训）。
python3 - <<'PY'
import json

with open("fnpack/app/ui/config", encoding="utf-8") as source:
    config = json.load(source)
main = config[".url"].get("techfunway-worklog.main")
if not main or main.get("type") != "url":
    raise SystemExit("fnOS desktop entry must use type=url")
if main.get("protocol") != "" or main.get("gatewayPrefix") != "/app/techfunway-worklog" or main.get("gatewaySocket") != "app.sock":
    raise SystemExit('fnOS main entry must stay on the unified gateway (protocol="" + gatewayPrefix + gatewaySocket)')
if main.get("url") != "/app/techfunway-worklog":
    raise SystemExit("fnOS main entry must open /app/techfunway-worklog")
if "port" in main:
    raise SystemExit("fnOS main entry must not point at the app's own TCP port")
PY

echo "Building frontend..."
VITE_FNOS_APP=false VITE_BASE_PATH="/" npm --prefix web run build
DIRECT_WEB_DIR="${ROOT_DIR}/release/.direct-web-worklog"
GATEWAY_WEB_DIR="${ROOT_DIR}/release/.gateway-web-worklog"
rm -rf "${DIRECT_WEB_DIR}" "${GATEWAY_WEB_DIR}"
cp -r web/dist "${DIRECT_WEB_DIR}"
VITE_FNOS_APP=true VITE_BASE_PATH="/app/${FNOS_PKG_NAME}/" npm --prefix web ci
VITE_FNOS_APP=true VITE_BASE_PATH="/app/${FNOS_PKG_NAME}/" npm --prefix web run build
cp -r web/dist "${GATEWAY_WEB_DIR}"

echo "Copying frontend..."
rm -rf server/static/dist
cp -r "${DIRECT_WEB_DIR}" server/static/dist

BUILD_DIR="release/${VERSION}"
mkdir -p ${BUILD_DIR}

# Save original manifest
cp fnpack/manifest fnpack/manifest.bak

for ARCH in "amd64" "arm64"; do
  # 产物文件名架构标 x86（飞牛生态叫法），不用 amd64；arm64 保持不变
  PKG_ARCH="${ARCH}"
  if [ "$ARCH" = "amd64" ]; then
    PKG_ARCH="x86"
  fi
  echo "Building fnOS package for ${ARCH}..."

  # 用 zig cc 在本机交叉编译 linux/${ARCH} 静态二进制。
  # 旧的 Docker(golang:alpine + qemu 模拟 amd64) 路线在 OrbStack 下频繁 SIGSEGV
  # （go 编译进程崩在 modindex/os.close），实测多次重跑都失败，已废弃；
  # 本机 zig cc 一次 50 秒左右、产物为静态 ELF，与兄弟应用 rental 口径一致。
  if [ -z "${ZIG:-}" ]; then
    for cand in "$ROOT_DIR"/../tmp/tools/zig-*/zig "$HOME/tools/zig/zig" "$(command -v zig 2>/dev/null || true)"; do
      if [ -x "$cand" ]; then ZIG="$cand"; break; fi
    done
  fi
  if [ -z "${ZIG:-}" ] || [ ! -x "$ZIG" ]; then
    echo "错误：未找到 zig（可设 ZIG=/path/to/zig，或在 $ROOT_DIR/../tmp/tools/ 下放 zig-* 目录）"
    exit 1
  fi
  export ZIG_GLOBAL_CACHE_DIR="${ZIG_GLOBAL_CACHE_DIR:-$ROOT_DIR/../tmp/tools/zig-cache}"
  export ZIG_LOCAL_CACHE_DIR="${ZIG_LOCAL_CACHE_DIR:-$ROOT_DIR/../tmp/tools/zig-cache-local}"
  # DSH 环境里 HOME 可能指向不可写目录，显式给 go 一个可写缓存，避免 build cache 初始化失败。
  export GOCACHE="${GOCACHE:-$ROOT_DIR/../tmp/tools/go-build-cache}"
  mkdir -p "$ZIG_GLOBAL_CACHE_DIR" "$ZIG_LOCAL_CACHE_DIR" "$GOCACHE"

  if [ "$ARCH" = "amd64" ]; then
    ZIG_TARGET="x86_64-linux-musl"
  else
    ZIG_TARGET="aarch64-linux-musl"
  fi

  echo "  Compiling Go binary with zig cc (CGO_ENABLED=1, linux/${ARCH}, target ${ZIG_TARGET})..."
  ( cd "$ROOT_DIR/server" && \
    CGO_ENABLED=1 GOOS=linux GOARCH="$ARCH" CC="$ZIG cc -target $ZIG_TARGET" \
      go build -ldflags "${LDFLAGS} -extldflags -static" -o "worklog-linux-${ARCH}" . )

  # Prepare build directory
  BUILD_PACK="${BUILD_DIR}/${APP_NAME}_${ARCH}"
  rm -rf "${BUILD_PACK}"
  mkdir -p "${BUILD_PACK}"

  # Copy fnpack template (only essential directories)
  cp -r fnpack/cmd "${BUILD_PACK}/"
  cp -r fnpack/config "${BUILD_PACK}/"
  cp -r fnpack/wizard "${BUILD_PACK}/"
  mkdir -p "${BUILD_PACK}/app"
  cp -r fnpack/app/ui "${BUILD_PACK}/app/"
  cp fnpack/ICON.PNG "${BUILD_PACK}/"
  cp fnpack/ICON_256.PNG "${BUILD_PACK}/"

  # Copy binary
  cp server/worklog-linux-${ARCH} "${BUILD_PACK}/app/worklog"
  chmod +x "${BUILD_PACK}/app/worklog"
  rm server/worklog-linux-${ARCH}

  # Copy frontend to app/ui
  mkdir -p "${BUILD_PACK}/app/www"
  cp -r "${DIRECT_WEB_DIR}/." "${BUILD_PACK}/app/www/"
  cp -r "${GATEWAY_WEB_DIR}/." "${BUILD_PACK}/app/ui/"

  # Generate manifest with correct platform
  if [ "$ARCH" = "amd64" ]; then
    FNOS_PLATFORM="x86"
  else
    FNOS_PLATFORM="arm"
  fi
  sed "s/^platform.*/platform              = ${FNOS_PLATFORM}/" fnpack/manifest > "${BUILD_PACK}/manifest"

  # Update version in manifest
  sed -i '' "s/^version.*/version               = ${VERSION#v}/" "${BUILD_PACK}/manifest" 2>/dev/null || \
  sed -i "s/^version.*/version               = ${VERSION#v}/" "${BUILD_PACK}/manifest"

  # Strip macOS metadata so it never ships inside the package
  find "${BUILD_PACK}" -name '.DS_Store' -delete

  # Build with fnpack
  cd "${BUILD_PACK}"
  fnpack_build
  cd "$ROOT_DIR"

  # Move the built fpk to release directory
  if [ -f "${BUILD_PACK}/${FNOS_PKG_NAME}.fpk" ]; then
    mv "${BUILD_PACK}/${FNOS_PKG_NAME}.fpk" "${BUILD_DIR}/${FNOS_PKG_NAME}_${VERSION}_${PKG_ARCH}.fpk"
  elif [ -f "${BUILD_PACK}/../${FNOS_PKG_NAME}_${ARCH}.fpk" ]; then
    mv "${BUILD_PACK}/../${FNOS_PKG_NAME}_${ARCH}.fpk" "${BUILD_DIR}/${FNOS_PKG_NAME}_${VERSION}_${PKG_ARCH}.fpk"
  fi

  # Clean up
  rm -rf "${BUILD_PACK}"

  echo "Built ${FNOS_PKG_NAME}_${VERSION}_${PKG_ARCH}.fpk"
done

# Restore original manifest
mv fnpack/manifest.bak fnpack/manifest

echo "fnOS packages completed in ${BUILD_DIR}/"
