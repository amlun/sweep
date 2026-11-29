# 发布 Sweep

仓库里有三个 GitHub Actions 工作流：

| 工作流 | 触发条件 | 做什么 |
| --- | --- | --- |
| [`ci.yml`](workflows/ci.yml) | 推送到 `dev` / `main`、Pull Request、手动触发；只改官网或文档时跳过 | `make check`、`make test`，再用 `make release` 打一个临时签名的 arm64 包，作为 Artifact 保留 14 天 |
| [`website.yml`](workflows/website.yml) | `website/` 有改动时 | `npm ci`、`npm run lint`、`npm run build`，上传 `dist/`。线上部署由 Vercel 完成 |
| [`release.yml`](workflows/release.yml) | 推送 `v*` 标签 | 检查和测试通过后，为 Apple 芯片和 Intel 构建、签名、公证，然后创建 GitHub Release |

## 发一个版本

```sh
git tag v0.2.0
git push origin v0.2.0
```

标签必须是 `vX.Y.Z`。工作流只在本次构建里把这个版本号写进 `mygo.json`，不会回写仓库；如果想让仓库里的版本号保持一致，可以在打标签前手动改好 `mygo.json` 的 `version`。

Release 中会包含：

| 文件 | 用途 |
| --- | --- |
| `Sweep-darwin-arm64.dmg` / `Sweep-darwin-amd64.dmg` | 固定文件名，README 和官网的“最新版”下载链接指向它们 |
| `Sweep-darwin-<arch>-v<version>.dmg` | 带版本号的磁盘映像 |
| `Sweep-darwin-<arch>-v<version>.zip` | 已 staple 的 `Sweep.app` 压缩包 |
| `SHA256SUMS` | 以上所有文件的校验值 |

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

## 可选：签名规则更新通道

不配置时，发布包只使用内置规则，也不会联网检查规则更新。需要开启时，在同一页面的 **Variables** 中添加（都是公开信息，不放在 Secrets 里）：

| Variable | 内容 |
| --- | --- |
| `SWEEP_RULES_KEY_ID` | 规则签名公钥的标识，例如 `release-1` |
| `SWEEP_RULES_PUBLIC_KEY` | Ed25519 公钥的十六进制形式 |
| `SWEEP_RULES_UPDATE_URL` | 可选，签名规则包的 HTTPS 地址 |

工作流会把它们通过 `MYGO_LDFLAGS` 注入 `internal/rules`，效果与本地 `make build RULE_LDFLAGS=...` 相同。规则包用维护者自己保管的 Ed25519 私钥签名，参数见 `go run ./scripts/rules -h`。

## 发布流程做了什么

1. 先在 Ubuntu 上检查 6 个 Secret 是否存在、标签格式是否正确，不输出任何值。
2. 在 `macos-15` 上运行 `make check` 和 `make test`。
3. 把证书导入临时钥匙串，确认签名身份的 Team ID 与 `APPLE_TEAM_ID` 一致，并把 API Key 存成 `notarytool` 钥匙串配置 `sweep-notary`。
4. 运行 `go tool mygo build -platform darwin/arm64,darwin/amd64 -sign "<Developer ID>"`。mygo 会启用 Hardened Runtime 签名，先公证并 staple `.app`，再生成 DMG 并公证、staple。
5. 对每个架构运行 `codesign --verify --deep --strict`、`stapler validate`（app 和 DMG）、`spctl --assess`，并核对可执行文件的架构。
6. 上传产物；最后一个 job 生成 `SHA256SUMS`，用 `gh release create --generate-notes` 发布。

任何一步失败，Release 都不会创建。job 结束时会删除临时钥匙串、证书和 API Key 文件。

## 本地复现

本机钥匙串里有 Developer ID 证书、并已用 `xcrun notarytool store-credentials <profile>` 保存公证凭据时，可以在 `mygo.json` 里临时加上：

```json
"macos": {
  "signingIdentity": "Developer ID Application: Example (TEAMID)",
  "notarize": { "keychainProfile": "<profile>" }
}
```

然后运行 `CGO_ENABLED=0 go tool mygo build -platform darwin/arm64`。不要把这段改动和真实凭据提交到仓库。
