# Sweep 项目协作说明

最近核对：2026-12-27。本文记录仓库结构、实现边界和开发约定。

## 项目定位与技术栈

- Sweep 是 macOS 清理与空间整理工具，目前应用版本为 `0.1.0`（`mygo.json`）。目标是小体积、按需运行、清理前可审阅，普通清理可从系统废纸篓恢复。
- 使用 Go `1.27.3` 和固定版本 `github.com/egoist/mygo v0.10.0`，全部界面为原生 Go UI。应用界面使用 mygo 控件和原生绘图。官网 `website/` 为独立的 Web 项目。
- 直接依赖还包括 `purego` 和 `golang.org/x/sys`。构建不需要 cgo，不因局部改动引入新的运行时或重型依赖。
- 应用面向 macOS。非 Darwin 回退实现用于部分模块测试。
- 界面默认跟随系统语言：按 internal/i18n/locales 中的语言目录匹配；没有对应目录时使用英文。中文系统仍显示中文。文案通过稳定 key 查找，各语言目录使用相同 key。用户可见文案在展示时翻译；分类等业务值仍以中文为规范值。新增语言时添加 locales/<tag>.json。仓库说明默认展示英文 `README.md`，中文在 `README.zh.md`。Go 标识符及既有代码注释沿用当前风格。

## 代码导航

| 位置 | 职责 |
| --- | --- |
| `main.go` | 应用入口，调用原生 UI |
| `internal/ui/app.go`、`view.go` | 窗口、生命周期、应用状态、导航与页面分派 |
| `internal/ui/workflow.go`、`results.go`、`cleanup*.go` | 扫描工作流、筛选、分组选择、确认及回收反馈 |
| `internal/ui/ai*.go` | AI 数据分类审阅、专用管理及存储位置设置 |
| `internal/ui/operation_results.go` | 最近一次操作的逐项结果、筛选及完整原因 |
| `internal/ui/space*.go`、`treemap.go` | 空间快照、钻取、列表与矩形图联动 |
| `internal/ui/monitor*.go` | 状态监控、历史趋势、原生图表及进程图标 |
| `internal/ui/style.go` | 调色板、语义色、可访问性回退与有限的交互动画 |
| `internal/scan/` | 只读扫描、候选识别、文件身份与回收前复核、废纸篓操作 |
| `internal/scan/ai*.go`、`project_safety.go` | AI 数据格式/引用验证、worktree 和项目产物安全检查 |
| `internal/apps/` | 应用发现、元数据、持久展示缓存、运行状态与卸载计划 |
| `internal/rules/` | 内置声明式规则、路径能力约束、签名更新和回滚 |
| `internal/settings/` | 私有 JSON 配置、保护路径、项目目录和 AI 存储位置 |
| `internal/journal/` | 本机操作日志、脱敏、轮转，以及反馈 zip 打包 |
| `internal/system/` | macOS 只读指标采集、解析、采样差分、磁盘信息 |
| `internal/brand/`、`scripts/icon/`、`resources/icon.png` | 共享矢量标志与生成的应用图标 |
| `scripts/rules/`、`scripts/measure-idle.py` | 规则签名工具及真实应用资源占用测量 |

## 当前功能状态

- 导航包含概览、日常清理、空间整理、AI 与开发、应用管理、空间分析、大型文件、陈旧文件、重复文件、废纸篓、启动项目、状态监控和设置。
- 本机日志写在 macOS 的 `~/Library/Logs/Sweep`（当前文件和一份轮转备份）。记录启动、扫描、清理、回收、卸载、废纸篓、启动项、规则与应用更新、监控采样失败和设置错误。不记录文件内容、令牌或密钥；家目录前缀折叠为 `~`。设置的通用分区可导出反馈 zip（日志加上版本、系统、架构、界面语言），由用户选择保存位置，不自动上传。
- 日常清理检查常用应用缓存、日志、诊断报告、沙盒与群组容器中的可再生成缓存，以及 App Store、股市、拟我表情、音乐封面、设备服务缓存和地图等系统临时文件。Xcode 构建缓存也在此列。Application Support 中已核对的可再生成缓存和日志也在日常清理列出，包括 Obsidian 的 Cache、Code Cache、GPUCache 和 Service Worker/CacheStorage，以及 Claude Desktop 的 Cache、Code Cache、GPUCache、DawnGraphiteCache、DawnWebGPUCache 和 logs，还有 Steam 的 appcache、depotcache、steamapps/shadercache 和 logs。Steam 的 htmlcache 与 config/htmlcache 只列出已知可再生成缓存叶目录，Steam 运行中也只列出这些叶目录并保留，Cookies、History、Local Storage、IndexedDB 和登录状态保留。Word、Excel 和 PowerPoint 的容器 `Data/tmp` 按子项列出，跳过锁、剪贴板、配置、会话、插件和套接字；AutoRecovery 保留。`~/Library/Application Support/CrashReporter` 只列出超过 30 天的报告文件。最近 7 天内修改的项会列出，确认后可选。空间整理还检查开发工具缓存、VS Code/Cursor/CodeBuddy CN/VS Code Insiders/VSCodium/Trae/Trae CN/Windsurf/Kiro/Google Antigravity/Antigravity IDE/GitHub Desktop、Discord/Legcord/Vesktop/Slack/Teams/Obsidian/钉钉/Claude Desktop/Steam 的可再生成缓存或日志（VS Code、VS Code Insiders、VSCodium、Antigravity、Antigravity IDE 与 GitHub Desktop 含 Cache、Code Cache、GPUCache、DawnGraphiteCache、DawnWebGPUCache，Obsidian 含 Cache、Code Cache、GPUCache 和 CacheStorage，Teams 含 Application Cache，Vesktop 仅 sessionData 下的 Cache/Code Cache，Claude Desktop 仅上述固定叶目录，Steam 的 htmlcache 只列出已知可再生成缓存叶目录）、Xcode Products、Xcode DocumentationCache 与 DocumentationIndex、CoreSimulator Caches（不含 Devices）、默认常见项目目录与登记项目中的可重建产物及已验证 Agent linked worktree 内产物，以及下载和桌面中的旧安装包（限深递归，ZIP 需验证为完整应用或安装包）。
- Postman 分区仅检查 Cache 和 Code Cache，Notion 分区仅检查 Cache、Code Cache 和 Service Worker/CacheStorage，Figma 仅检查 `DesktopProfile/v<数字>` 下的五种缓存。飞书和 Lark 检查 aha 与 iron 对应配置中的 Service Worker/CacheStorage，以及 `LarkShell` / `LarkInternational` 下的 Cache、Code Cache、GPUCache、DawnGraphiteCache、DawnWebGPUCache，还有 `Library/Caches/LarkShell` 与 `Library/Caches/LarkInternational`。这两处和沙盒飞书 `Data/Library/Caches` 按子目录列出，跳过 `security` 并保护其中的设备密钥。沙盒飞书另检查同样的 CacheStorage。缓存叶目录整项回收，复核进程和文件占用。仍在保留期限内或应用运行中的项确认后可选。
- 日常清理和空间整理分别列出 Cursor 的两个编译缓存目录 `~/Library/Caches/cursor-compile-cache` 和 `~/Library/Application Support/Cursor/molten/compile-cache`。扫描和移入废纸篓前均检查 Cursor 和 Electron 的运行状态及文件占用。保留 `molten` 下的其他数据，包括账户信息和偏好设置。
- Homebrew 下载缓存继续由原缓存规则覆盖，brew 运行或状态不明时保留。
- 开发缓存覆盖 Poetry、Ruff、Mypy、pyenv、Corepack 与 npm 原生预编译缓存；编辑器缓存只覆盖内置清单中的精确 Cache/CachedData/GPUCache 等路径，WebStorage 仅识别每个配置目录下的 `CacheStorage`，不扫描 Local Storage、IndexedDB 或其他配置数据。
- 编辑器日志额外检查期限和占用。对应工具运行或状态未知时保留，Poetry 默认虚拟环境路径受保护。
- 两页使用相同安全校验。备份识别需要内容证据。选择范围和筛选外已选项保持可见。
- 浏览器缓存覆盖 Chrome、Edge、Brave、Arc、Vivaldi、Chromium、Dia、Helium、QQ 浏览器、Opera 的 `Library/Caches` 与 `Library/Application Support` 中已知配置缓存叶目录和共享 shader/component 缓存、Firefox `Library/Caches/Firefox/{Profiles/*,*}/cache2` 与 `Library/Application Support/Firefox/Profiles/*/cache2` 及 Safari 普通/沙盒 `WebKit/NetworkCache`、`WebKitCache`、`fsCachedData`，以及 `Library/Caches/com.apple.WebKit.Networking`。Chrome 支持目录还覆盖 `GPUPersistentCache`、`extensions_crx_cache`、`Crashpad/completed` 和机型模型缓存。配置缓存叶目录含 Application Cache；Service Worker 仅列出可核对来源且不在保护名单中的 CacheStorage。微信检查用户缓存、容器内 NetworkCache、`Documents/app_data/log`、`.wxapplet/WMPF`，以及 radium 网页配置中的 Cache 与 CacheStorage，并检查 `WeChat`、`Weixin`、`WeChatAppEx`。企业微信检查容器日志、`Data/Library/Caches` 子目录，以及 cefcache 中的 Cache、Code Cache、GPUCache 与 CacheStorage。聊天记录和接收文件保留。Arc 还覆盖支持目录直属和下一层中的固定可再生成缓存叶目录。引擎固定根目录与叶目录白名单，规则不能扩大到整个配置、容器或资源库。按完整缓存叶目录列出，不受缓存天数限制；执行前重新检查。文件正在使用时不可选。占用或运行状态无法确认时，确认后可选。Cookie、历史、密码、Local Storage、IndexedDB、Service Worker 的 ScriptCache、Safari TabSnapshots、网站数据和微信聊天数据保留。
- 内置规则保护已知 uv 缓存，不直接删除其桶或条目；通用缓存规则也不能覆盖。`~/Library/Caches/Codex` 同样不作为通用用户缓存清理；日常清理和空间整理不列出该目录或其子路径。`~/Library/Caches/com.openai.codex` 不整项目录列出，也不再用整目录保留规则隐藏。日常清理和空间整理只列出其中的 `fsCachedData`，以及 `Cache.db` 连同 `Cache.db-wal`、`Cache.db-shm`；扫描和移入废纸篓前检查这些文件是否占用。Sparkle 暂存位于 `org.sparkle-project.Sparkle/Installation`，下载中的文件可能在 `PersistentDownloads`。仍待安装或无法判断是否残留的更新保留；已安装或失败后留下的更新文件，仅在 Codex 与 Sparkle 更新程序都未运行且文件未打开时列出。卸载仍可按 Bundle ID 关联该应用缓存。`com.openai.codex.helper` 与 `com.openai.chat` 仍按普通缓存处理。npx 仅列出已验证元数据的完整旧执行环境，不拆分回收其内部片段，扫描与执行均检查属主和文件占用。Ruff、Parcel、SvelteKit 项目缓存由引擎验证缓存标记或实际依赖/配置证据，执行前重新读取。pytest 和 mypy 同样要求有效缓存标记；pytest 仅支持已知内置缓存布局，`d/` 插件数据、自定义键及未知文件使整项保留。
- npx 还需精确匹配已知元数据键、已知版本且依赖一致的锁文件、固定根目录布局，并拒绝嵌套 Git 标记及祖先仓库已跟踪的内容；规则不得改为子目录或绕过占用检查。
- 已知项目缓存的最小属主与文件占用检查由引擎强制执行。
- 浏览器缓存的索引、共享块、Simple Cache 伴随文件和 Safari blob 随完整缓存叶目录回收，不能单独列为候选。编辑器缓存仍保留期限与片段复核：共享块只随完整过期目录回收，关联流与未知伴随文件保留；Cache、Code Cache、GPUCache、DawnGraphiteCache、DawnWebGPUCache 的占用检查由引擎强制执行。
- 普通清理仅在真实权限错误时显示权限入口。某个目录没有读取权限时，只跳过这一处并记下警告，继续扫描后面的规则；取消和扫描上限仍然停止扫描。
- AI 与开发已盘点 Codex、Claude Code、Gemini CLI、Cursor、Hugging Face、Ollama、LM Studio 和 Playwright 的已知布局，支持自定义存储位置。可清理项显示可选容量，筛选可切换“可清理”和“仅查看”。结果按目录聚合，点击进入后通过面包屑返回；目录信息与子项详情在同一虚拟列表中按需展开。
- 可清理项支持行内复选框和详情选择，汇总候选包含通过校验的产物、会话和模型；批选仍仅限可重建产物，批选和取消选择只影响当前列表，其他目录或筛选外的已有选择继续显示并保留。策略保留项默认不选，勾选、全选或分类选择时先说明原因，确认后才加入选择，且不进入批选。
- 空间分析提供用户触发的“常见大占用”盘点，列出备份、模拟器、归档、容器数据、依赖缓存、系统日志及 90 天以上旧下载；不提供选择和清理。旧下载期限检查读取失败或预算耗尽时标为部分计量。目录可能重叠，不合计为可回收容量。
- 空间整理按 Bundle ID 检查用户资源库 `Caches`、`Application Support`、`Containers`、`Logs` 中的应用归属，默认不选。安装目录与 Spotlight 只证明已发现的安装，Finder 探针不能证明全局索引完整；覆盖未知时 `Application Support` 和 `Containers` 中归属不明的数据只展示、不清理，并阻止通用规则绕过；`Caches` 和 `Logs` 仍按常规期限、进程及文件占用检查处理，不保护整个 Caches 根目录。Apple、共享命名空间和已知保护项不列为残留。枚举上限 20,000 个节点，耗尽或目录无法读取时保护未完成范围，其他扫描继续。
- 扩展项目产物类型要求明确的顶层 Git 忽略项和项目标记，vendor 还验证依赖安装元数据；执行前重新读取证据。
- 应用管理有真实图标、版本、大小和持久展示缓存。卸载按 Bundle ID 审阅本体及关联文件，支持用户 LaunchAgents 精确及点分隔辅助项匹配（排除其他已安装应用标识）；能按 Bundle ID 归到该应用的关联文件默认一起选中，受保护路径不选，执行时额外发现失败则保留关联文件。归属合并安装目录与 Spotlight 发现的外部应用路径，标识忽略大小写，外部同标识副本视为共享；Spotlight 仅提供存在证据，ByHost、Cookies、WebKit WebContent、Application Scripts / Containers / FileProvider 关联数据按完整 Bundle ID 或点分隔后缀纳入，发现与执行均排除其他已安装应用归属。Group Containers 仅匹配完整 Bundle ID 目录，不匹配共享或团队前缀容器。另按 Bundle ID 纳入更新缓存、崩溃报告目录、自动保存、同步偏好，以及输入法、插件、偏好面板、快速查看、服务、聚焦、屏幕保护、框架和音频组件；不按应用显示名猜测，不删除系统级启动项、特权辅助工具、安装收据或符号链接。VS Code、VS Code Insiders、VSCodium、Cursor、CodeBuddy CN、Google Antigravity、Antigravity IDE、Trae、Trae CN、Windsurf、Kiro、GitHub Desktop、Claude Desktop、Postman、Notion、Figma、飞书、Lark、Arc、Vivaldi、Obsidian、Legcord 和 Vesktop 等支持目录按已知 Bundle ID 关联。Homebrew 仅只读检查 Caskroom 应用链接并提示 cask，不执行 brew、launchctl 或厂商卸载器。能按 Bundle ID 或已知支持目录归到该应用的数据随应用移入废纸篓；共享安装、归属无法确认、符号链接和受保护路径保留。
- 重复文件先按大小筛选；至少 1 MiB 的文件用头/中/尾各 4 KiB 样本排除不同内容，匹配后仍流式 SHA-256 校验，小文件保持单遍完整哈希。同一 inode 仅在完整哈希成功后去重，以保留硬链接别名失败回退，不重复计为可回收副本。保留副本在回收前再次完整校验。
- 达到候选上限时明确标记结果不完整。大型、陈旧和重复文件扫描允许普通资料中名为 `Library` 的目录，但排除系统资源库、当前用户资源库和 `.app` 包。
- 空间分析一次遍历形成有界层级快照，已保留的目录明细和缓存直接显示，正常钻取和返回不重扫；刷新重建分析范围。打开子目录时如果快照和缓存都没有该目录的明细，自动以其作为新的分析起点。过期标记随测量快照保存，重新选择原目录、取消或失败后恢复旧结果时仍保留，仅采用新测量后清除。虚拟目录列表与原生矩形图联动，区分逻辑大小、分配块、部分可读及索引明细未保留状态。
- 普通回收、卸载和废纸篓操作提供最近一次逐项执行结果，区分完成、失败、未处理及提示。支持按名称/路径/完整原因搜索、`⌘F` 聚焦、状态组合筛选及复制全部报告；搜索索引按需建立，复制不受筛选影响。取消后也要保留未开始条目的报告。
- 普通结果列表和废纸篓永久删除页明确显示筛选外已选项，批选只影响当前筛选结果；无匹配时可以清除搜索，筛选变化不清空原有选择。日常清理、空间整理、大型、陈旧、重复文件和 AI 可清理行支持右键单项回收，保留其他勾选。策略保留确认仅授权本次单项操作，仍需确认移入废纸篓。
- 启动项目解析应用图标及 launchd 持久覆盖；用户 LaunchAgents 可启停（禁用时卸载已加载任务，启用不主动启动），系统项只读，不改写配置或提权。
- 规则支持 Ed25519 签名包导入、手动 HTTPS 检查、安装及回滚。默认构建未配置发行 URL 和信任公钥，使用内置规则。
- 正式发布版通过 mygo 更新通道在启动时检查一次新版本，可在设置中关闭；检查有超时、无常驻轮询。检查读取 GitHub Release 上的 `update-darwin-<arch>.json`，下载该清单指向的签名 `.tar.gz`。下载需原生确认，使用 mygo 校验签名并暂存应用，由用户重启后生效。扫描、清理和卸载进行中不安装或重启，退出时取消检查和下载。
- 源码构建默认未启用更新通道。应用更新与清理规则更新使用不同密钥。
- 尚未实现恶意软件检测、浏览器历史/Cookie/密码清理、温度和风扇监控，以及自动后台清理。

## 文件操作必须保留的边界

- 扫描只读，结果默认不选。正常流程为显式扫描 → 审阅和选择 → 应用内确认面板 → 执行前复核 → 移入系统废纸篓 → 报告逐项结果。
- 目录快照每个节点独立读取新元数据，并以该次读取核对父级卷边界；回收前仍重新遍历，不复用扫描时的元数据。优化指纹编码时保持原有字节表示和子项摘要语义。
- 大型文件、陈旧文件、重复文件与项目发现按大小写不敏感方式排除 `.app` 应用包，包内目录也排除在普通扫描和项目登记起点之外。
- 执行前验证范围、保护路径、符号链接、卷边界、文件身份、大小和 mtime；目录还要复核子项元数据摘要。
- 文件变化或验证失败时保留内容。
- 受保护子路径也阻止父级候选整体回收。配置损坏或不可读取时暂停清理，修复配置后再继续。
- 项目产物需同时满足规则标记、闲置期限、深层源码活动、Git 已跟踪内容、嵌套仓库、属主进程和文件占用检查。
- 每个回收候选独立刷新属主/应用状态。运行中应用包的识别不区分 `.app` 后缀大小写。复核完成后、调用系统回收接口前再次检查取消，已交给系统的操作不承诺中断。声明了属主的开发缓存、AI 专用管理等流程，状态未知时保留；普通应用缓存的既有回退策略见 `process.go`。
- Agent linked worktree 本体和源码保留，只允许已验证的可重建产物进入批选。分支与归属仅查询 Git 元数据，不运行可能执行 clean/process 过滤器的 `git status`，修改状态明确标为未检查。配置、凭据、skills 和未知格式不作为垃圾清理。
- 登记项目内仅检查 `.codex/worktrees`、`.claude/worktrees` 和 `.cursor/worktrees` 这三种隐藏工作树路径。仅 AI 模式按工具根目录识别 Codex `shell_snapshots/` 与 Claude Code `shell-snapshots/` 的直属普通文件，以及 Codex `log/` 直属日志、Claude Code `debug/` 直属日志和 `file-history/` 直属目录。扫描和回收前核对文件名、文件头、身份、链接、保护路径、期限（缓存天数，至少 7 天）、进程和占用。过期且空闲的快照按可重建产物批选。日志和文件历史单独确认，不进入批选。仍在保留期限内、工具运行中、运行或占用状态未知时，确认后可选。文件正在使用、探测失败、符号链接、硬链接、保护路径、含 Git 标记或读取不完整的项不可选。配置、凭据、skills 和工作树本体不清理。`~/.codex/tmp` 是 Codex CLI 的 `arg0` 辅助目录，不列入垃圾清理。
- 仅 AI 模式还检查 macOS 用户临时目录的直属项，只列出名称匹配 `^\.com\.openai\.codex\.[A-Za-z0-9]{6}$` 的普通文件。目录用 `/usr/bin/getconf DARWIN_USER_TEMP_DIR` 解析，不信任 `$TMPDIR`；解析结果须为绝对路径，且符号链接解析后必须恰好为 `/private/var/folders/<xx>/<yy>/T`。至少保留缓存天数且不少于 7 天。检查进程名 `codex`、`Codex`、`ChatGPT` 以及 Bundle ID `com.openai.codex`；运行中或状态未知时可确认后选择。文件正在使用、硬链接、非当前用户属主或保护路径不可选。占用状态未知时可确认后选择。这些副本计入 AI 合计，不标记为已计入未盘点的临时目录。回收前重新解析临时目录并刷新 Bundle ID 运行状态；无法确认当前临时目录时保留。不列入 `codex-clipboard-*`、套接字、锁文件、整个临时目录或 `/private/tmp`。不进入“选择可重建产物”。
- 仅 AI 模式还检查 `~/Library/Caches/Codex` 中已核对的 Chromium 缓存叶目录，只列出真实目录 `Default/Cache`、`Default/Code Cache`、`codex-browser-app/Cache`、`codex-browser-app/Code Cache`，以及 `Default/Partitions` 每个直属子目录下的 `Cache` 和 `Code Cache`。只匹配完整目录名。不列出缓存根目录、`Default`、`codex-browser-app`、`Partitions`、分区目录本身、`GPUCache`、Cookie、Local Storage、IndexedDB、Session Storage、偏好设置或 `~/Library/Application Support/Codex`。叶目录及其父路径必须通过 `securePath`，路径组件不能是符号链接。单目录最多 50,000 个节点，超过上限时跳过并提示。至少保留缓存天数且不少于 7 天，按目录树内最新修改时间计算。检查进程名 `codex`、`Codex`、`ChatGPT` 以及 Bundle ID `com.openai.codex`；运行中或状态未知时可确认后选择。探测失败保持不可选。文件正在使用、树内普通文件硬链接、Git 标记、跨卷、非当前用户属主、不可读目录或保护路径不可选。占用状态未知时可确认后选择。这些目录计入 AI 合计。回收前确认路径仍是允许的叶目录，并刷新 Bundle ID 运行状态。不进入“选择可重建产物”。通用清理继续保留 `codex.preserve-cache`。`~/Library/Caches/com.openai.codex` 由日常清理和空间整理按缓存叶目录处理，不在本页重复列出。
- 仅 AI 模式还检查 `~/.cache/codex-runtimes` 的直属目录，只列出名称匹配 `^codex-runtime-install-[A-Za-z0-9._-]+$` 的目录。不列出 `codex-primary-runtime`、`codex-primary-runtime.backup-*`、`manual-install-*`、空后缀、文件、作为符号链接的候选目录或整个 `codex-runtimes`。候选目录本身以及 `~/.cache`、`~/.cache/codex-runtimes` 必须通过 `securePath`，路径组件不能是符号链接。目录内部的运行时符号链接用 `Lstat` 计量、不跟随，但允许存在。单目录最多 50,000 个节点；全部 `codex-runtime-install-*` 扫描另有独立的 200,000 节点上限，不占用后续模型或 worktree 的共享 `aiBudget`。超过上限时跳过该项或后续残留，并给出原因。至少保留缓存天数且不少于 7 天，按目录树内最新修改时间计算。检查进程名 `codex`、`Codex`、`ChatGPT` 以及 Bundle ID `com.openai.codex`；运行中或状态未知时可确认后选择。文件正在使用、树内普通文件硬链接、Git 标记、跨卷、非当前用户属主、不可读目录或保护路径不可选。占用状态未知时可确认后选择。这些目录计入 AI 合计。回收前刷新 Bundle ID 运行状态。不进入“选择可重建产物”。
- 仅 AI 模式还检查 `~/.local/share/claude/versions` 的直属子项，只列出名称匹配 `^[0-9]+(?:\.[0-9]+)+(?:-[A-Za-z0-9._-]+)?$` 的旧版本。不列出当前活跃版本、除活跃版本外最新修改的 1 个版本、非版本号命名项、符号链接、套接字、大小为 0 的项或整个 `versions` 目录。根目录及其关键父级须通过 `securePath`，且根目录为当前用户拥有的真实目录。`~/.local/bin/claude` 必须是符号链接，解析后须指向已解析 `versions` 目录的直属子项；缺失、断链或指向目录外时跳过整个目录，不猜测活跃版本。强制保留活跃版本和最新非活跃版本，避免误伤预下载尚未切换软链的新版本，并保留 1 个最近回退版本。候选若为目录，单目录最多 50,000 个节点，全部旧版本扫描另有独立的 200,000 节点上限，不占用后续模型或 worktree 的共享 `aiBudget`。至少保留缓存天数且不少于 7 天。检查进程名 `claude`、`Claude`；运行中或状态未知时可确认后选择。文件正在使用时不可选。占用状态未知时可确认后选择。跨卷、非当前用户属主、多硬链接普通文件或保护路径不可选。这些项计入 AI 合计。回收前重新解析启动软链、重算强制保留集，并复检身份、指纹、属主、保留期、进程和占用。不进入“选择可重建产物”。`~/.claude/projects`、`~/.claude/settings.json` 和 `~/.claude/paste-cache` 不列入。
- Codex 日志、会话与命令行快照均检查 `codex`、`Codex`、`ChatGPT` 和 Bundle ID `com.openai.codex`，回收前逐项刷新。进程或 Bundle ID 运行状态未知时，会话不可选，日志和命令行快照可在确认后选择。运行状态已确认且工具正在运行时，会话可在确认后选择。Gemini CLI 的 `tmp/<项目>/chats/session-*.jsonl` 仅识别已验证的主会话，项目目录可为短名称，关联数据按实际项目目录检查，保留期计入消息和元数据更新。旧版 JSON 仍要求项目哈希与目录名一致。
- Claude、Gemini，以及没有状态数据库且 `~/.codex/session_index.jsonl` 与 `~/.codex/cache/session_index.jsonl` 都已完整读取且均未引用的 Codex 会话，仅允许已验证、无关联数据的独立旧会话逐项选择，至少保留 90 天。任一索引引用该会话、任一索引读不完，或存在状态数据库时保留删除快照，确认后才可选。格式无法验证、内容变化、保护路径、占用未知和属主未知不能通过确认清理。
- 已知应用或工具正在运行、仍在保留期限内、会话有关联待办或索引，属于可确认的策略保留。保护路径、符号链接、硬链接、身份或内容变化、文件正在使用、探测失败、安装归属不明和共享数据保持不可选。确认后的项目默认仍不预选，移入废纸篓前重新检查身份、链接、大小、mtime 和保护路径；全选与分类选择不能跳过同一次确认。
- LM Studio 仅处理已验证的完整独立 GGUF v2/v3；分片、伴随配置和未知格式保留。
- Hugging Face 在已验证的传统 Hub 布局中，可将全部版本过期、无 refs 且无其他缓存仓库引用的模型缓存目录整项回收（含本仓库 blobs），不再重复列出子 snapshot；模型、数据集和 Space 均参与本地引用检查。
- Hugging Face 执行前重读引用图、逐个文件及最新下载锁的占用状态，检查保护范围、属主和元数据摘要。根部共享存储、绝对/跨仓库链接、共享硬链接、未知内容或读取不完整禁用整仓库回收；其余场景仍仅处理符合条件的旧 snapshot，保留 blobs。独占 blob 不拆分回收。本地引用检查不覆盖外部项目。Ollama manifests/layers 和 Playwright 浏览器环境只读盘点。
- Hugging Face / Ollama 模型详情使用扫描时形成的有界引用信息（最多 64 个名称）；区分本地布局已确认与不完整、引用大小与独占容量。无效 refs、缺失快照或不完整引用图保持保留；UI 渲染使用扫描结果，不读取模型文件。
- AI 父级盘点与子项通过 `AIInfo.IncludedIn` 避免容量重复计算；会话和模型不进入“选择可重建产物”。
- 废纸篓永久删除是独立流程，仅处理当前用户 `~/.Trash`，必须明确确认不可恢复。保留有边界的目录句柄删除、快照复核和数量上限；搜索、取消或部分扫描后不能清理全部。
- 清理、卸载或永久删除后应使相关空间结果过期并清除缓存。APFS 实际释放量可能与逻辑大小、分配块或移入容量不同。

## UI 与状态监控约定

- 应用管理列表及卸载审阅标题仅以绿色小圆点表示已确认运行的应用，不附状态文字、图例或提示。圆点叠在应用图标角上，名称保持对齐。进入页面、索引载入、扫描完成及准备审阅时后台刷新，取消旧任务并以代次隔离过期结果；刷新开始时隐藏旧状态，未运行或状态未知时隐藏；一轮刷新共用一次进程快照，不持续轮询。执行时仍独立检查运行状态。

- 保持现有扁平层级、低饱和语义色、细边框和克制圆角；主操作使用与品牌标志一致的绿色（深色模式 `#30D158`，浅色模式使用更深的绿色以保证文字对比度）。局部调整沿用现有布局，避免重复卡片和持续装饰动画。
- AI 与开发的结果页沿用清理页的扁平列表：顶部容量摘要与搜索、下方紧凑筛选，使用细分隔线和无底板行图标，目录钻取与详情仍共用一个虚拟列表；展开目录信息时一次性滚动到信息起点，后续条目顺排在信息下方，不持续锁定滚动。行内名称在上，工具、用途和路径在下；占用大小和可清理容量留在右侧。未选择时顶部主数字是可清理容量，有选择时是已选容量，已识别占用仍单独列出。
- 目录列表标为“已识别内容”。列表焦点高亮不能覆盖详情文字或改变复选框的品牌绿。
- 文件列表优先展示名称、路径、大小等实际信息，不逐行重复规则校验或清理流程。普通清理项的完整说明与规则来源保留在悬停提示中，保留项继续显示原因；AI 子项显示用途和最后修改日期，清理影响或保留原因可通过整行提示及展开详情查看。
- 日常清理和空间整理的结果列表按建议清理、暂不清理、不建议清理三段排列，不再先按分类再嵌套状态。未选择时，顶部主数字是建议清理容量；有选择时，主数字是已选容量，建议清理容量写在计数说明里。每段标题只写这一段的项数和容量，相同原因只在段标题出现一次。行内显示名称、分类和路径；原因不同时放在大小左侧，大小放在右侧。行尾用图标打开所在文件夹。暂不清理的项确认前不预选，不建议清理的项不可选。已测量的项显示大小；未测量的不建议清理项只显示原因。
- 大型文件、陈旧文件、重复文件和废纸篓沿用同一行布局：名称，其下是路径，原因和大小在右侧，行尾是打开所在文件夹的图标。分类与页面名称相同时不在行内重复。这些页没有建议清理、暂不清理、不建议清理三段，不套用那组分段。未选择时顶部主数字是当前列表容量，有选择时是已选容量。重复文件仍按保留副本分组，组标题写保留文件和副本数。陈旧文件的最后修改日期放在大小左侧。
- 应用管理列表沿用同一行布局：名称，其下是版本和路径，大小在右侧，行尾是打开所在文件夹的图标。真实应用图标和运行圆点保留。未选择时顶部主数字是当前列表容量，有选择时是已选容量。卸载审阅按应用分组，行标题用文件名，其下是分类和路径，大小在右侧；个人数据默认不选，受保护项保持不可选。不套用建议清理、暂不清理、不建议清理三段。
- 启动项目沿用同一行高和间距：名称用启动项标识，其下是路径，说明放在右侧，再右侧是启停开关和打开所在文件夹的图标。仍按用户启动项、系统启动项和系统守护进程分组。不显示文件大小，不提供清理选择。用户 LaunchAgents 可启停，系统项只读，开关旁标只读。
- 品牌标志为深色渐变圆角底板（约 `#1A2420` 到 `#0B100E`）上的亮色锥形扫帚笔触、辅助刷痕、四角星光和渐隐粒子，`internal/brand` 中 `LogoSVG`（界面内满版）、`AppIconSVG`（macOS 图标网格 824px 主体、无滤镜分层投影）与 `WebIconSVG`（官网满版不透明底板）共享同一组路径；修改后运行 `make icon` 重新生成 `resources/icon.png`、`website/public/sweep-icon.png` 和 `website/public/sweep.webp`。
- 功能图标在 `style.go` 的 `iconGlyphs` 中维护，统一 24 网格、1.6px 描边，加 22% 色调填充和少量实心点缀，以遮罩着色跟随语义色与高对比度。
- 场景插画（`scene_illustrations.go`，含概览主视觉 `hero`）原生绘制石墨底板、品牌绿渐变、柔光和星光，仅概览保留浮动信息卡片，重复文件插画保持双文件构图，其余插画以居中主体和分层动效呈现；入场绘入与悬停视差（轻微回弹）均为有限动画，静止后不再请求帧，减少动态效果时静止，高对比度时改为实色描边并去掉阴影与光晕。
- 侧栏选中指示条、导航图标悬停放大、概览图标徽章上浮和箭头位移同样是有限键控动画；扫描雷达脉冲仅在扫描进行时通过 Painter 以 30fps 重绘，不重建视图。
- 默认窗口 `1120×760`，最小 `960×680`，侧栏宽度 `192`。验证两个尺寸及浅色/深色。
- 使用 `style.go` 中的 palette、`wash` 和现有语义色，支持跟随系统、减少透明度、高对比度及减少动态效果。图标优先复用原生矢量符号，列表保持虚拟化和稳定 key。
- 设置页保留单页滚动，顶部提供通用、扫描条件、存储目录、保护清单和清理规则的分区定位；定位只触发一次原生 `ScrollIntoView` 并将焦点移至对应分区，Tab 从目标分区继续；分区标题不加入普通 Tab 停靠序列，不能持续锁住滚动或焦点。扫描条件按用途解释，目录设置明确不移动原文件；保护清单为空时保留入口说明，非空时使用高度有界的原生虚拟列表。通用分区在软件更新下方提供导出反馈。
- 视觉上与概览一致：页头复用 `heading` 并在右侧放状态胶囊；分区导航为 `soft` 底的胶囊分段（图标 + 文字）；分区标题带 28px `iconBadge`，分区内容放在一张 `panel` 分组卡片内，行之间用 `settingsDivider` 细线分隔，不再给每行单独描边。
- mygo 使用原生窗口材质 `VibrancyGlass`，现有画布、侧栏和卡片用半透明表面透出系统材质，文本与控件保持不透明；减少透明度和高对比度下回退实色，不添加逐卡片或逐行模糊。headless 检查布局与实色回退；桌面材质和系统对话框在真实 macOS 窗口验收。
- 状态监控仅在页面可见且未暂停时每 2 秒采样；离页、隐藏、最小化和退出及时停止，恢复时通过现有生命周期重建。禁止为了新图表新增常驻采样器。
- 状态页整体不滚动，CPU / 内存与磁盘 / 网络 / 电池卡片保持固定高度和列宽比例，仅下方最多 8 项的进程列表在剩余空间内滚动；CPU / 内存统一使用左侧主数值、右侧趋势图、下方分类明细与补充状态的布局。磁盘设备和网络接口使用下拉框切换，底部不展示额外的数量 / 切换说明行，图表利用剩余高度；切换来源时重建该来源曲线，不混合不同设备的历史。
- 指标卡统一为 `wash(categoryColor)` 底、圆角 12、标题前 22px `iconBadge`（cpu / memory / disk / network / battery），仅高对比度下补边框；页头复用 `heading` 并配状态胶囊。
- 进程区是一张 `panel` 卡片，计数说明放在卡片标题行右侧，CPU 列附带只作参考的占用短条（>100% 时封顶）。
- CPU/内存及吞吐历史最多 30 点。CPU/内存使用固定 0–100% 纵轴的面积趋势图，失败处曲线和填充均断开，实点仅标记有效的当前采样；内存同时展示已用占比，不将可能重叠的页面分类绘成堆叠总量。
- 磁盘只显示设备总吞吐，网络按接口分别收发；稳定跟踪同一来源，不把 VPN 与物理接口求和，不虚构磁盘读写拆分。磁盘使用灰蓝色、网络使用青色（发送为蓝色虚线），颜色复用 palette 并保留高对比度回退。
- 缺失、错误、读取中、无硬件与实测零值要区分。内存分类可能重叠；进程 CPU 为 `ps` 的单核口径，可能超过 100%，与整体 CPU 使用率口径不同。
- 当前电池图为 **居中的横向圆角电池轮廓**，内部按真实百分比填充并显示数字，下方居中显示状态、健康度和循环次数。
- 电池区使用柔和绿色，低电量（≤20%）的轮廓、填充及数字统一用琥珀色，高对比度保持数字可读。实现位于 `monitor_charts.go` 和 `monitor.go`。
- 进程使用 24px 真实应用图标和统一缺省符号，复用应用图标的有界缓存与工作队列，不在渲染期间同步读文件或查询进程。

## 性能与资源约束

- 目录选择器使用独立等待状态，不进入扫描活动视图；等待期间阻止重复打开、导航和扫描/清理，确认后才使用所选目录开始操作，取消保留原页面。
- 无用户触发时不扫描文件，一次一个主要操作，支持 context 取消。扫描进度约每 150ms 合并，普通结果默认上限 20,000 条，重复候选另有上限。
- 普通回收、卸载及保护清单裁剪复用结果移除逻辑，条目和选择数组按剩余数量分配；清空结果时释放搜索与展示索引，不让空页面保留整批扫描条目的底层数组。没有移除条目时不重建结果，卸载及保护清单流程仍按原行为清除选择。
- 空间层级索引最多 100,000 条子项、10,000 个目录及 8 MiB 路径/名称文本；矩形图最多 48 块。明细预算耗尽与真实测量不完整是不同状态。
- 空间统计直接遍历可见索引，不复制整份 `scan.Entry`；矩形图的小项汇总复用排序索引的尾部切片。进程解析仅维护最多 8 项的有序结果，保留 CPU/名称/PID 排序，拒绝 NaN/Inf，并复制最终显示字符串以释放整段命令输出。
- 系统命令保持超时、输出上限和只读约束；当前指标命令超时为 1.2 秒。不要将命令、全树扫描或大规模分配放入 UI 渲染路径。
- 静止页面不应持续请求帧。新增动画、缓存和队列都需要有界，并验证取消和窗口关闭时释放资源。

## 开发与验证命令

在仓库根目录运行；命令定义以 `Makefile` 为准。

```sh
go mod download
make dev                         # go tool mygo dev，原生桌面开发
go run .                         # 直接启动
go test ./internal/ui -count=1    # UI 定向回归示例
make test                        # go test -race -timeout 15m -count=1 ./...
make check                       # go vet + gofmt 检查
make build                       # build/sweep，CGO_ENABLED=0
make release                     # 本地 darwin/arm64 .app，跳过 dmg 与公证
make snapshots                   # 原生 headless 截图，输出 build/previews/
make benchmark                   # 扫描核心 benchmark
git diff --check
```

状态页专项截图可写到临时目录，避免把测试产物加入源码：

```sh
SWEEP_SNAPSHOT_DIR=/tmp/sweep-monitor-review \
  go test ./internal/ui -run '^TestMonitorChartsKeepMetricsAndProcessesReachable$' -count=1
```

- UI 验证使用 mygo `native.NewTester` / `NewTesterWith`、可访问节点、交互和图像，不使用浏览器或 Playwright 测试原生应用。`make snapshots` 不涵盖全部专用页面截图，按受影响页面选择测试。
- 测试使用 `t.TempDir()`、合成 fixtures、注入的进程/文件占用结果及模拟回收接口，不扫描或清理开发者个人数据，不为验证修改真实 AI 会话、模型或废纸篓。
- 扫描性能对比使用相同合成工作量、多次测量并检查返回结果；区分过滤、结果命中、空间计量、目录快照及内容哈希。`SWEEP_SCAN_BENCH_CPUPROFILE` 只用于单个子基准，排除 fixture 创建和清理。冷盘和真实目录单独测量。
- 文件安全改动补充命中/保留、符号链接、保护路径、执行前变化、失败与取消用例；先跑受影响包，再按影响范围执行全量 race、检查和构建。纯文档修改检查内容、路径和差异即可。
- 真实只读系统采样需显式运行 `SWEEP_LIVE_METRICS=1 go test ./internal/system -run TestLiveReadOnlyStatus -v`。`python3 scripts/measure-idle.py` 会启动真实应用，预热 30 秒并采样 60 秒。CPU/RSS 使用真实应用测量。
- 本地 `.app` 产物位于 `build/darwin-arm64/Sweep.app`。正式发行仍需 Developer ID 签名、公证及渠道配置。`make build` 只生成独立可执行文件。

## 修改与文档维护

- 开始前检查 `git status`；当前任务可能与较多未提交功能共存。只改本任务所需内容，不回滚、覆盖或提交无关变更。汇报本轮修改范围。
- 先找已有实现、相邻样式与测试，使用最小范围的修改。UI 调整保持原有清理范围和数据策略。
- 修改规则时同时检查 `internal/rules/builtin.json`、执行校验和测试；更新内置包需要同步递增 `BuiltinSequence`。发行私钥留在仓库外，不自行生成或提交正式密钥。
- 发布任务在原生 ARM / Intel runner 分别测试和打包。应用更新公钥由 Repository secret `MYGO_UPDATER_PUBLIC_KEY` 注入，私钥来自 Secret `MYGO_UPDATER_PRIVATE_KEY`；`scripts/release` 在构建前校验配对和可选规则通道，打包后复核两个架构的更新清单 URL、大小和签名。
- Release 同时上传两个架构的固定文件名 DMG、带版本号 DMG、`update-darwin-<arch>.json`、清单指向的 `sweep-<version>-darwin-<arch>.tar.gz`，以及覆盖这些文件的 `SHA256SUMS`。清单和签名归档必须一起出现。普通 ZIP 不上传。两个架构都上传完成后才公开 Release。
- 记录本轮运行的验证命令、结果和未覆盖部分。原生确认框、Finder 恢复、系统回收 API、VoiceOver 和真实窗口材质需与 headless 检查区分。
- 功能或安全边界变化时同步更新文档。仓库内维护英文 `README.md` 与中文 `README.zh.md`（使用与安全说明）及本文（协作约定）。`docs/` 仅保留本地参考资料，不纳入 Git。本地参考文件：
  - `docs/DESIGN.md`：设计参考。
  - `docs/RULES.md`：规则、签名与发布。
  - `docs/AI-CLEANUP-REVIEW.md`：AI 数据分类与安全审阅。
  - `docs/VALIDATION.md`：历史验证记录。
  - `docs/MOLE-IMPLEMENTATION.md`：功能参考映射。不要复制 Mole 源码，也不要执行它的清理脚本。
