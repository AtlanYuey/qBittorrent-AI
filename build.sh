#!/usr/bin/env bash
# 打包 Windows 程序和安装包，输出到 dist/。在 Linux 上交叉编译，需要：
#   Go、Rust（rustup target add x86_64-pc-windows-gnu）、mingw-w64、NSIS（makensis）。
# 用法：./build.sh
set -euo pipefail
cd "$(dirname "$0")"
VERSION="$(sed -n 's/^version = "\(.*\)"/\1/p' ui/Cargo.toml | head -1)"
B=dist/AY-Anime
mkdir -p $B/fonts
# 界面和后台核心同时编译
(cd ui && cargo build --release --locked --target x86_64-pc-windows-gnu) & ui=$!
(cd cmd/ay-core && go run github.com/tc-hib/go-winres@v0.3.3 make --arch amd64 \
  --product-version "$VERSION.0" --file-version "$VERSION.0")
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath \
  -ldflags "-s -w -H windowsgui -X main.version=$VERSION" -o $B/ay-core.exe ./cmd/ay-core
wait $ui
cp ui/target/x86_64-pc-windows-gnu/release/{AY-Anime,ay-tray}.exe $B/
# 字体：AY-Fonts（SIL OFL 1.1，可随程序分发）。SC 用于界面，R SC 用于字幕。
font() { # 压缩包名 文件名 校验值
  echo "$3  $B/fonts/$2" | sha256sum -c --status 2>/dev/null && return
  [ -f "dist/$1" ] || curl -fsSL --retry 3 -o "dist/$1" "https://github.com/AtlanYuey/AY-Fonts/releases/download/v1.0/$1"
  unzip -oqj "dist/$1" "*/static/$2" '*/OFL.txt' -d $B/fonts
  echo "$3  $B/fonts/$2" | sha256sum -c --status || { echo "$2 校验不通过"; exit 1; }
}
font AtlanYuey-Sans-SC-1.0.zip AtlanYueySansSC-Regular.ttf 585f275ff52cf9f1ba7c937546f50a84cadbac848dc7ad4682ecf5f6a037f9c1
font AtlanYuey-Sans-SC-1.0.zip AtlanYueySansSC-SemiBold.ttf dc6d3fac282149cf4b62de77e70aaaed9a91a8fab762ad442656821f8305af9a
font AtlanYuey-Sans-R-SC-1.0.zip AtlanYueySansRSC-SemiBold.ttf ee78c38b941040d9db26f67637010425a3b55f5866f7a0635fdef53564f9bc4f
go run ./tools/licenses > $B/licenses.txt
OUT="AY-Anime-Setup-$VERSION"
makensis -V2 "-DVERSION=$VERSION" "-DBIN=$PWD/$B" "-DICON=$PWD/internal/desktop/icon.ico" "-DOUT=$PWD/dist/$OUT.exe" installer/ay-anime.nsi
(cd dist && rm -f "$OUT.zip" && zip -q -j "$OUT.zip" "$OUT.exe")
ls -l dist
sha256sum "dist/$OUT.exe"
