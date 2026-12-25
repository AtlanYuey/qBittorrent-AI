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
# 字幕字体：AY-Fonts（SIL OFL 1.1，可随程序分发）。
FONT_SUM=d059e79fbb6ad5b2aac3f3c87d7a050a9f9f9690818393fa3173c18050cf53b0
font=dist/fonts/AtlanYueySansRSC-SemiBold.ttf
if ! echo "$FONT_SUM  $font" | sha256sum -c --status 2>/dev/null; then
  mkdir -p dist/fonts
  curl -fsSL --retry 3 -o dist/fonts.zip https://github.com/AtlanYuey/AY-Fonts/releases/download/v1.0/AtlanYuey-Sans-R-SC-1.0.zip
  # Git Bash 不一定带 unzip，Windows 自带的 tar 也能解 zip。
  if command -v unzip >/dev/null; then
    unzip -oqj dist/fonts.zip '*/static/AtlanYueySansRSC-SemiBold.ttf' '*/OFL.txt' -d dist/fonts
  else
    /c/Windows/System32/tar.exe -xf dist/fonts.zip -C dist/fonts --strip-components=1 '*/static/AtlanYueySansRSC-SemiBold.ttf' '*/OFL.txt'
    mv dist/fonts/static/AtlanYueySansRSC-SemiBold.ttf dist/fonts/ && rmdir dist/fonts/static
  fi
  rm dist/fonts.zip
  echo "$FONT_SUM  $font" | sha256sum -c --status || { echo "字体文件校验不通过"; exit 1; }
fi
MAKENSIS="$(command -v makensis || echo "/c/Program Files (x86)/NSIS/makensis.exe")"
export MSYS2_ARG_CONV_EXCL='*'
win() { if command -v cygpath >/dev/null; then cygpath -w "$PWD/$1"; else echo "$PWD/$1"; fi; }
"$MAKENSIS" -V2 "-DVERSION=$VERSION" "-DEXE=$(win dist/ZhuiFan.exe)" "-DFONT=$(win "$font")" "-DFONTLIC=$(win dist/fonts/OFL.txt)" "-DICON=$(win internal/desktop/icon.ico)" \
  "-DOUT=$(win "dist/ZhuiFan-Setup-$VERSION.exe")" installer/zhuifan.nsi
ls -l dist
sha256sum dist/*.exe
