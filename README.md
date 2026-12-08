<p align="center"><img src="website/public/sweep-icon.png" alt="Sweep" width="96"></p>

<h1 align="center">Sweep</h1>

<p align="center"><strong>清理之前，先看清楚。</strong></p>

<p align="center">
  <a href="https://github.com/amlun/sweep/releases/latest"><img src="https://img.shields.io/github/v/release/amlun/sweep?label=Release&color=188438" alt="Release"></a>
  <a href="https://github.com/amlun/sweep/actions/workflows/ci.yml"><img src="https://github.com/amlun/sweep/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
  <img src="https://img.shields.io/badge/macOS-Apple%20%E8%8A%AF%E7%89%87%20%7C%20Intel-1f2023?logo=apple" alt="macOS">
  <img src="https://img.shields.io/badge/Go-1.27.3%2B-00ADD8?logo=go&logoColor=white" alt="Go">
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-188438.svg" alt="MIT"></a>
</p>

Sweep 是一款开源的 macOS 清理与空间整理工具，用 Go 和 [mygo](https://github.com/egoist/mygo) 原生 UI 编写。它把缓存、日志、开发工具和 AI 工具的数据整理成一张清单：**扫描只读，结果默认不勾选，你确认之后才移入废纸篓。**

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="website/public/images/overview-dark.webp">
  <img src="website/public/images/overview-light.webp" alt="Sweep 概览">
</picture>

## 下载

| 芯片 | 下载 |
| --- | --- |
| Apple 芯片 | [Sweep-darwin-arm64.dmg](https://github.com/amlun/sweep/releases/latest/download/Sweep-darwin-arm64.dmg) |
| Intel | [Sweep-darwin-amd64.dmg](https://github.com/amlun/sweep/releases/latest/download/Sweep-darwin-amd64.dmg) |

打开 DMG，把 `Sweep.app` 拖进“应用程序”即可。发布包经过 Developer ID 签名和 Apple 公证。同一 Release 还提供带版本号的 DMG、两个架构的 `update-darwin-*.json` 和 `SHA256SUMS`，见 [Releases](https://github.com/amlun/sweep/releases)。正式发布版在启动时读取这份清单检查新版本，可在设置中关闭；下载更新和重启都由你确认，不常驻后台检查。清单指向的签名归档不在 Release 上，下载更新时请改用上面的 DMG。安装位置不可写时，请手动下载新版。

## 能做什么

| | |
| --- | --- |
| **日常清理** | 常用应用缓存、Chrome / Safari 网页缓存、日志和 Xcode 构建缓存。最近 7 天内修改的内容默认保留，天数可在设置中调整。浏览器退出后，可列出独立的旧缓存；有关联文件或共享数据的缓存会一起保留，整个目录都过期后才可整项清理。 |
| **空间整理** | 开发工具缓存、VS Code、Cursor 与 CodeBuddy CN 的可重建缓存、Xcode 构建产物、已登记项目里的构建产物，以及下载和桌面中的旧安装包。安装包可在子目录中查找；ZIP 只有在内容完整且确认为应用或安装包时才会列出。 |
| **AI 与开发** | Codex、Claude Code、Gemini CLI、Cursor、Ollama、LM Studio、Hugging Face 等工具的数据。会话、模型、运行环境和项目产物分开列出，每项都标明“可清理”或“仅查看”。 |
| **空间分析** | 目录列表与矩形图联动，一层层看清空间去了哪里；已经测过的目录不会重新扫描。 |
| **状态监控** | CPU、内存、磁盘、网络、电池和最活跃的进程；只在页面可见时每 2 秒采样。 |
| **更多工具** | 应用管理与卸载、大型文件、陈旧文件、按内容比对的重复文件、废纸篓、启动项目、保护清单、签名规则。 |

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="website/public/images/cleanup-dark.webp">
    <img src="website/public/images/cleanup-light.webp" alt="日常清理结果" width="720">
  </picture>
</p>

## 清理是怎么进行的

1. **扫描**：只读取，不改动任何文件，也不会为了列出结果去运行清理脚本。
2. **审阅**：结果默认不勾选，每一项都写明来源和理由。
3. **复核**：移入前再次检查路径边界、符号链接、文件身份、大小和修改时间。有变化、受保护或无法确认的条目会跳过。
4. **移入废纸篓**：调用系统废纸篓 API，可以在 Finder 中恢复。永久清空废纸篓需要在废纸篓页面单独确认。

几条需要知道的边界：

- **应用卸载**按 Bundle ID 精确匹配关联文件，个人数据默认不选；系统应用、Sweep 自身和正在运行的应用不会被卸载。
- **AI 数据**需要逐项明确选择。只读或无法确认归属的数据交还给原工具管理，例如 Codex 会话、Ollama 模型和 Playwright 浏览器。
- **项目产物**在扫描和移入前都会检查源码活动、Git 已跟踪内容和嵌套仓库。
- **保护清单**里的路径，以及包含它们的父目录，在扫描和移入时都会保留。
- **浏览器缓存**中的旧索引和共享数据不会单独清理，避免影响仍保留的缓存；整个目录都超过保留期限后，才会一并列出。
- **uv 缓存**由 uv 自己管理。Sweep 会保护 `~/.cache/uv` 和 `~/Library/Caches/uv`，请改用 [uv 官方缓存命令](https://docs.astral.sh/uv/concepts/cache/#cache-safety)。

扫描与移入之间，外部程序仍可能修改文件，这不是原子的文件系统事务；清理缓存或卸载应用前，请先退出相关应用。

**完全磁盘访问权限**：日常清理、空间整理或废纸篓提示权限不足时，可点击“打开权限设置”，在 **系统设置 → 隐私与安全性 → 完全磁盘访问权限** 中添加并开启实际运行的 `Sweep.app`，然后完全退出、重新打开并扫描。用 `go run` 启动时，还需检查启动它的终端或开发工具的权限。

## Sweep 不做的事

恶意软件检测、浏览器历史清理、温度与风扇监控、后台自动扫描。没有遥测。

## 从源码构建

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

`go tool mygo build -platform darwin/universal` 可以构建双架构包。`docs/` 用于本地设计和验证记录，不纳入版本控制；使用说明以本 README 为准，功能状态以源码和测试为准。

## 规则

缓存和开发工具的清理规则是声明式的，保存在 [`internal/rules/builtin.json`](internal/rules/builtin.json)。Sweep 支持导入经过 Ed25519 签名的规则包、手动检查更新；默认构建没有配置在线发布地址，只使用内置规则。发布时如何开启规则通道见 [发布指南](.github/RELEASING.md)。

## 官网

官网是 [`website/`](website/) 下独立的 React + Vite + Tailwind CSS 静态站点，部署在 Vercel：Root Directory 设为 `website`，构建命令 `npm run build`，输出目录 `dist`。

```sh
cd website
npm ci
npm run dev
```

## 持续集成与发布

| 工作流 | 作用 |
| --- | --- |
| [CI](.github/workflows/ci.yml) | 推送和 PR 时分别在 Apple 芯片与 Intel 环境运行检查和测试，上传临时签名的 ZIP 包 |
| [Website](.github/workflows/website.yml) | `website/` 有改动时 lint 并构建官网 |
| [Release](.github/workflows/release.yml) | 推送 `v*` 标签时分别构建两个架构，签名、公证及校验通过后发布固定文件名和带版本号的 DMG、更新清单和 `SHA256SUMS` |

```sh
git tag v0.2.0 && git push origin v0.2.0
```

需要配置的 Apple 凭据和完整流程见 [发布指南](.github/RELEASING.md)。

## 目录

```text
main.go              应用入口
internal/ui/         mygo 原生窗口、页面和虚拟结果列表
internal/scan/       只读扫描、重复检测、回收前复核
internal/apps/       应用缓存、元数据、关联文件与卸载计划
internal/rules/      声明式规则包、能力校验与路径解析
internal/settings/   私有 JSON 偏好配置
internal/system/     系统指标采集、速率差分与大小格式化
resources/icon.png   应用图标（由 scripts/icon 生成）
scripts/             图标生成、规则签名和资源占用测量
website/             官网
```

## 实现细节

<details>
<summary><strong>文件安全</strong>：复核、卸载、AI 数据、保护清单与废纸篓的具体规则</summary>

扫描不会删除文件，结果默认不勾选。回收前需要选择条目、原生确认，再验证路径边界、符号链接、文件身份、大小和修改时间；目录还会复核子项元数据摘要，重复文件还会重新校验内容和保留副本。变化或无权读取的项目会跳过。普通清理调用系统废纸篓 API；独立的废纸篓页面提供经确认的永久删除，不静默提权。

重复文件先按大小分组，大文件再用少量内容排除明显不同的文件。最终列出的重复项都经过完整 SHA-256 比对，清理前还会重新验证要保留的副本。

移入废纸篓后可在 Finder 恢复；清空废纸篓后才真正释放空间。进行缓存清理或应用卸载前请退出相关应用。扫描与回收之间仍有外部程序修改文件的竞争窗口，这不是原子文件系统事务。测试使用临时目录和模拟回收适配器，不清理个人数据。

应用卸载按 Bundle ID 精确识别用户 Library 下的缓存、日志、偏好设置、恢复状态和支持文件等；个人数据默认不选，同标识多份应用的关联数据会保留。列表、缓存和卸载统一使用安装目录边界；应用发现最多深入 8 层、读取 10,000 个目录条目，不跟随符号链接。无法完整扫描安装目录或读取某个应用标识时，只允许处理选中的应用本体，保留关联文件。执行时再次检查归属，防止审阅期间新增应用副本后继续清理共享数据。系统应用、Sweep 自身和仍在运行的应用不执行卸载；系统服务、驱动和共享容器需要厂商卸载器处理。应用索引保存在 `~/Library/Caches/Sweep/applications.json`，缓存只供展示，卸载前仍需读取真实文件并重新复核。

批量清理和卸载取消后会分别报告已处理和全部未处理项，未开始的条目也计入剩余数量。清理、卸载或清空废纸篓会使空间分析结果过期并清除目录缓存，重新扫描后恢复有效状态。

最近一次操作提供逐项执行结果，可按已完成、失败、未处理及提示筛选，搜索名称、完整路径与原因（⌘F），并复制包含全部结果的完整报告。普通结果列表明确提示筛选外已选项，无匹配时可清除搜索。项目产物在扫描及回收前检查深层源码活动、Git 已跟踪内容和嵌套仓库；过时扩展重读编辑器标记，每个回收候选重新查询属主状态。无法验证安全条件时保留内容。

AI 会话和模型需逐项明确选择，不进入“选择可重建产物”。Claude Code / Gemini CLI 仅允许处理已验证、无关联数据的独立旧会话，至少保留 90 天；Codex 会话目前只读，避免破坏索引关系。LM Studio 仅允许完整独立的 GGUF v2/v3 模型，分片、伴随配置及未知格式保留。Ollama manifests/layers 和 Playwright 浏览器环境只读盘点。格式、占用状态或归属无法确认时，由原工具管理。

Hugging Face 中，如果某个模型的全部缓存版本都已过期，没有本地 refs 或其他缓存仓库引用，可将整个模型缓存目录（含权重）作为一项移入废纸篓，详情会显示清理范围和权重大小。只要还有保留版本，就继续保留共享权重，仅处理符合条件的旧 snapshot；纯链接快照显示为 0 字节独立内容。新版共享存储、未知文件和无法确认的链接不会进入整目录清理，也不会单独拆删数据块。

Hugging Face 和 Ollama 的模型详情显示本地版本引用、数据块名称与引用大小。共享数据的大小已计入上级目录，不作为可回收容量；这些信息也不能判断模型是否仍被外部项目使用。

保护清单保存到偏好配置；扫描和回收时都保留受保护路径及包含它们的父级候选。应用卸载也保留已保护的关联文件。设置损坏或无法读取时暂停清理，可在设置页重新读取。空间分析是独立的只读计量，不会扩大清理权限。

废纸篓仅扫描当前用户 `~/.Trash`，不包含外接卷。顶层符号链接、跨卷与无法读取的条目保留并提示；搜索、部分扫描或取消后不允许“清理全部”。永久删除前重新验证文件快照，使用有边界的目录句柄逐项移除，目录仅在空时删除；新增、已变化和受保护内容保留。单个条目最多处理 100,000 个节点，达到上限交由 Finder；取消可保留部分未处理内容，删除操作无法撤销。显示的字节数为逻辑大小，不保证 APFS 立即释放相同空间。

若废纸篓报 `Operation not permitted` 或权限不足，点击页面“打开权限设置”，在 **系统设置 → 隐私与安全性 → 完全磁盘访问权限** 中添加并开启实际运行的 `Sweep.app`，完全退出并重新打开应用。使用 `go run` 或开发工具启动时还需检查启动终端/开发工具的权限。应用无法自行授予该系统隐私权限；普通文件权限或 ACL 问题仍需根据错误路径另行处理。

</details>

<details>
<summary><strong>性能验证</strong>：基准、剖析、空闲占用与状态采集口径</summary>

```sh
make benchmark                  # 扫描核心基准
make snapshots                  # 原生 headless UI 截图
python3 scripts/measure-idle.py  # 可见窗口：预热 30 秒、采样 60 秒并关闭
SWEEP_LIVE_METRICS=1 go test ./internal/system -run TestLiveReadOnlyStatus -v
```

扫描基准使用临时合成文件树，覆盖扁平/多目录过滤、进度回调、大量结果命中、陈旧文件、空间索引、重复文件内容校验和目录快照。创建与清理文件不计入 `ns/op`、`B/op` 或 `allocs/op`；每次扫描都核对结果数量和计数，另外报告 `ns/file`。这些是本机热缓存结果，不代表冷盘读取速度或所有真实目录的扫描耗时。

```sh
# 对比同一套基准的多次结果，避免将不同工作量的 ns/op 混在一起。
go test ./internal/scan -run '^$' -bench '^(BenchmarkScan|BenchmarkStamp)$' -benchmem -benchtime=200ms -count=5

# 仅剖析选中的扫描阶段，排除测试文件创建与清理；每次只选择一个子基准。
SWEEP_SCAN_BENCH_CPUPROFILE=/tmp/sweep-scan-cpu.pprof \
  go test ./internal/scan -run '^$' -bench '^BenchmarkScan$/^SnapshotNested10000$' -benchtime=40x
go tool pprof -top /tmp/sweep-scan-cpu.pprof
```

macOS 的批量元数据后端目前仅作为 `*_test.go` 中的验证原型，正式扫描仍走现有路径；原型复用现有 purego，不需要 cgo。直接枚举原型仅用于显式阈值、默认结果上限的大型文件扫描对照。另有保序原型，以 `ReadDir(128)` 为权威顺序，通过独立目录句柄批量预取；每个递归深度只保留一个 64 KiB 缓冲区和有界映射，兄弟目录复用，单次最多预取一批。缓存缺失、坏数据或批量调用失败时转用 `Lstat`，不重新枚举或重复计数；候选仍重新 `Lstat` 并生成正常复核指纹。保序原型已对照多个结果上限，并覆盖乱序、部分坏批次、取消与目录替换，但不具备完整的正式扫描进度和部分错误报告语义。

分配与时间收益需要区分“多数条目被过滤”和“全部命中”：保序成本会降低过滤收益，全部命中时可能比现有扫描更慢，因此尚未启用该后端。收益不能直接外推到空间分析、目录快照或回收复核；预取也不是变化中文件树的一致性快照。真实挂载点、firmlink 及其他文件系统的回退仍需验证，不能将模拟用例当作这些环境的验收。

```sh
CGO_ENABLED=0 go test ./internal/scan -run '^(TestBulkPrototype|TestOrderedBulkPrototype)' -count=1
# 单独运行基准，避免其他测试或构建争用资源影响结果。
CGO_ENABLED=0 go test ./internal/scan -run '^$' -bench '^BenchmarkBulkPrototype$' -benchmem -benchtime=300ms -count=5
```

运行 `measure-idle.py` 测量真实应用资源占用时，保持窗口可见并避免鼠标、键盘操作；日志和 JSON 指标写入 `build/metrics/`。无用户触发时不扫描文件；一次一个任务，目录分批读取，进度每 150ms 合并，结果默认上限 20,000 条，重复候选数同样有上限。阈值与测量结果需要结合硬件和文件树评估。

状态采集直接使用 Mach CPU 计数、`vm.loadavg` 和有超时、输出上限的 macOS 只读工具；不引入 gopsutil。purego 与 x/sys 原本已由 mygo 引入，没有增加第三方库种类。监控保留最近 30 个 CPU 样本；内存页面分类不可简单相加，可清除页属于回收口径；磁盘显示累计读写量的差分，不区分读写方向；网络分接口计量，避免将 VPN 和物理接口相加。电池来自 `ioreg`（Apple Silicon 按 CurrentCapacity/MaxCapacity 计算电量）；进程来自 `ps`，CPU 为近 1 分钟衰减平均，与整体使用率口径不同。温度和风扇数据尚未实现。

</details>

## 贡献

欢迎通过 Issue 反馈问题，或提交 Pull Request。提交前请运行 `make check` 和 `make test`；涉及界面的改动请附上 `make snapshots` 的截图，并注明 macOS 版本和芯片类型。新增清理规则时，请说明数据来源、能否重建，以及为什么可以安全移入废纸篓。

## 致谢

[mygo](https://github.com/egoist/mygo) 提供原生 UI；

[Mole](https://github.com/tw93/Mole) 提供了磁盘分析、深度清理、卸载与状态监控的功能参考。

**Sweep 独立实现，没有复制这些项目的源码。**

## License

[MIT](LICENSE)
