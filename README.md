# 追番助手

装在长期开机的 Windows 电脑上，说一句“我要追《FX 战士久留美》”，之后的找源、下载、补集、配字幕、改名都由它完成。

- **自动选源**：按 CR → B-Global → Baha → 字幕组 的顺序选，同一级里再比字幕、画质、完整度和更新速度。选定后长期锁定，前三集内出现优先级更高的来源才会换。
- **出问题自己处理**：主源超过 6 小时没更新，先下备用源，主源补上后自动换回；主源断更就换来源；没人做种就换种子；单集找不到就从合集里只下那一集。
- **字幕**：优先用视频内封的简体字幕；只有繁体时转成简体；都没有时从 Telegram 字幕频道下载，并对照视频里的外语字幕自动校准时间。最后统一改成你的字体、字号和描边，文件名与视频相同。
- **归档**：`保存位置\2026-10\FX 战士久留美\FX 战士久留美 S01E01.mkv` 和同名 `.ass` 放在一起。
- **局域网访问**：设好密码后，家里其他电脑和手机用浏览器就能打开管理页面。

## 安装

需要 64 位 Windows 10 或更新版本，以及 qBittorrent 4.4 以上（增强版也可以）。

1. 在 qBittorrent 的“工具 → 选项 → Web UI”里勾选启用，设好用户名和密码，记下端口。
2. 运行 `ZhuiFan-Setup-1.0.0.exe`。安装包没有数字签名，Windows 可能提示“已保护你的电脑”，点“更多信息 → 仍要运行”。
3. 打开程序，按首页的清单完成设置：保存位置、qBittorrent、Telegram、访问密码。

qBittorrent 和追番助手要装在同一台电脑上，因为程序需要直接读写下载好的文件。

### Telegram

用来下载没有中文字幕的来源（例如多数 CR 片源）所缺的简中字幕。不登录也能追番，只是会优先选自带中文字幕的来源。

1. 打开 <https://my.telegram.org/apps>，登录后创建一个应用，得到 `api_id` 和 `api_hash`。
2. 填到“设置 → Telegram”并保存，点“显示登录二维码”，用手机 Telegram 的“设置 → 设备 → 扫描二维码”扫码。

登录凭证只保存在这台电脑上，用 Windows 账号加密。程序只读取你填的字幕频道；开启通知后会往你自己的收藏夹发消息。

### 网络

程序默认跟随 Windows 系统代理，也可以在“设置 → 网络代理”里指定。连接 qBittorrent 和局域网设备时不走代理。

### AI（可选）

不配置 AI 也能追番。配置 Claude 或任何 OpenAI 兼容接口（如 DeepSeek）后，可以听懂更随意的说法，并在 Telegram 上的译名与 Bangumi 不同时帮忙辨认。

## 可以怎么说

- 我要追《FX 战士久留美》
- 把《FX 战士久留美》换成桜都字幕组
- 《FX 战士久留美》更新到第几集了
- 暂停《FX 战士久留美》/ 继续追《FX 战士久留美》
- 检查更新

## 字幕样式

默认值取自 Aegisub 脚本 Auto AtlanYuey Mod：画布 3840×2160，字体 AtlanYuey Sans R SC SemiBold，字号 185，描边 6，阴影 0，边距 60。可以在设置里改，再点“套用到已有字幕”。

与原脚本不同的是：只有对白改成这个样式。画面上的招牌、标题和特效字保留原来的字体，位置和大小按画布比例换算，不会跑位。

这个字体来自 [AY-Fonts](https://github.com/AtlanYuey/AY-Fonts)，安装包里已经带了一份，安装时会装进 Windows。播放视频的电脑（或手机）上也要装它，否则播放器会用别的字体代替：在那台电脑上打开管理页面，“设置 → 字幕样式”里可以直接下载。

## 常见问题

- **其他电脑打不开页面**：确认已设置访问密码，安装时勾选了防火墙规则，两台设备在同一网络。
- **忘记访问密码**：在小主机上打开程序，“设置 → 访问与密码”可以直接重设。
- **字幕时间不对**：在番的详情页点那一集的“操作 → 调整字幕时间”，或者“换一个字幕”。
- **数据在哪里**：`%APPDATA%\ZhuiFan`，托盘菜单里可以直接打开。

## 从源码构建

需要 Go 和 [NSIS](https://nsis.sourceforge.io/)，在 Linux、macOS 或 Windows 的 Git Bash 里运行：

```bash
./build.sh 1.0.0
```

测试用 `go test ./...`。设置 `LIVE=1` 会访问真实资源站；设置 `QB_A`、`QB_B`、`QB_PORT_B` 会用两个真实的 qBittorrent 跑端到端测试。

## 致谢

思路参考了 [ani-rss](https://github.com/wushuo894/ani-rss) 和 [AutoBangumi](https://github.com/EstrellaXD/Auto_Bangumi)，代码为独立编写。安装包附带 [AtlanYuey Sans R](https://github.com/AtlanYuey/AY-Fonts) 字体，按 SIL Open Font License 1.1 分发。番剧信息来自 [Bangumi 番组计划](https://bgm.tv)，资源索引来自 [AnimeGarden](https://animes.garden)、蜜柑计划、Nyaa 和 AniBT。
