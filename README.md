<div align="center">

<img src="internal/web/static/icon.svg" width="112" alt="">

# AY-Anime

Windows 上的自动追番软件

[下载](https://github.com/AtlanYuey/AY-Anime/releases/latest) ｜ [更新内容](#更新) ｜ [使用说明](docs/guide.md) ｜ [反馈问题](https://github.com/AtlanYuey/AY-Anime/issues)

</div>

告诉它想追哪些番，出了新的一集就会自动下载、配好字幕、改好名字，打开就能看。

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/img/recent-dark.webp">
  <img src="docs/img/recent.webp" alt="最近更新">
</picture>

## 功能

- 打字或者发图加番，一张新番表里的可以一次全加上
- 按更新日期排列，没看的、看过的、还没更新的分开放
- 右键标“已观看”
- 自动找资源下载，断更或没人做种时换别的来源
- 来源的先后顺序可以自己排，内置 11 个资源站，也能加自己的 RSS
- 字幕从视频和 Telegram 频道里找，用哪一家可以自己挑，字体样式统一
- 视频和字幕放在一起，按季度分文件夹
- 两台电脑一起用：一台一直开着下载，另一台用来看和操作
- 有新集能看了会弹通知
- 浅色、深色跟随系统
- 可以接 AI 来认图、聊天加番，用 ChatGPT 账号登录或者填 API 密钥都行，不接也能用

## 截图

| 发一张新番表，全部加上 | 我的追番 |
| :---: | :---: |
| <img src="docs/img/add.webp" alt="添加番剧"> | <img src="docs/img/shows.webp" alt="我的追番"> |
| **右键标“已观看”** | **挑字幕来源** |
| <img src="docs/img/seen.webp" alt="右键菜单"> | <img src="docs/img/subs.webp" alt="字幕来源"> |

## 更新

### 0.0.1

第一个公开版。和之前的测试版相比：

- 新增右键标“已观看”，看过的从列表里收起来，出了新的一集再出现
- 新增“没看的 / 全部”切换，左边的列表也分成“没看的”和“等更新”
- 新增通知：新的一集能看了，平时用的那台电脑右下角会弹出来
- 还没更新的番排到最后，写上哪天播
- “不追了”移到“···”菜单里，点了会再问一次
- 换了新图标

以后每一版改了什么，都写在[发布页](https://github.com/AtlanYuey/AY-Anime/releases)。

## 安装

需要 64 位 Windows 10 或 11，以及 [qBittorrent](https://www.qbittorrent.org/download) 4.4 以上（增强版也可以）。

1. 在 qBittorrent 的“工具 → 选项 → Web UI”里勾选启用，设好用户名和密码。
2. 到[发布页](https://github.com/AtlanYuey/AY-Anime/releases/latest)下载 `AY-Anime-Setup` 开头的 zip，解压后运行。
3. 第一次打开选“主端”，跟着引导走完。

安装时如果提示“Windows 已保护你的电脑”，点“更多信息 → 仍要运行”，因为安装包还没有数字签名。

还有一台电脑想一起用，就装同一个安装包，选“连接端”，输入主端上显示的配对码。连接端不用装 qBittorrent。

更新时直接运行新的安装包，在追的番和设置都会留着。

AI、Telegram 字幕、资源站、字幕样式怎么设置，见[使用说明](docs/guide.md)。

## 说明

AY-Anime 只检索公开的资源索引，交给你自己的 qBittorrent 下载，不提供也不存放任何影片和字幕。请遵守所在地的法律，支持正版。

## 致谢

- [ani-rss](https://github.com/wushuo894/ani-rss)、[AutoBangumi](https://github.com/EstrellaXD/Auto_Bangumi)：思路参考
- [Bangumi 番组计划](https://bgm.tv)：番剧信息
- [AnimeGarden](https://animes.garden)、蜜柑计划、Nyaa、AniBT、動漫花園、ACG.RIP、萌番组、末日動漫、MioBT、漫猫动漫：资源索引
- [OpenCC](https://github.com/BYVoid/OpenCC)：简繁转换词典
- [models.dev](https://models.dev)：AI 服务商目录

用到的全部开源组件写在安装文件夹的 `licenses.txt` 里。

## 许可

[MIT](LICENSE)。附带的 [AtlanYuey Sans R](https://github.com/AtlanYuey/AY-Fonts) 字体按 SIL Open Font License 1.1 分发，其他组件沿用各自的许可。

想自己编译，见[从源码构建](docs/build.md)。
