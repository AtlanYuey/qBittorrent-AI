# 从源码构建

[返回首页](../README.md)

在 Linux 上交叉编译，需要 Go、Rust（`rustup target add x86_64-pc-windows-gnu`）、mingw-w64 和 [NSIS](https://nsis.sourceforge.io/)：

```bash
./build.sh
```

| 目录 | 内容 |
| --- | --- |
| `cmd/ay-core`、`internal` | 后台程序（Go） |
| `ui` | 界面和右下角图标（Rust） |
| `installer` | 安装包，以及在 Windows 上检查安装、升级、卸载的脚本 |

测试：

```bash
go test ./...
```

```bash
cd ui && cargo test
```

设置 `LIVE=1` 会访问真实资源站；设置 `QB_A`、`QB_B`、`QB_PORT_B` 会用两个真实的 qBittorrent 跑完整流程。

推送后由 GitHub Actions 打包并在 Windows 上检查。在网页上发布版本后，这次提交检查通过的安装包会自动附到发布页。
