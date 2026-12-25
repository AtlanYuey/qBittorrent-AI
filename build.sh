#!/usr/bin/env bash
# 打包 Windows 程序和安装包，输出到 dist/。需要 Go 和 NSIS（makensis）。
# 用法：./build.sh [版本号]
set -euo pipefail
cd "$(dirname "$0")"
VERSION="${1:-1.0.0}"
mkdir -p dist
(cd cmd/zhuifan && go run github.com/tc-hib/go-winres@v0.3.3 make --arch amd64 \
  --product-version "$VERSION.0" --file-version "$VERSION.0")
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath \
  -ldflags "-s -w -H windowsgui -X main.version=$VERSION" -o dist/ZhuiFan.exe ./cmd/zhuifan
MAKENSIS="$(command -v makensis || echo "/c/Program Files (x86)/NSIS/makensis.exe")"
export MSYS2_ARG_CONV_EXCL='*'
win() { if command -v cygpath >/dev/null; then cygpath -w "$PWD/$1"; else echo "$PWD/$1"; fi; }
"$MAKENSIS" -V2 "-DVERSION=$VERSION" "-DEXE=$(win dist/ZhuiFan.exe)" "-DICON=$(win internal/desktop/icon.ico)" \
  "-DOUT=$(win "dist/ZhuiFan-Setup-$VERSION.exe")" installer/zhuifan.nsi
ls -l dist
