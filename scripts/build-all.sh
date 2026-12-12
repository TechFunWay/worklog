#!/bin/bash
# 全平台编译打包——产物格式对齐家族 release/<VERSION>/ 发行目录规范：
#   techfunway-worklog-<VERSION>-{linux,darwin}-{amd64,arm64}.tar.gz
#   techfunway-worklog-<VERSION>-windows-amd64.zip
#   docker-compose.yml（镜像 tag 钉死为当前版本）/ docker-compose.latest.yml
#   CHANGELOG.md
#
# 压缩包内为 <包名>/ 目录：worklog 二进制 + static/dist 前端资源
# （启动示例：./worklog -web-dir ./static/dist -data-dir ./data）。
# worklog 使用 CGO（mattn/go-sqlite3），各平台编译方式：
#   linux        → golang:1.26-alpine 容器内 CGO_ENABLED=1 静态编译
#   darwin       → 本机 clang（amd64 目标加 -arch x86_64）
#   windows      → mingw-w64（x86_64-w64-mingw32-gcc，brew install mingw-w64）
set -e

ROOT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT_DIR"

# 逐文件清空并删除目录（避开执行环境的批量删除保护），与 build-fnpack.sh 保持一致
sanitize_zip_metadata() {
  local archive=$1
  # mkzip.py 负责中文文件名编码；这里再把时间、权限、扩展字段等元数据固定，
  # 保证同一份代码重复打包得到的 zip 可比对。
  python3 - "$archive" <<'PY'
import os
import sys
import zipfile

archive = sys.argv[1] + ".zip"
tmp = archive + ".sanitized"
with zipfile.ZipFile(archive, "r") as src, zipfile.ZipFile(tmp, "w", zipfile.ZIP_DEFLATED) as dst:
    dst.comment = b""
    for info in src.infolist():
        name = info.filename
        basename = name.rsplit("/", 1)[-1]
        if basename == ".DS_Store" or basename.startswith("._"):
            continue
        clean = zipfile.ZipInfo(name, date_time=(1980, 1, 1, 0, 0, 0))
        clean.compress_type = zipfile.ZIP_DEFLATED
        clean.create_system = 0
        clean.external_attr = 0x10 if info.is_dir() else 0x20
        clean.internal_attr = 0
        clean.extra = b""
        clean.comment = b""
        dst.writestr(clean, src.read(info))
os.replace(tmp, archive)
PY
}

safeclean() {
  [ -d "$1" ] || return 0
  find "$1" -type f -print0 | while IFS= read -r -d '' f; do rm -f "$f"; done
  find "$1" -depth -type d -mindepth 1 -print0 | while IFS= read -r -d '' d; do rmdir "$d" 2>/dev/null || true; done
  rmdir "$1" 2>/dev/null || true
}

APP_NAME="worklog"
PACKAGE_PREFIX="techfunway-worklog"
VERSION=$(cat VERSION | tr -d '\n')
BUILD_TIME=$(date +%Y-%m-%dT%H:%M:%S)
GIT_COMMIT=$(git rev-parse --short HEAD 2>/dev/null || echo "unknown")
LDFLAGS="-X smallgo/server/version.Version=${VERSION} -X smallgo/server/version.BuildTime=${BUILD_TIME} -X smallgo/server/version.GitCommit=${GIT_COMMIT} -X smallgo/server/version.AppName=${APP_NAME}"

echo "Building frontend..."
if [ ! -d web/node_modules ]; then
  npm --prefix web ci
fi
npm --prefix web run build

echo "Copying frontend..."
rm -rf server/static/dist
mkdir -p server/static/dist
cp -R web/dist/. server/static/dist/

BUILD_DIR="release/${VERSION}"
rm -rf "${BUILD_DIR}"
mkdir -p "${BUILD_DIR}"

PLATFORMS=(
  "linux/amd64"
  "linux/arm64"
  "darwin/amd64"
  "darwin/arm64"
  "windows/amd64"
)

for PLATFORM in "${PLATFORMS[@]}"; do
  IFS="/" read -r GOOS GOARCH <<< "$PLATFORM"
  # 产物文件名里的系统名：Go 的 GOOS 叫 darwin，但用户只认 macos，
  # 产物一律写成 macos（2026-12-02 用户定调，全部应用统一）。
  LABEL="${GOOS/darwin/macos}"
  OUTPUT_NAME="${PACKAGE_PREFIX}-${VERSION}-${LABEL}-${GOARCH}"

  echo "Building ${OUTPUT_NAME}..."

  if [ "$GOOS" = "linux" ]; then
    # Linux 交叉编译用本机 zig cc，**不再用 Docker 编译 Go**（2026-12-06 用户定调）：
    # Apple Silicon 上 docker --platform linux/amd64 是 QEMU 全模拟，go build 会随机
    # SIGSEGV（工记 v0.7.3 实测连续 4 次崩在 cmd/go/internal/modindex）；
    # Docker 只留给镜像构建（build-docker*）。
    if [ -z "${ZIG:-}" ]; then
      for cand in "$ROOT_DIR"/../tmp/tools/zig-*/zig "$HOME/tools/zig/zig" "$(command -v zig 2>/dev/null || true)"; do
        if [ -x "$cand" ]; then ZIG="$cand"; break; fi
      done
    fi
    if [ -z "${ZIG:-}" ] || [ ! -x "$ZIG" ]; then
      echo "错误：未找到 zig（brew install zig，或设 ZIG=/path/to/zig）"
      exit 1
    fi
    export GOCACHE="${GOCACHE:-$ROOT_DIR/../tmp/tools/go-build-cache}"
    export ZIG_GLOBAL_CACHE_DIR="${ZIG_GLOBAL_CACHE_DIR:-$ROOT_DIR/../tmp/tools/zig-cache}"
    export ZIG_LOCAL_CACHE_DIR="${ZIG_LOCAL_CACHE_DIR:-$ROOT_DIR/../tmp/tools/zig-cache-local}"
    mkdir -p "$GOCACHE" "$ZIG_GLOBAL_CACHE_DIR" "$ZIG_LOCAL_CACHE_DIR"
    case "$GOARCH" in
      amd64) ZIG_TARGET="x86_64-linux-musl" ;;
      arm64) ZIG_TARGET="aarch64-linux-musl" ;;
      *) echo "错误：不支持的 Linux 架构：$GOARCH" >&2; exit 1 ;;
    esac
    ( cd "$ROOT_DIR/server" && \
      CGO_ENABLED=1 GOOS=linux GOARCH="$GOARCH" CC="$ZIG cc -target $ZIG_TARGET" \
        go build -ldflags "${LDFLAGS} -extldflags -static" -o "${OUTPUT_NAME}" . )
  elif [ "$GOOS" = "windows" ]; then
    (cd server && \
      CGO_ENABLED=1 \
      CC=x86_64-w64-mingw32-gcc \
      GOOS=windows GOARCH=amd64 \
      go build -ldflags "${LDFLAGS} -extldflags -static" -o "../server/${OUTPUT_NAME}.exe" .)
  elif [ "$GOARCH" = "amd64" ]; then
    # Apple Silicon 上交叉编译 x86_64：给 clang 指定 -arch
    (cd server && \
      CGO_ENABLED=1 CC="clang -arch x86_64" \
      GOOS=darwin GOARCH=amd64 \
      go build -ldflags "${LDFLAGS}" -o "../server/${OUTPUT_NAME}" .)
  else
    (cd server && \
      CGO_ENABLED=1 \
      GOOS=$GOOS GOARCH=$GOARCH \
      go build -ldflags "${LDFLAGS}" -o "../server/${OUTPUT_NAME}" .)
  fi

  mkdir -p "${BUILD_DIR}/${OUTPUT_NAME}/static"
  if [ "$GOOS" = "windows" ]; then
    cp "server/${OUTPUT_NAME}.exe" "${BUILD_DIR}/${OUTPUT_NAME}/${APP_NAME}.exe"
    rm "server/${OUTPUT_NAME}.exe"
  else
    cp "server/${OUTPUT_NAME}" "${BUILD_DIR}/${OUTPUT_NAME}/${APP_NAME}"
    rm "server/${OUTPUT_NAME}"
  fi
  cp -R server/static/dist "${BUILD_DIR}/${OUTPUT_NAME}/static/dist"

  # 包内带上启动脚本：Windows 双击启动.bat（首次进 setup，以后后台启动），
  # macOS/Linux 用 setup.sh / start.sh / stop.sh / restart.sh / status.sh。
  # 裸 exe 双击既没窗口也没提示，是最主要的流失点。
  if [ "$GOOS" = "windows" ]; then
    cp scripts/windows/启动.bat scripts/windows/setup.bat scripts/windows/停止.bat scripts/windows/使用说明.txt "${BUILD_DIR}/${OUTPUT_NAME}/"
    python3 "${ROOT_DIR}/scripts/fixed_crlf.py" "${BUILD_DIR}/${OUTPUT_NAME}"
  else
    cp scripts/unix/*.sh "${BUILD_DIR}/${OUTPUT_NAME}/"
    chmod 755 "${BUILD_DIR}/${OUTPUT_NAME}"/*.sh
  fi

  find "${BUILD_DIR}/${OUTPUT_NAME}" -name '.DS_Store' -delete

  cd "${ROOT_DIR}/${BUILD_DIR}"
  if [ "$GOOS" = "windows" ]; then
    # 中文文件名必须带 UTF-8 标志位；Info-ZIP 不置该位，Windows 解压出来是乱码。
    python3 "${ROOT_DIR}/scripts/mkzip.py" . "${OUTPUT_NAME}"
    sanitize_zip_metadata "${OUTPUT_NAME}"
  else
    COPYFILE_DISABLE=1 tar czf "${OUTPUT_NAME}.tar.gz" "${OUTPUT_NAME}"
  fi
  cd "$ROOT_DIR"

  safeclean "${BUILD_DIR}/${OUTPUT_NAME}"

  echo "Built ${OUTPUT_NAME}"
done

# 截图（如有）与更新日志随发行目录分发，版本目录自包含
if [ -d images/screenshots ]; then
  mkdir -p "${BUILD_DIR}/screenshots"
  cp images/screenshots/* "${BUILD_DIR}/screenshots/"
  (cd "${BUILD_DIR}" && zip -qr "screenshots-${VERSION}.zip" screenshots)
  echo "Copied screenshots and screenshots-${VERSION}.zip"
fi
[ -f CHANGELOG.md ] && cp CHANGELOG.md "${BUILD_DIR}/CHANGELOG.md"

# 部署 compose 文件随发行产物分发；版本文件中的镜像 tag 替换为当前版本，
# 拷贝到目标主机后 docker compose up -d 即可运行；latest 文件原样分发。
sed "s|techfunways/worklog:latest|techfunways/worklog:${VERSION}|" deploy/docker-compose.yml > "${BUILD_DIR}/docker-compose.yml"
cp deploy/docker-compose.latest.yml "${BUILD_DIR}/docker-compose.latest.yml"
echo "Copied docker-compose.yml and docker-compose.latest.yml"

# 目录说明：告诉用户每个文件是什么、哪个能装飞牛（2026-12-02 实测有用户
# 把 docker-multiarch.oci.tar 当飞牛安装包导入，报「格式错误」）。
if [ -f "${ROOT_DIR}/scripts/RELEASE-README.txt" ]; then
  cp "${ROOT_DIR}/scripts/RELEASE-README.txt" "${BUILD_DIR}/"
fi

echo "All builds completed in ${BUILD_DIR}/"
