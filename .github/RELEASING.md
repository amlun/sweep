# 发布 Sweep

[English](RELEASING.en.md)

仓库里有三个 GitHub Actions 工作流：

| 工作流 | 触发条件 | 做什么 |
| --- | --- | --- |
| [`ci.yml`](workflows/ci.yml) | 推送到 `main`、Pull Request、手动触发；只改官网或文档时跳过 | 在 ARM 和 Intel runner 分别运行 `make check`、`make test` 和 `make build`。只编译可执行文件，不打包应用、不生成 ZIP、不上传安装产物 |
| [`website.yml`](workflows/website.yml) | `website/` 有改动时 | `npm ci`、`npm run lint`、`npm run build`，上传 `dist/`。线上部署由 Vercel 完成 |
| [`release.yml`](workflows/release.yml) | 推送 `v*` 标签 | 检查和测试通过后，为 Apple 芯片和 Intel 构建、签名、公证，然后创建 GitHub Release |

## 发一个版本

```sh
git tag v0.2.0
git push origin v0.2.0
```

标签必须是 `vX.Y.Z`。工作流只在本次构建里把这个版本号写进 `mygo.json`，不会回写仓库；如果想让仓库里的版本号保持一致，可以在打标签前手动改好 `mygo.json` 的 `version`。标签推送使用该标签指向的提交里的工作流；重跑失败任务仍执行当时那次提交的 `release.yml`。要让已有标签改用新的发布范围，把标签移到包含新工作流的提交上再推送。

Release 中会上传：

| 文件 | 用途 |
| --- | --- |
| `Sweep-darwin-arm64.dmg` / `Sweep-darwin-amd64.dmg` | 固定文件名，README 和官网的“最新版”下载链接指向它们 |
| `Sweep-darwin-<arch>-v<version>.dmg` | 带版本号的磁盘映像 |
| `update-darwin-arm64.json` / `update-darwin-amd64.json` | 两个架构各自的更新清单。正式版从 `releases/latest/download/` 读取同名文件 |
| `sweep-<version>-darwin-<arch>.tar.gz` | 清单 `url` 指向的签名更新归档。应用内下载的是它，不是 ZIP |
| `SHA256SUMS` | 上述 DMG、清单和签名归档的校验值 |

每次正式发布共上传 9 个文件（不含 GitHub 自带的源码归档）。安装包是四个 DMG。更新清单和它指向的签名归档必须一起上传：`Updater.Check` 读取 `https://github.com/amlun/sweep/releases/latest/download/update-darwin-<arch>.json`，`Install` 再下载清单里的 `sweep-<version>-darwin-<arch>.tar.gz` 并核对 Ed25519 签名。`scripts/release verify` 在放入待发布目录前核对版本、地址、大小和签名。stapled ZIP 不上传。工作流先上传到草稿，两个架构的 DMG、清单和归档都到齐后再公开，避免客户端读到缺少任一架构的更新。失败后可重跑现有草稿；已经公开的版本不能覆盖，应使用新标签。

## 一次性准备：Apple 凭据

和 CallWise 使用同一套 Secret 名称。在 GitHub 仓库 **Settings → Secrets and variables → Actions** 添加以下 Repository secrets：

| Secret | 内容 |
| --- | --- |
| `APPLE_CERTIFICATE_P12_BASE64` | Developer ID Application 证书（含私钥）导出的 `.p12`，单行 Base64 |
| `APPLE_CERTIFICATE_PASSWORD` | 导出 `.p12` 时设置的密码 |
| `APPLE_TEAM_ID` | Apple Developer Team ID |
| `APPLE_API_KEY_ID` | App Store Connect API Key ID |
| `APPLE_API_ISSUER_ID` | App Store Connect Issuer ID |
| `APPLE_API_KEY_P8_BASE64` | API Key 的 `.p8` 文件，单行 Base64 |

用 GitHub CLI 从标准输入写入，避免证书内容出现在终端里：

```sh
base64 < "$P12_FILE" | tr -d '\n' | gh secret set APPLE_CERTIFICATE_P12_BASE64 --repo amlun/sweep
base64 < "$P8_FILE"  | tr -d '\n' | gh secret set APPLE_API_KEY_P8_BASE64     --repo amlun/sweep
```

不要提交证书、私钥、解码后的文件或含有这些内容的日志。

## 一次性准备：应用更新密钥

应用内更新还需要一组长期使用的 Ed25519 密钥，与 Apple 证书、清理规则密钥分开保管。已有密钥时复用；首次创建由维护者执行，输出放在仓库外：

```sh
go tool mygo keygen -o "$HOME/Library/Application Support/Sweep-release-keys"
```

| GitHub 配置 | 内容 |
| --- | --- |
| Secret `MYGO_UPDATER_PRIVATE_KEY` | `mygo-update.key` 文件内容，本身已经是 Base64，不要再次编码 |
| Secret `MYGO_UPDATER_PUBLIC_KEY` | 同一组 `mygo-update.pub` 文件内容，本身已经是 Base64 |

私钥另做离线备份。后续版本必须继续使用这组密钥，否则旧客户端会拒绝更新。工作流会检查密钥长度、私钥一致性和公私钥配对，缺少或错误时直接停止发布，不输出私钥内容。

发布任务临时向 `mygo.json` 写入公钥、当前仓库的更新地址和标签版本，私钥只经环境变量传入 mygo。源码中的 `mygo.json` 保持无更新通道，`make release` 和开发版不连接线上检查。当前发布使用完整更新包，未启用增量包。

正式版在启动时检查一次新版本，设置中可关闭，也可手动检查。检查有 20 秒超时；确认下载后最多等待 10 分钟，可停止。下载经 mygo 校验签名后暂存，用户可点击“重启 Sweep”，正常退出后也会替换为新版；不会在扫描或清理时自动安装、自动重启。安装位置不可写时需手动下载安装。

首次接入之前安装的旧版没有更新入口，需要手动安装一次带更新能力的正式版。

## 可选：签名规则更新通道

不配置时，发布包只使用内置规则，也不会联网检查规则更新。需要开启时，在同一页面的 **Variables** 中添加（都是公开信息，不放在 Secrets 里）：

| Variable | 内容 |
| --- | --- |
| `SWEEP_RULES_KEY_ID` | 规则签名公钥的标识，例如 `release-1` |
| `SWEEP_RULES_PUBLIC_KEY` | Ed25519 公钥的十六进制形式 |
| `SWEEP_RULES_UPDATE_URL` | 可选，签名规则包的 HTTPS 地址 |

三个值全空时只使用内置规则。只配置公钥和标识、留空 URL 时，可手动导入签名文件；配置在线 URL 必须同时配置前两项。缺项、公钥格式不正确、非 HTTPS 地址或未转义的空格会在构建前报错，不会悄悄关闭更新。

工作流会把它们通过 `MYGO_LDFLAGS` 注入 `internal/rules`，效果与本地 `make build RULE_LDFLAGS=...` 相同。规则包用维护者自己保管的 Ed25519 私钥签名，参数见 `go run ./scripts/rules -h`。规则仍需用户手动检查、审阅和安装，不随应用检查自动安装。

## 发布流程做了什么

1. 先在 Ubuntu 上检查 6 个 Apple Secret、标签格式、应用更新密钥及可选规则通道。
2. 在 `macos-15`（ARM）和 `macos-15-intel` 上分别运行 `make check` 和 `make test`。
3. 把证书导入临时钥匙串，确认签名身份的 Team ID 与 `APPLE_TEAM_ID` 一致，并把 API Key 存成 `notarytool` 钥匙串配置 `sweep-notary`。
4. 凭据保持私有权限，构建前恢复 `umask 022`。每个 runner 运行对应架构的 `go tool mygo build -platform darwin/<arch> -sign "<Developer ID>"`。mygo 会启用 Hardened Runtime，先公证并 staple `.app`，再生成 DMG 并公证、staple，同时生成签名更新归档和清单。
5. 对每个架构运行 `codesign --verify --deep --strict`、`stapler validate`（app 和 DMG）、`spctl --assess`，核对可执行文件架构及应用权限，再由 `scripts/release verify` 在构建目录检查更新归档的签名、大小、版本和下载 URL。
6. 把固定文件名 DMG、带版本号 DMG、`update-darwin-<arch>.json` 和清单指向的 `sweep-<version>-darwin-<arch>.tar.gz` 放进待发布目录。合并两个架构后，确认没有 ZIP 或其他名单外文件，再生成覆盖这些文件的 `SHA256SUMS`。上传至草稿 Release，两个架构都到齐后再公开。

任何构建或校验失败都不会公开 Release；上传失败可能留下草稿，可直接重跑发布 job。签名步骤结束时删除临时钥匙串、证书和 API Key 文件。自动检查和本地回归不能替代一次真实的旧版到新版升级验收。

本地可先用合成应用和一次性测试密钥检查 mygo 的双架构打包兼容性：

```sh
SWEEP_PACKAGE_TEST=1 go test ./scripts/release -run '^TestMygoReleasePackaging$' -count=1 -v -timeout=5m
```

测试仅在 macOS 上运行，会在临时目录生成 DMG、ZIP 和签名更新包，期间临时挂载磁盘映像，不运行真实 Sweep、不使用正式证书，也不访问个人文件。GitHub Release 上传四个 DMG、两份更新清单、两份签名归档和 `SHA256SUMS`，不上传 ZIP。此项不能替代正式签名、公证和实机升级测试。

## 本地复现

本机钥匙串里有 Developer ID 证书、并已用 `xcrun notarytool store-credentials <profile>` 保存公证凭据时，可以在 `mygo.json` 里临时加上：

```json
"macos": {
  "signingIdentity": "Developer ID Application: Example (TEAMID)",
  "notarize": { "keychainProfile": "<profile>" }
}
```

然后运行 `CGO_ENABLED=0 go tool mygo build -platform darwin/arm64`。不要把这段改动和真实凭据提交到仓库。
