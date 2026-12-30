<p align="center"><img src="website/public/sweep-icon.png" alt="Sweep" width="96"></p>

<h1 align="center">Sweep</h1>

<p align="center"><strong>清理之前，先看清楚。</strong></p>

<p align="center">中文 · <a href="./README.md">English</a></p>

<p align="center">
  <a href="https://github.com/amlun/sweep/releases/latest"><img src="https://img.shields.io/github/v/release/amlun/sweep?label=Release&color=188438" alt="Release"></a>
  <a href="https://github.com/amlun/sweep/actions/workflows/ci.yml"><img src="https://github.com/amlun/sweep/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
  <img src="https://img.shields.io/badge/macOS-Apple%20%E8%8A%AF%E7%89%87%20%7C%20Intel-1f2023?logo=apple" alt="macOS">
  <img src="https://img.shields.io/badge/Go-1.27.3%2B-00ADD8?logo=go&logoColor=white" alt="Go">
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-188438.svg" alt="MIT"></a>
</p>

<p align="center"><a href="https://awesomemygo.dev/apps/mac-sweep"><img src="https://awesomemygo.dev/badge.svg" alt="Listed on Awesome MyGo"></a></p>

Sweep 是一款开源的 macOS 清理与空间整理工具，用 Go 和 [mygo](https://github.com/egoist/mygo) 原生 UI 编写。它把缓存、日志、开发工具和 AI 工具的数据整理成一张清单：**扫描只读，结果默认不勾选，你确认之后才移入废纸篓。**

[下载](#下载) · [功能](#能做什么) · [清理与权限](#清理是怎么进行的) · [功能边界](#sweep-不做的事) · [开发](#开发)

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="website/public/images/overview-dark.webp">
  <img src="website/public/images/overview-light.webp" alt="Sweep 概览">
</picture>

## 下载

| 芯片 | 下载 |
| --- | --- |
| Apple 芯片 | [Sweep-darwin-arm64.dmg](https://github.com/amlun/sweep/releases/latest/download/Sweep-darwin-arm64.dmg) |
| Intel | [Sweep-darwin-amd64.dmg](https://github.com/amlun/sweep/releases/latest/download/Sweep-darwin-amd64.dmg) |

- **安装**：打开 DMG，把 `Sweep.app` 拖进“应用程序”即可。
- **签名与公证**：发布包经过 Developer ID 签名和 Apple 公证。
- **发布文件**：同一 Release 还提供带版本号的 DMG、两个架构的更新清单、清单指向的签名归档和 `SHA256SUMS`，见 [Releases](https://github.com/amlun/sweep/releases)。
- **自动更新**：正式发布版在启动时读取更新清单检查新版本，可在设置中关闭。确认后下载签名归档并校验，重启后生效，不常驻后台检查。安装位置不可写时，请手动下载新版。

## 能做什么

| 功能 | 内容 |
| --- | --- |
| **日常清理** | 常用应用缓存、Chrome / Safari / Edge / Brave / Chromium / Dia / Helium / QQ 浏览器 / Opera / Firefox / 微信 / 飞书缓存、日志、诊断报告、超过 30 天的崩溃报告、沙盒缓存、部分系统容器缓存和 Xcode 构建缓存。Obsidian、Discord、Claude Desktop、Steam 等 Application Support 里的可再生成缓存也会列出。Steam 的 htmlcache 保留 Cookies、History、Local Storage、IndexedDB 和登录状态。<br>最近 7 天内修改的一般缓存和日志会列出，确认后可选。浏览器或微信的已知缓存目录可整项清理，不受该期限限制。<br>Firefox 覆盖 `Library/Caches/Firefox/{Profiles/*,*}/cache2` 和 `Library/Application Support/Firefox/Profiles/*/cache2`。 |
| **空间整理** | 开发工具缓存，以及 VS Code、Cursor、CodeBuddy CN、VS Code Insiders、VSCodium、Trae、Trae CN、Windsurf、Kiro、Google Antigravity、Antigravity IDE、GitHub Desktop、Discord、Legcord、Vesktop、Slack、Teams、Obsidian、钉钉、Claude Desktop 和 Steam 的可再生成缓存或日志。VS Code、VS Code Insiders、VSCodium、Google Antigravity、Antigravity IDE 与 GitHub Desktop 检查 Cache、Code Cache、GPUCache、DawnGraphiteCache 和 DawnWebGPUCache。Postman 分区仅检查 Cache 和 Code Cache。另检查 Notion、Figma、飞书和 Lark 的指定缓存目录。Word、Excel 和 PowerPoint 的容器临时文件会列出；锁文件、剪贴板和 AutoRecovery 保留。<br>Xcode 构建产物、Xcode 文档缓存、模拟器缓存、默认项目目录与已登记项目里的构建产物。模拟器设备保留。按 Bundle ID 盘点应用归属不明的数据。<br>下载和桌面中的旧安装包，可在子目录中查找。ZIP 只有在内容完整且确认为应用或安装包时才会列出。 |
| **AI 与开发** | Codex、Claude Code、Gemini CLI、Cursor、Ollama、LM Studio、Hugging Face 等工具的数据。<br>会话、模型、运行环境和项目产物分开列出。可清理项显示可选容量，筛选可切换“可清理”和“仅查看”。已验证的 Codex 日志，以及 Claude Code 日志和文件历史，在保留期后可以清理；只因策略保留的项目确认后才能勾选。仅此页列出 `~/Library/Caches/Codex` 下已核对的 `Cache` 和 `Code Cache` 叶目录，包括 `Default`、`codex-browser-app` 以及 `Default/Partitions` 直属分区中的这两类目录。Cookie、Local Storage、IndexedDB、会话和偏好设置保留。 |
| **空间分析** | 目录列表与矩形图联动，一层层看清空间去了哪里。已有明细的目录直接显示；打开还没有明细的子目录时，自动以它为新的分析起点。<br>“常见大占用”入口点击后计量设备备份、模拟器、归档、容器数据、依赖缓存、系统日志及旧下载，不提供清理操作。 |
| **状态监控** | CPU、内存、磁盘、网络、电池和最活跃的进程；只在页面可见时每 2 秒采样。 |
| **更多工具** | 应用管理与卸载、大型文件、陈旧文件、按内容比对的重复文件、废纸篓、启动项目、保护清单、签名规则。 |

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="website/public/images/cleanup-dark.webp">
    <img src="website/public/images/cleanup-light.webp" alt="日常清理结果" width="720">
  </picture>
</p>

## 清理是怎么进行的

1. **扫描**：只读取，不改动任何文件。
2. **审阅**：结果默认不勾选。日常清理和空间整理按建议清理、暂不清理和不建议清理分段列出；未选择时顶部显示建议清理容量，有选择时显示已选容量。大型文件、陈旧文件、重复文件、废纸篓、应用管理和启动项目使用同一行布局，重复文件仍按保留副本分组。每一项都写明来源和理由。右键点按或按住 Control 点按可清理的条目，选择“移入废纸篓”即可单独确认，其他勾选保持不变。
3. **复核**：移入前再次检查路径边界、符号链接、文件身份、大小和修改时间。有变化、受保护或无法确认的条目会跳过。
4. **移入废纸篓**：调用系统废纸篓 API，可以在 Finder 中恢复。永久清空废纸篓需要在废纸篓页面单独确认。

## 本机日志

Sweep 会在这台 Mac 上记下自己的工作：启动、扫描、清理和错误。文件在 `~/Library/Logs/Sweep`。设置的「通用」里，**导出反馈**会把这些日志，以及应用版本、系统、架构和界面语言，保存成你指定的 zip。Sweep 不会上传这个文件。

### 清理范围

- 日常清理和空间整理分别列出 Cursor 的两个编译缓存目录 `~/Library/Caches/cursor-compile-cache` 和 `~/Library/Application Support/Cursor/molten/compile-cache`。扫描和移入废纸篓前均检查 Cursor 和 Electron 的运行状态及文件占用。保留 `molten` 下的其他数据，包括账户信息和偏好设置。
- **应用卸载**按 Bundle ID 精确匹配关联文件。
  - 能归到该应用的关联文件随应用移入废纸篓。
  - 共享数据、符号链接、受保护路径和归属不明的文件会保留。
  - 系统应用、Sweep 自身和正在运行的应用不会被卸载。
- **AI 数据**需要逐项明确选择。
  - 只读或无法确认归属的数据交还给原工具管理，例如 Ollama 模型和 Playwright 浏览器。Codex 会话只有在根目录和 cache 下的会话索引都读完且都没有引用时才能清理；任一索引引用或读不完时要先确认。
- **项目产物**在扫描和移入前都会检查源码活动、Git 已跟踪内容和嵌套仓库。
- **保护清单**里的路径，以及包含它们的父目录，在扫描和移入时都会保留。
- **浏览器缓存**覆盖 Chrome、Edge、Brave、Arc、Vivaldi、Chromium、Dia、Helium、QQ 浏览器、Firefox 和 Safari。
  - 按精确缓存目录整项列出，索引和共享数据不拆分清理。
  - Safari 覆盖 NetworkCache、WebKitCache、fsCachedData 和 WebKit 网络缓存。Chrome 支持目录还覆盖 GPUPersistentCache、extensions_crx_cache、已完成的崩溃报告和机型模型缓存。
  - Arc 还覆盖支持目录直属及下一层目录中的固定可再生成缓存叶目录。
  - Service Worker 只清理可核对来源的 CacheStorage。保留 Cookie、历史、密码、Local Storage、IndexedDB 和 ScriptCache。
  - 文件正在使用时不可选。占用或运行状态无法确认时，确认后可选。
- **微信缓存**检查用户缓存、容器日志、小程序缓存和网页 Cache / CacheStorage，不进入聊天记录、下载文件或整个容器。
- **飞书 / Lark 缓存**按 `Library/Caches/LarkShell`、`Library/Caches/LarkInternational` 和沙盒缓存的子目录列出。`security` 和其中的设备密钥保留。
- **uv 缓存**由 uv 自己管理。
  - Sweep 会保护 `~/.cache/uv` 和 `~/Library/Caches/uv`。
  - 请改用 [uv 官方缓存命令](https://docs.astral.sh/uv/concepts/cache/#cache-safety)。
- **Codex 桌面版缓存**按目录分开处理。
  - 日常清理和空间整理会跳过 `~/Library/Caches/Codex` 及其子路径。
  - 日常清理和空间整理不把 `~/Library/Caches/com.openai.codex` 整项目录列出，只列出 `fsCachedData`，以及 `Cache.db` 连同其 wal/shm 文件，并检查是否占用。
  - Sparkle 待安装更新，以及正在下载或安装的暂存会保留。已安装或失败后留下的更新文件，仅在 Codex 和 Sparkle 更新程序都未运行、文件未打开时列出。无法判断是待安装还是残留时保留。卸载仍可按 Bundle ID 关联该应用缓存。
  - 仅“AI 与开发”列出已核对的 `Cache` 和 `Code Cache` 叶目录。叶目录及其父路径不能是符号链接。Cookie、Local Storage、IndexedDB、会话、偏好设置和 `~/Library/Application Support/Codex` 保留。

清理缓存或卸载应用前，请先退出相关应用。

### 启动项目

启动项目支持应用图标与用户 LaunchAgents 开关；系统项只读。启用不主动启动进程，禁用会尝试停止已加载任务，不改写配置。

### 完全磁盘访问权限

日常清理、空间整理或废纸篓提示权限不足时，可点击“打开权限设置”，在 **系统设置 → 隐私与安全性 → 完全磁盘访问权限** 中添加并开启实际运行的 `Sweep.app`，然后完全退出、重新打开并扫描。没有读取权限的位置会跳过，其余项目继续扫描。

用 `go run` 启动时，还需检查启动它的终端或开发工具的权限。

## Sweep 不做的事

恶意软件检测、浏览器历史清理、温度与风扇监控、后台自动扫描。没有遥测。

## 开发

### 从源码构建

需要 macOS、Go **1.27.3+** 和 Xcode 命令行工具（用于签名）。构建不需要 cgo。

```sh
git clone https://github.com/amlun/sweep.git
cd sweep
make release                      # 构建 arm64 .app，临时签名
open build/darwin-arm64/Sweep.app
```

开发时常用的命令：

```sh
go tool mygo dev                  # 原生窗口开发模式
go run .                          # 直接启动
make test                         # 全部测试（-race）
make check                        # go vet + gofmt 检查
make build                        # 裁剪调试信息的 build/sweep
make snapshots                    # headless UI 截图，输出到 build/previews
make benchmark                    # 扫描核心基准
```

`go tool mygo build -platform darwin/universal` 可以构建双架构包。`docs/` 存放本地参考资料，不纳入版本控制。

### 规则

缓存和开发工具的清理规则是声明式的，保存在 [`internal/rules/builtin.json`](internal/rules/builtin.json)。Sweep 支持导入经过 Ed25519 签名的规则包、手动检查更新；默认构建没有配置在线发布地址，只使用内置规则。发布时如何开启规则通道见 [发布指南](.github/RELEASING.md)。

### 官网

官网是 [`website/`](website/) 下独立的 React + Vite + Tailwind CSS 静态站点，部署在 Vercel：Root Directory 设为 `website`，构建命令 `npm run build`，输出目录 `dist`。

```sh
cd website
npm ci
npm run dev
```

### 持续集成与发布

| 工作流 | 作用 |
| --- | --- |
| [CI](.github/workflows/ci.yml) | PR 或手动运行时分别在 Apple 芯片与 Intel 环境运行检查、测试和生产构建；推送到分支时不运行。不打包应用、不生成 ZIP、不上传安装产物 |
| [Website](.github/workflows/website.yml) | `website/` 有改动时 lint 并构建官网 |
| [Release](.github/workflows/release.yml) | 推送 `v*` 标签时分别构建两个架构，签名、公证及校验通过后发布 DMG、更新清单、签名归档和 `SHA256SUMS` |

```sh
git tag v0.2.0 && git push origin v0.2.0
```

需要配置的 Apple 凭据和完整流程见 [发布指南](.github/RELEASING.md)。

### 目录

```text
main.go              应用入口
internal/ui/         mygo 原生窗口、页面和虚拟结果列表
internal/scan/       只读扫描、重复检测、回收前复核
internal/apps/       应用缓存、元数据、关联文件与卸载计划
internal/rules/      声明式规则包、能力校验与路径解析
internal/settings/   私有 JSON 偏好配置
internal/system/     系统指标采集、速率差分与大小格式化
resources/icon.png   应用图标（由 scripts/icon 生成）
website/public/sweep-icon.png  官网满版图标（由 scripts/icon 生成）
scripts/             图标生成、规则签名和资源占用测量
website/             官网
```

### 实现细节

<details>
<summary><strong>文件安全</strong>：复核、卸载、AI 数据、保护清单与废纸篓的具体规则</summary>

回收前还会核对目录子项的元数据摘要。重复文件先按大小分组，大文件用少量内容排除差异，最终以完整 SHA-256 比对确认。回收前重新校验内容和保留副本。文件变化或无权读取时保留。

移入废纸篓后可在 Finder 恢复。清空废纸篓后释放空间，APFS 实际释放量可能与显示大小不同。永久删除需要单独确认，删除后无法恢复。

应用卸载按 Bundle ID 精确识别用户 Library 下的缓存、日志、偏好设置、恢复状态和支持文件，以及按同一标识匹配的更新缓存、崩溃报告、自动保存、同步偏好、输入法、插件、偏好面板、快速查看、服务、聚焦、屏幕保护、框架和音频组件。能归到该应用的关联文件默认一起选中，移入废纸篓。不按应用显示名猜测。同标识多份应用、符号链接、受保护路径和归属无法确认的数据会保留。列表、缓存和卸载统一使用安装目录边界；应用发现最多深入 8 层、读取 10,000 个目录条目，不跟随符号链接。无法完整扫描安装目录或读取某个应用标识时，只允许处理选中的应用本体，保留关联文件。

执行时再次检查归属，防止审阅期间新增应用副本后继续清理共享数据。归属合并安装目录及 Spotlight 在其他位置发现的应用，Bundle ID 忽略大小写；外部同标识副本也使关联文件保持共享。Spotlight 仅证明已发现的应用存在，不能证明全局覆盖完整。系统应用、Sweep 自身和仍在运行的应用不执行卸载；用户 LaunchAgents 按完整 Bundle ID 或点分隔辅助项名称列出并默认选中，执行时查询失败则保留关联文件，发现其他属主则保留对应项；不执行服务卸载命令；ByHost 偏好设置、Cookies、WebKit WebContent、FileProvider、Application Scripts 和 Containers 按完整 Bundle ID 或点分隔后缀纳入，并排除其他已安装应用的归属。Group Containers 仍只关联完整 Bundle ID 的独立目录，团队前缀和共享群组容器保留。VS Code、VS Code Insiders、VSCodium、Cursor、CodeBuddy CN、Google Antigravity、Antigravity IDE、Trae、Trae CN、Windsurf、Kiro、GitHub Desktop、Claude Desktop、Postman、Notion、Figma、飞书、Lark、Arc、Vivaldi、Obsidian、Legcord 和 Vesktop 等支持目录按已知 Bundle ID 关联，并随应用移入废纸篓。只读检查 Homebrew Caskroom 的应用链接并提示已识别的 cask，不自动运行 brew 或厂商卸载器。系统级启动项、特权辅助工具、安装收据和共享容器需要厂商卸载器处理。

应用索引保存在 `~/Library/Caches/Sweep/applications.json`，缓存只供展示，卸载前仍需读取真实文件并重新复核。

应用列表与卸载审阅在确认应用正在运行时显示一个绿色圆点；进入应用管理、列表更新或准备审阅时在后台检查，不持续轮询。未运行或状态未知时不显示圆点。

批量清理和卸载取消后会分别报告已处理和全部未处理项，未开始的条目也计入剩余数量。清理、卸载或清空废纸篓会使空间分析结果过期并清除目录缓存，重新扫描后恢复有效状态。

最近一次操作提供逐项执行结果，可按已完成、失败、未处理及提示筛选，搜索名称、完整路径与原因（⌘F），并复制包含全部结果的完整报告。普通结果列表明确提示筛选外已选项，无匹配时可清除搜索。项目产物在扫描及回收前检查深层源码活动、Git 已跟踪内容和嵌套仓库；过时扩展重读编辑器标记，每个回收候选重新查询属主状态。无法验证安全条件时保留内容。

仅“AI 与开发”逐个列出 Codex 的 `shell_snapshots/` 和 Claude Code 的 `shell-snapshots/` 中已验证的命令行快照，支持自定义工具目录。快照按缓存天数保留，最少 7 天。过期、工具已退出、文件未占用、无额外硬链接且未受保护的快照才可直接选择。仍在保留期限内或工具确知正在运行时可以确认后选择。默认不选，过期项可用“选择可重建产物”批选，移入废纸篓前会再次检查。下次运行命令时工具会重新生成快照。

Codex 的 `log/` 和 Claude Code 的 `debug/`、`file-history/` 会列出已验证的直属日志或文件历史。过期且空闲的项可以清理；仍在保留期限内或工具确知正在运行时要先确认。符号链接、保护路径、占用或属主未知、以及含 Git 标记的目录不能通过确认清理。这些项不进入“选择可重建产物”。`~/.codex/tmp` 不列入。配置、凭据、skills 和工作树本体仍不清理。

macOS 用户临时目录里，仅列出 Codex 桌面版留下的直属普通文件，名称须为 `.com.openai.codex.` 加 6 位字母或数字。过期、Codex 已退出、文件未占用且属主可确认的项可以清理；仍在保留期限内或 Codex 确知正在运行时要先确认。剪贴板图片、套接字、目录、无前导点的同名文件和其他临时项不列入。这些项不进入“选择可重建产物”。

`~/.cache/codex-runtimes` 里，仅列出 Codex 桌面版安装运行环境时留下的直属目录，名称须为 `codex-runtime-install-` 加至少一位字母、数字、`.`、`_` 或 `-`。候选目录本身以及 `~/.cache`、`~/.cache/codex-runtimes` 不能是符号链接。目录内部的运行时符号链接不跟随，但允许存在。单目录最多 50,000 个节点，全部此类残留另有独立的 200,000 节点扫描上限；超过上限时跳过并提示。过期、Codex 已退出、目录未占用且属主可确认的项可以清理；仍在保留期限内或 Codex 确知正在运行时要先确认。已安装的运行环境、备份目录、`manual-install-*`、文件、作为符号链接的候选目录和整个 `codex-runtimes` 不列入。这些项不进入“选择可重建产物”。

`~/Library/Caches/Codex` 里，仅列出已核对的 Chromium 缓存叶目录：`Default/Cache`、`Default/Code Cache`、`codex-browser-app/Cache`、`codex-browser-app/Code Cache`，以及 `Default/Partitions` 每个直属子目录下的 `Cache` 和 `Code Cache`。只匹配完整目录名，且叶目录必须是真实目录。不列出缓存根目录、`Default`、`Partitions`、分区目录本身、`GPUCache`、Cookie、Local Storage、IndexedDB、Session Storage 或偏好设置。叶目录及其父路径不能是符号链接。过期、Codex 已退出、目录未占用且属主可确认的项可以清理；仍在保留期限内或 Codex 确知正在运行时要先确认。文件正在使用、探测失败、保护路径或路径变化时保留。这些项不进入“选择可重建产物”。日常清理和空间整理仍跳过整个 `~/Library/Caches/Codex`。

`~/.local/share/claude/versions` 里，仅列出 Claude Code 留下的直属旧版本，名称须为带点的版本号，可带 `-` 后缀。`~/.local/bin/claude` 必须是指向该目录直属子项的符号链接；缺失、断链或指向目录外时保留全部版本。当前活跃版本和除它以外最新修改的 1 个版本不列入。过期、Claude Code 已退出、文件未占用且属主可确认的项可以清理；仍在保留期限内或 Claude Code 确知正在运行时要先确认。文件仍被占用时不能选。占用或运行状态无法确认时，确认后可选。非版本号命名项、符号链接、套接字、整个 `versions` 目录，以及 `~/.claude/projects`、`~/.claude/settings.json`、`~/.claude/paste-cache` 不列入。这些项不进入“选择可重建产物”。

Gemini CLI 的 JSON 和 JSONL 会话均按历史记录处理。Codex 日志、会话和命令行快照同时检查命令行和桌面应用的运行状态。AI 会话和模型需逐项明确选择，不进入“选择可重建产物”。Claude Code、Gemini CLI，以及没有状态数据库且根目录和 cache 下的会话索引都未引用的 Codex 会话，只处理已验证、没有关联数据的独立旧会话，至少保留 90 天。任一会话索引仍可能引用、或索引读不完的会话要先确认。模型的共享、未知或仍在使用状态不能靠确认清理。LM Studio 只处理完整独立的 GGUF v2/v3 模型。Ollama 的 manifests/layers 和 Playwright 浏览器环境只读。

策略保留项默认不选。勾选、全选或选择这一段时会说明保留原因，确认后才加入选择。保护路径、链接、文件变化、占用或属主未知、共享数据和安装归属不明的项目不能靠确认变成可删除。确认过的项目在移入废纸篓前仍会重新检查。

Hugging Face 中，某个模型的全部缓存版本都已过期，且没有本地 refs 或其他缓存仓库引用时，可以把整个模型缓存目录作为一项移入废纸篓。仍有保留版本时，只处理符合条件的旧 snapshot，共享权重保留。详情显示本地版本引用和数据块大小；共享数据的大小已计入上级目录。

空间整理默认检查已存在的 `~/Projects`、`~/dev`、`~/Dev`、`~/GitHub`、`~/Code`、`~/Developer`、`~/src`、`~/workspace`、`~/repos`，并与手动登记的目录合并。Codex、Claude Code、Cursor 的 linked worktree 只检查其中的构建产物，不清理工作树本身。登记项目中的 `.codex/worktrees` 也适用。

项目产物还包括 `dist`、`.turbo`、`.output`、`.astro`、`.angular`、`.expo`、`.dart_tool`、`zig-cache` / `zig-out`、`coverage`、`.tox` / `.nox`、`vendor`、`obj`、`.cxx`、`.terragrunt-cache`。这些目录需要项目标记和顶层 `.gitignore` 记录；`vendor` 还需要 Go modules 或 Composer 的安装元数据。

“常见大占用”只计量目录，可打开空间分析或在 Finder 中查看，不能从这里清理。各位置可能重叠，容量不相加。旧下载只统计完整子项都超过 90 天的内容，检查读取失败或达到预算上限时标为部分计量。

应用归属检查覆盖用户资源库 `Caches`、`Application Support`、`Containers`、`Logs` 中以 Bundle ID 命名的目录。`/Applications`、`~/Applications` 和 Spotlight 仅提供已安装证据，不能证明其他位置没有应用；覆盖范围无法确认时，`Application Support` 和 `Containers` 数据仅供查看并受保护；`Caches` 和 `Logs` 仍按常规期限、进程及文件占用检查清理。枚举上限为 20,000 个节点，下载、桌面和项目扫描继续。

保护清单保存到偏好配置；扫描和回收时都保留受保护路径及包含它们的父级候选。应用卸载也保留已保护的关联文件。设置损坏或无法读取时暂停清理，可在设置页重新读取。空间分析只做计量。

废纸篓仅扫描当前用户 `~/.Trash`，不包含外接卷。顶层符号链接、跨卷与无法读取的条目保留并提示；搜索、部分扫描或取消后不允许“清理全部”。永久删除前重新验证文件快照，使用有边界的目录句柄逐项移除，目录仅在空时删除；新增、已变化和受保护内容保留。单个条目最多处理 100,000 个节点，达到上限交由 Finder；取消可保留部分未处理内容，删除操作无法撤销。显示容量采用逻辑大小。

</details>

<details>
<summary><strong>性能验证</strong>：基准、剖析、空闲占用与状态采集口径</summary>

```sh
make benchmark                  # 扫描核心基准
make snapshots                  # 原生 headless UI 截图
python3 scripts/measure-idle.py  # 可见窗口：预热 30 秒、采样 60 秒并关闭
SWEEP_LIVE_METRICS=1 go test ./internal/system -run TestLiveReadOnlyStatus -v
```

扫描基准使用临时合成文件树，覆盖扁平/多目录过滤、进度回调、大量结果命中、陈旧文件、空间索引、重复文件内容校验和目录快照。创建与清理文件不计入 `ns/op`、`B/op` 或 `allocs/op`；每次扫描都核对结果数量和计数，另外报告 `ns/file`。基准测量的是合成文件树的热缓存表现；冷盘和真实目录需单独测量。

```sh
# 对比同一套基准的多次结果，避免将不同工作量的 ns/op 混在一起。
go test ./internal/scan -run '^$' -bench '^(BenchmarkScan|BenchmarkStamp)$' -benchmem -benchtime=200ms -count=5

# 仅剖析选中的扫描阶段，排除测试文件创建与清理；每次只选择一个子基准。
SWEEP_SCAN_BENCH_CPUPROFILE=/tmp/sweep-scan-cpu.pprof \
  go test ./internal/scan -run '^$' -bench '^BenchmarkScan$/^SnapshotNested10000$' -benchtime=40x
go tool pprof -top /tmp/sweep-scan-cpu.pprof
```

macOS 批量元数据后端目前只在 `*_test.go` 中做原型对照，正式扫描仍使用逐项元数据读取。原型基准：

```sh
CGO_ENABLED=0 go test ./internal/scan -run '^(TestBulkPrototype|TestOrderedBulkPrototype)' -count=1
CGO_ENABLED=0 go test ./internal/scan -run '^$' -bench '^BenchmarkBulkPrototype$' -benchmem -benchtime=300ms -count=5
```

运行 `measure-idle.py` 测量真实应用资源占用时，保持窗口可见并避免鼠标、键盘操作；日志和 JSON 指标写入 `build/metrics/`。无用户触发时不扫描文件；一次一个任务，目录分批读取，进度每 150ms 合并，结果默认上限 20,000 条，重复候选数同样有上限。阈值与测量结果需要结合硬件和文件树评估。

状态采集直接使用 Mach CPU 计数、`vm.loadavg` 和有超时、输出上限的 macOS 只读工具；不引入 gopsutil。监控保留最近 30 个 CPU 样本；内存页面分类不可简单相加，可清除页属于回收口径；磁盘显示累计读写量的差分，不区分读写方向；网络分接口计量，避免将 VPN 和物理接口相加。电池来自 `ioreg`（Apple Silicon 按 CurrentCapacity/MaxCapacity 计算电量）；进程来自 `ps`，CPU 为近 1 分钟衰减平均，与整体使用率口径不同。温度和风扇数据尚未实现。

</details>

## 贡献

欢迎通过 Issue 反馈问题，或提交 Pull Request。提交前请运行 `make check` 和 `make test`；涉及界面的改动请附上 `make snapshots` 的截图，并注明 macOS 版本和芯片类型。新增清理规则时，请说明数据来源、能否重建，以及为什么可以安全移入废纸篓。

## 致谢

[mygo](https://github.com/egoist/mygo) 提供原生 UI；

[Mole](https://github.com/tw93/Mole) 提供了磁盘分析、深度清理、卸载与状态监控的功能参考。

感谢 [LINUX DO](https://linux.do) 社区。

## License

[MIT](LICENSE)
