<p align="center"><img src="website/public/sweep-icon.png" alt="Sweep" width="96"></p>

<h1 align="center">Sweep</h1>

<p align="center"><strong>See clearly before you clean.</strong></p>

<p align="center"><a href="./README.zh.md">中文</a> · English</p>

<p align="center">
  <a href="https://github.com/amlun/sweep/releases/latest"><img src="https://img.shields.io/github/v/release/amlun/sweep?label=Release&color=188438" alt="Release"></a>
  <a href="https://github.com/amlun/sweep/actions/workflows/ci.yml"><img src="https://github.com/amlun/sweep/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
  <img src="https://img.shields.io/badge/macOS-Apple%20Silicon%20%7C%20Intel-1f2023?logo=apple" alt="macOS">
  <img src="https://img.shields.io/badge/Go-1.27.3%2B-00ADD8?logo=go&logoColor=white" alt="Go">
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-188438.svg" alt="MIT"></a>
</p>

<p align="center"><a href="https://awesomemygo.dev/apps/mac-sweep"><img src="https://awesomemygo.dev/badge.svg" alt="Listed on Awesome MyGo"></a></p>

Sweep is an open-source macOS cleanup and space-organization tool written in Go with a native [mygo](https://github.com/egoist/mygo) UI. It turns caches, logs, developer tools, and AI-tool data into a reviewable list: **scans are read-only, results stay unchecked by default, and nothing moves to Trash until you confirm.**

[Download](#download) · [Features](#what-it-can-do) · [Cleanup & permissions](#how-cleanup-works) · [Boundaries](#what-sweep-does-not-do) · [Development](#development)

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="website/public/images/en/overview-dark.webp">
  <img src="website/public/images/en/overview-light.webp" alt="Sweep overview">
</picture>

## Download

| Chip | Download |
| --- | --- |
| Apple silicon | [Sweep-darwin-arm64.dmg](https://github.com/amlun/sweep/releases/latest/download/Sweep-darwin-arm64.dmg) |
| Intel | [Sweep-darwin-amd64.dmg](https://github.com/amlun/sweep/releases/latest/download/Sweep-darwin-amd64.dmg) |

- **Language**: the app follows the system language if a translation is available; otherwise, it uses English. Chinese systems use the Chinese UI.
- **Website**: [sweep.amlun.com](https://sweep.amlun.com)
- **Auto-update**: release builds check an update manifest at launch (can be disabled in Settings). After confirmation, a signed archive is downloaded and verified, then applied on restart. Sweep does not keep a background updater. If the install location is not writable, download a new build manually.

## What it can do

| Area | What you get |
| --- | --- |
| **Daily cleanup** | Common app caches, logs, diagnostic reports, crash reports older than 30 days, sandbox caches, selected system container caches, and Xcode build caches. Regenerable Application Support caches such as Obsidian, Claude Desktop, and Steam are listed here too. Steam htmlcache keeps cookies, history, Local Storage, IndexedDB, and login state. Opera cache leaves are listed with the other browsers. Items modified within the last 7 days are listed and can be selected after confirmation; retention days are adjustable in Settings. |
| **Space organization** | Developer tool caches, plus regenerable caches or logs from VS Code, Cursor, CodeBuddy CN, VS Code Insiders, VSCodium, Trae, Trae CN, Windsurf, Kiro, Google Antigravity, Antigravity IDE, GitHub Desktop, Discord, Legcord, Vesktop, Slack, Teams, Obsidian, DingTalk, Claude Desktop, and Steam. VS Code, VS Code Insiders, VSCodium, Google Antigravity, Antigravity IDE, and GitHub Desktop check Cache, Code Cache, GPUCache, DawnGraphiteCache, and DawnWebGPUCache. Postman partitions check only Cache and Code Cache. Also checks selected Notion, Figma, Feishu, Lark, and WeChat cache locations. Feishu and Lark user caches are listed by child folder; `security` and the device key stay in place. Word, Excel, and PowerPoint container temporary files are listed; locks, clipboard files, and AutoRecovery stay.<br>Xcode products, Xcode documentation caches, Simulator caches, build artifacts in default and registered project folders, and leftovers matched by bundle ID when ownership is unclear. Simulator devices stay.<br>Old installers in Downloads and Desktop, including limited recursion into subfolders. ZIP files are listed only when contents are complete and confirmed as an app or installer. |
| **AI & Development** | Data from Codex, Claude Code, Gemini CLI, Cursor, Ollama, and similar tools, separated by purpose: sessions, models, runtimes, and rebuildable artifacts. Items are marked removable or view-only. Gemini CLI JSON and JSONL histories require individual review. Sweep checks both CLI and desktop activity for Codex logs, sessions, and shell snapshots. Verified Codex logs and Claude Code logs and file history can be cleaned after the retention window. Old Codex desktop resource copies named `.com.openai.codex.` plus 6 letters or digits in the macOS user temp folder can also be cleaned after that window. Stale Codex desktop runtime installer folders named `codex-runtime-install-` plus letters, digits, `.`, `_`, or `-` under `~/.cache/codex-runtimes` can also be cleaned after that window. The candidate folder and its parents `~/.cache` and `~/.cache/codex-runtimes` must not be symbolic links. Runtime symlinks inside a leftover folder are measured without being followed and do not by themselves keep the folder. Each leftover folder is limited to 50,000 nodes, and all such leftovers share a separate 200,000-node scan cap; folders over either limit are skipped. The installed runtime, backup folders, and `manual-install-*` stay untouched. Stale Claude Code versions under `~/.local/share/claude/versions` can also be cleaned after that window when `~/.local/bin/claude` is a symbolic link to a direct child of that folder. The active version and the newest non-active version stay in place. If the launcher is missing, broken, or points outside that folder, every version is kept. A leftover still open cannot be selected. If its open state or running state cannot be confirmed, it can be selected after confirmation. Items kept only by policy can be selected after a warning. Only this page lists verified `Cache` and `Code Cache` leaves under `~/Library/Caches/Codex`, including those under `Default`, `codex-browser-app`, and each direct child of `Default/Partitions`. Cookies, Local Storage, IndexedDB, sessions, and preferences stay in place. Daily cleanup and space organization still skip the whole Codex cache folder. They do not list `~/Library/Caches/com.openai.codex` as one item. They list `fsCachedData` and `Cache.db` together with its wal/shm files, and check whether those files are open. A Sparkle update that is still waiting to install, or staging while an update is in progress, stays in place. Leftover update files are listed only when Codex and the Sparkle updater are not running and the files are not open. If Sweep cannot tell a pending update from a leftover, that staging item stays. Uninstall can still associate that app cache by bundle ID. Custom storage locations are supported. |
| **Space analysis** | Directory list and treemap stay in sync so you can drill into where space went. Folders that already have details are left unchanged. Opening a folder with no saved details analyzes it. “Common large items” measures device backups, simulators, archives, container data, dependency caches, system logs, and old downloads for inspection only—no cleanup from that entry. |
| **Apps** | Browse apps and related files. Files attributed to the app by bundle ID go to the Trash with it. Shared, protected, and unattributed files are kept. |
| **Large / old / duplicate files** | Large-file thresholds at 50 / 100 / 500 MB; old files at 90 / 180 / 365 days; duplicates grouped by content. |
| **Trash** | Review what is in the Trash. Permanent deletion asks for confirmation again. |
| **Launch items** | LaunchAgents and LaunchDaemons. |
| **Status** | CPU, memory, disk, network, battery, and the busiest processes. Sampling runs only while the page is visible. |
| **Protection list & signed rules** | Protected paths and their children are always kept. Cleanup rules ship as declarative signed rule packages; only trusted signatures are accepted. |

## How cleanup works

1. **Scan** — reads file metadata only; does not run cleanup scripts.
2. **Review** — results stay unchecked by default. Daily cleanup and space cleanup group results as suggested, not yet, and not suggested. The top size is the suggested amount until something is selected, then it is the selected amount. Large files, old files, duplicates, Trash, app management, and startup items use the same row layout; duplicates stay grouped by the kept copy. Path, size, and reason stay visible. Right-click or Control-click a removable result and choose **Move to Trash** to review just that item. Other selections stay checked.
3. **Recheck** — before acting, Sweep rechecks file changes, owning processes, and the protection list.
4. **Move to Trash** — ordinary cleanup can be restored in Finder. Items Sweep cannot confirm are skipped.

Ordinary cleanup goes to the system Trash. Permanent delete is only for the Trash page and needs a second confirmation. Sweep asks for Full Disk Access so it can read protected locations; without it, some areas are skipped and noted in the UI.

Daily cleanup and Space organization list each Cursor compile cache as a single item. Sweep checks Cursor, Electron, and open files when scanning `~/Library/Caches/cursor-compile-cache` and `~/Library/Application Support/Cursor/molten/compile-cache` and again before moving them to Trash. All other data under `molten`, including account information and preferences, stays in place.

## Local logs

Sweep keeps a log of its own work on this Mac: startup, scans, cleanup, and errors. The files are in `~/Library/Logs/Sweep`. In Settings, under General, **Export feedback** saves those logs plus the app version, operating system, architecture, and language into a zip you choose. Sweep does not upload that file.

## What Sweep does not do

- Malware detection
- Browser-history cleaning
- Temperature or fan monitoring
- Background automatic scanning

## Development

~~~bash
git clone https://github.com/amlun/sweep.git
cd sweep
make release
open build/darwin-arm64/Sweep.app
~~~

See [AGENTS.md](./AGENTS.md) for repository structure and collaboration notes. The marketing site lives in [`website/`](website/) and is deployed separately.

### Tests

~~~bash
go test ./...
~~~

macOS-specific GUI behavior needs a Mac. On Linux/CI, package tests and non-GUI logic still run; the native window itself does not.

## Acknowledgements

Thanks to the [LINUX DO](https://linux.do) community.

## License

[MIT](./LICENSE)
