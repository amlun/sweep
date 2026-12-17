# Releasing Sweep

[中文](RELEASING.md)

The repository has three GitHub Actions workflows:

| Workflow | Trigger | Purpose |
| --- | --- | --- |
| [ci.yml](workflows/ci.yml) | Pushes to main, pull requests, or manual runs; skipped for website-only or documentation-only changes | Runs make check, make test, and make build on ARM and Intel runners. Compiles executables only, without application packaging, ZIP generation, or installer uploads. |
| [website.yml](workflows/website.yml) | Changes under website/ | Runs npm ci, npm run lint, and npm run build, then uploads dist/. Vercel handles production deployment. |
| [release.yml](workflows/release.yml) | Pushes of v* tags | After checks and tests pass, builds, signs, and notarizes Apple silicon and Intel packages, then creates a GitHub Release. |

## Publish a version

    git tag v0.2.0
    git push origin v0.2.0

Tags must follow vX.Y.Z. The workflow writes the version into mygo.json only for that build, without writing back to the repository. To keep the repository version in sync, update version in mygo.json before tagging. A tag push uses the workflow from the commit referenced by that tag; rerunning a failed job still uses that commit's release.yml. To use a newer release workflow for an existing tag, move the tag to a commit containing the new workflow and push it again.

The Release contains:

| File | Purpose |
| --- | --- |
| Sweep-darwin-arm64.dmg / Sweep-darwin-amd64.dmg | Fixed filenames used by the latest-download links in the README and website |
| Sweep-darwin-&lt;arch&gt;-v&lt;version&gt;.dmg | Versioned disk images |
| update-darwin-arm64.json / update-darwin-amd64.json | Update manifests for both architectures; production builds read these filenames from releases/latest/download/ |
| sweep-&lt;version&gt;-darwin-&lt;arch&gt;.tar.gz | Signed update archive referenced by the manifest's url; this is what the application downloads |
| SHA256SUMS | Checksums for the DMGs, manifests, and signed archives above |

Each production release uploads nine files, excluding GitHub's automatic source archives. Four DMGs serve as installers. Each update manifest must be uploaded together with its signed archive: Updater.Check reads https://github.com/amlun/sweep/releases/latest/download/update-darwin-<arch>.json; Install downloads the manifest's sweep-<version>-darwin-<arch>.tar.gz and verifies its Ed25519 signature. Before staging files for publication, scripts/release verify checks the version, URL, size, and signature. Stapled ZIP files are not uploaded. The workflow uploads to a draft first and publishes only after the DMGs, manifests, and archives for both architectures are present, so clients never see an update missing an architecture. Failed jobs can reuse the existing draft. Published versions cannot be overwritten; use a new tag.

## One-time setup: Apple credentials

These Secret names are shared with CallWise. Add the following Repository secrets under GitHub **Settings → Secrets and variables → Actions**:

| Secret | Value |
| --- | --- |
| APPLE_CERTIFICATE_P12_BASE64 | Exported Developer ID Application certificate and private key as a .p12, encoded as single-line Base64 |
| APPLE_CERTIFICATE_PASSWORD | Password used when exporting the .p12 |
| APPLE_TEAM_ID | Apple Developer Team ID |
| APPLE_API_KEY_ID | App Store Connect API Key ID |
| APPLE_API_ISSUER_ID | App Store Connect Issuer ID |
| APPLE_API_KEY_P8_BASE64 | API Key .p8 file, encoded as single-line Base64 |

Use the GitHub CLI with standard input to keep certificate contents out of the terminal:

    base64 < "$P12_FILE" | tr -d '\n' | gh secret set APPLE_CERTIFICATE_P12_BASE64 --repo amlun/sweep
    base64 < "$P8_FILE"  | tr -d '\n' | gh secret set APPLE_API_KEY_P8_BASE64     --repo amlun/sweep

Do not commit certificates, private keys, decoded files, or logs containing them.

## One-time setup: application update keys

In-app updates require a long-lived Ed25519 key pair kept separately from Apple certificates and cleanup-rule keys. Reuse existing keys. For first-time setup, a maintainer generates them outside the repository:

    go tool mygo keygen -o "$HOME/Library/Application Support/Sweep-release-keys"

| GitHub configuration | Value |
| --- | --- |
| Secret MYGO_UPDATER_PRIVATE_KEY | Contents of mygo-update.key; already Base64, so do not encode again |
| Secret MYGO_UPDATER_PUBLIC_KEY | Contents of the matching mygo-update.pub; already Base64 |

Keep an offline backup of the private key. Future versions must use the same key pair, or existing clients will reject updates. The workflow validates key lengths, private-key consistency, and the public/private pairing. Missing or invalid keys stop the release without printing private-key contents.

The release job temporarily writes the public key, the current repository's update URL, and the tag version into mygo.json. The private key reaches mygo only through an environment variable. The source mygo.json has no update channel; make release and development builds do not check the production feed. Releases currently use full update archives; delta updates are disabled.

Production builds check for updates once at launch. Users can disable this in Settings or check manually. Checks time out after 20 seconds. After download confirmation, installation preparation allows up to 10 minutes and can be stopped. mygo verifies the download signature and stages the update. Users can click “Restart Sweep”; a normal exit also replaces the application with the new version. Updates never install or restart automatically during scanning or cleanup. A read-only installation location requires manual download and installation.

Older builds installed before updater integration have no update entry point. Install an updater-enabled production build manually once.

## Optional: signed rule update channel

Without configuration, release builds use only built-in rules and do not check for rule updates online. To enable the channel, add the following **Variables** on the same GitHub settings page. These values are public and do not belong in Secrets:

| Variable | Value |
| --- | --- |
| SWEEP_RULES_KEY_ID | Identifier for the rule-signing public key, such as release-1 |
| SWEEP_RULES_PUBLIC_KEY | Hex-encoded Ed25519 public key |
| SWEEP_RULES_UPDATE_URL | Optional HTTPS URL for a signed rule package |

When all three are empty, only built-in rules are used. Setting the public key and identifier while leaving the URL empty enables manual import of signed files. An online URL requires both other values. Missing required fields, malformed public keys, non-HTTPS URLs, or unescaped spaces cause a build error instead of silently disabling updates.

The workflow injects these values into internal/rules through MYGO_LDFLAGS, equivalent to a local make build RULE_LDFLAGS=.... Maintainers sign rule packages using their separately stored Ed25519 private key; see go run ./scripts/rules -h for arguments. Rule updates still require users to check, review, and install them manually; application update checks do not install rules automatically.

## What the release workflow does

1. Validates the six Apple Secrets, tag format, application update keys, and optional rule channel on Ubuntu.
2. Runs make check and make test on macos-15 (ARM) and macos-15-intel.
3. Imports the certificate into a temporary keychain, verifies that the signing identity's Team ID matches APPLE_TEAM_ID, and stores the API Key as the notarytool keychain profile sweep-notary.
4. Keeps credentials private and restores umask 022 before building. Each runner executes go tool mygo build -platform darwin/<arch> -sign "<Developer ID>" for its architecture. mygo enables Hardened Runtime, notarizes and staples the .app, then generates, notarizes, and staples the DMG, and generates the signed update archive and manifest.
5. Runs codesign --verify --deep --strict, stapler validate (for both app and DMG), and spctl --assess for each architecture. Checks executable architecture and application permissions, then uses scripts/release verify in the build directory to validate the update archive's signature, size, version, and download URL.
6. Stages the fixed-name DMG, versioned DMG, update-darwin-<arch>.json, and its sweep-<version>-darwin-<arch>.tar.gz. After combining both architectures, verifies that no ZIP or unexpected file is present, generates SHA256SUMS covering all staged files, uploads to a draft Release, and publishes only when both architectures are complete.

Any build or validation failure prevents publication. An upload failure may leave a draft; rerun the release job. The signing step removes the temporary keychain, certificate, and API Key files when finished. Automated checks and local regression tests do not replace a real upgrade test from an older version.

To check mygo packaging compatibility for both architectures locally using a synthetic application and disposable test keys:

    SWEEP_PACKAGE_TEST=1 go test ./scripts/release -run '^TestMygoReleasePackaging$' -count=1 -v -timeout=5m

This test runs only on macOS. It creates DMGs, ZIPs, and signed update packages in a temporary directory and temporarily mounts disk images. It does not run the real Sweep application, use production certificates, or access personal files. GitHub Releases upload four DMGs, two update manifests, two signed archives, and SHA256SUMS, without ZIPs. This test does not replace production signing, notarization, or upgrade testing on a real machine.

## Reproduce locally

If the local keychain contains a Developer ID certificate and notarization credentials saved using xcrun notarytool store-credentials <profile>, temporarily add this to mygo.json:

    "macos": {
      "signingIdentity": "Developer ID Application: Example (TEAMID)",
      "notarize": { "keychainProfile": "<profile>" }
    }

Then run CGO_ENABLED=0 go tool mygo build -platform darwin/arm64. Do not commit this configuration change or real credentials.
