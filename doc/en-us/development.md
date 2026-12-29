# Development

AndroFuse builds natively on Windows (`x64` and `ARM64`), with Linux and Windows support for compiling the Android UID 2000 device helpers and the `arm64-v8a` Android Companion APK.

## Prerequisites

- **Go 1.27.5+** (`go.mod`, pure-Go desktop builds with `CGO_ENABLED=0`). MyGo (`github.com/egoist/mygo v1.0.0-beta.15`) is declared as a Go tool dependency and invoked via `go tool mygo`.
- **Rust 1.101.0** (`rust-toolchain.toml`, 2024 edition) with `rustfmt`, `clippy`, and `cargo-deny`. Keep CI, packaging and the advisory check on the same toolchain. The workspace `rust-version` specifies its minimum compiler.
- **Windows C/C++ & LLVM Toolchain**: Visual Studio Build Tools with MSVC targets `aarch64-pc-windows-msvc` and `x86_64-pc-windows-msvc`, plus the host-architecture LLVM `clang.exe` (`VC\Tools\Llvm\ARM64\bin` on ARM64 or `VC\Tools\Llvm\x64\bin` on x64) on `PATH` for compiling `ring` inside the embedded EasyTier crate. Install NSIS (`makensis`) when building Windows setup `.exe` installers locally.
- **Android Toolchain** (for `tools/builddex` and the Companion APK): JDK 17, Android SDK Platform 36, Build Tools `36.0.0` (AIDL and D8) plus `35.0.0` (for Gradle packaging), and NDK `29.0.14206865` (`aarch64-linux-android`).

## Common Commands

```bash
# Generate desktop, UI, tray, and Android adaptive PNG/ICO icons from resources/icon.svg
go run ./tools/icon

# Download and SHA-256 verify scrcpy v5.0.1 binary/source and build-time protoc 37.1 into .dev/cache/
go run ./tools/fetchdeps

# Check whether EasyTier has a newer stable release than the embedded pin (exit code 2 if newer)
go run ./tools/fetchdeps -check-upstream

# Compile server/dexhelper and server/appdisplay into build/androfuse-dex-helper.jar and build/androfuse-app-server.jar
go run ./tools/builddex

# Regenerate Go i18n accessors after editing locales/*.json
go tool mygo generate

# Build the Rust core library (debug or --release); ensure architecture-matched LLVM clang.exe is on PATH
cargo build --manifest-path core/Cargo.toml --workspace

# Build the Android ARM64 Rust core and Companion APK
bash scripts/build-android-core.sh arm64-v8a
go run ./tools/buildapk

# Package native Windows builds (GUI, headless engine, core DLL, device JARs, platform-tools, and Companion APK)
bash scripts/build.sh windows/amd64 windows/arm64

# Quick local desktop binary build into build/ for interactive testing
Copy-Item core/target/debug/androfuse_core.dll build/androfuse_core.dll
go build -tags mygo_nowebview -ldflags=-H=windowsgui -o build/androfuse.exe ./cmd/androfuse

# Run host self-check and connected ADB / Samsung DeX capability probes
go run ./cmd/androfuse-svc check --json
go run ./cmd/androfuse-svc probe --json

# Render all desktop and mobile views across en / zh-Hans / zh-Hant / ja and light / dark themes into PNG snapshots
$env:CGO_ENABLED="0"; $env:SCREENSHOT_DIR="$PWD\.dev\shots"; go test -run TestViewsRender ./internal/gui

# Run gated live integration tests (PowerShell examples; requires an emulator or authorized test phone)
$env:CGO_ENABLED="0"; $env:ANDROFUSE_LIVE_EMULATOR="1"; go test -v -run '^TestLiveEmulatorDaemon$' ./internal/dex
$env:CGO_ENABLED="0"; $env:ANDROFUSE_LIVE_COMPANION="emulator-5554"; go test -v -run TestLiveCompanionPairAndMeshJoin ./internal/gui
$env:CGO_ENABLED="0"; $env:ANDROFUSE_LIVE_DEVICE="1"; go test -count=1 -v -run '^TestLiveAppWindowScreenOffAndBoundedBack$' ./internal/dex
$env:CGO_ENABLED="0"; $env:ANDROFUSE_LIVE_DEVICE="1"; go test -v -run TestLiveDeXSurvivesTransportDrop ./internal/dex

# Full offline verification gate
gofmt -l cmd internal tools
go vet ./...
CGO_ENABLED=0 go test ./...
go tool mygo vet .
go tool mygo i18n check
go run ./tools/checkdocs
cargo fmt --manifest-path core/Cargo.toml --all --check
cargo clippy --manifest-path core/Cargo.toml --workspace --all-targets -- -D warnings
cargo test --manifest-path core/Cargo.toml --workspace
cargo deny --manifest-path core/Cargo.toml check licenses bans sources advisories
go run github.com/zricethezav/gitleaks/v8@v8.30.1 git --no-banner --redact -v .
```

> **Note on `go.work`**: If a parent directory contains a local `go.work` file for multi-repo development, set `GOWORK=off` when running standalone verification and `tools/*` commands.

## Android bridge template check

CI runs the PowerShell check against the MyGo-Network directory resolved by the module system. For an offline check, point `$networkRoot` at a local copy of the pinned module. The script itself reads only local files.

```powershell
$networkRoot = go list -m -f '{{.Dir}}' github.com/YuanZhe-99/MyGo-Network
./tools/check-androidbridge.ps1 -NetworkRoot $networkRoot
```

The script compares the signing fingerprints in the SDK Go and Kotlin sources, checks the package header, normalizes template line endings to LF and compares the UTF-8 bytes of `MyGoBridgeClient.kt`, `MyGoCertAllowlist.kt`, `MyGoIdentityProvider.kt` and `MyGoNetworkSnapshot.kt` in `internal/androidbridge/android`. For an intentional SDK update, append `-Write` to the script invocation, review the four files and rerun without `-Write`. Maintain `BridgePackages.kt` and `Power.kt` separately. This check covers template drift only. APK compilation and device checks remain separate.

## Independent app display snapshots

`go run ./tools/displayprobe` captures a single read-only JSON diagnostic snapshot from a connected ADB target without performing any control mutations or writing raw system dumps to disk:

- Select a specific transport when multiple routes are online via `ANDROID_SERIAL` or `-t <transport-id>` (from `adb devices -l`), and override the `adb` binary path with `-adb <path>` if needed.
- Typical checkpoints during display-group debugging are before launch, after the first decoded frame, after input or `TYPE_RESIZE_DISPLAY`, and after session close (`go test ./tools/displayprobe` runs offline parser unit tests).
- The output reports collection timestamps, logical display and `DisplayGroup` assignments, `PowerGroup` wakefulness, physical panel `state` and `committedState`, window/input focus, `VirtualDeviceManager` device membership, and active screen/CPU wake locks. Because Android service dumps run sequentially, state transitions in flight can span a snapshot boundary, and SurfaceFlinger power modes / adapter flag masks are reported as unindexed lists rather than positionally mapped to logical display IDs. Keep raw device captures outside the repository.

## Release Signing

- **Android Companion APK**: Signed on tagged releases (`release.yml`) with a fixed RSA-4096 PKCS12 release keystore (`alias: androfuse`, certificate SHA-256 `07:10:13:27:F1:D5:B8:7C:63:95:13:DD:02:4C:63:66:BE:66:C2:A0:4B:0C:5A:63:55:EF:1B:09:DE:14:1B:5C`) supplied via GitHub Secrets (`ANDROFUSE_ANDROID_KEYSTORE`, `ANDROFUSE_ANDROID_KEYSTORE_PASSWORD`, `ANDROFUSE_ANDROID_KEY_ALIAS`, `ANDROFUSE_ANDROID_KEY_PASSWORD`). Never regenerate this keystore—Android rejects in-place APK upgrades signed with a different certificate. Local builds (`go run ./tools/buildapk`) use the standard Android debug signature; uninstall a debug APK before installing an official release APK.
- **Windows packages & helper bundles**: Signed with two separate Ed25519 keys stored in GitHub Secrets:
  - `MYGO_UPDATER_PRIVATE_KEY` signs MyGo update packages against `updates.publicKey` in `mygo.json`.
  - `ANDROFUSE_SIGNING_KEY` signs the `bin/` helper bundle manifest (`bundle.json` + `bundle.sig` via `tools/sign`).
- **Required packaged payloads**: `scripts/build.sh` bundles the same-version Companion APK under `companion/` (when present), minimal official Google `platform-tools` under `platform-tools/`, the SHA-256-pinned `scrcpy-server-v5.0.1` next to `androfuse.exe`, and both `androfuse-dex-helper.jar` and `androfuse-app-server.jar` (plus `licenses/scrcpy-LICENSE.txt`) under `bin/`, failing fast if any required device server artifact or digest check is missing.

## CI and release verification

Dependabot checks GitHub Actions and Go modules weekly. It also checks Cargo dependencies in `core`. Check the embedded EasyTier release separately with `go run ./tools/fetchdeps -check-upstream`. For MyGo updates, preview the migration with `go tool mygo migrate-ui .` and test the affected UI behavior before merging.

`CI` runs on pull requests, pushes to `main` and manual dispatch. The `Result` job checks the expected jobs against the change classification. Ordinary documentation edits can omit platform jobs. An unknown base, a change to the version history or a manual check runs the full matrix. `GOWORK=off` isolates the module. CI runs `python3 -B -m unittest discover -s .github/scripts` and validates the workflow syntax with a checksum-pinned actionlint binary.

Run `Release` manually for a preview without production signing keys or publication. Pull requests that change delivery scripts also get a preview. Only a pushed annotated `vX.Y.Z` tag can publish. Push the commit first, let the full `main` CI pass, then push the tag. Preflight checks the exact commit, the version and both histories. Publication verifies the remote draft and the published files. A conflicting draft or a public release is never overwritten. The `release-preview` artifact contains the bilingual page.

`.github/distribution.json` lists the platform targets and the mapping from build outputs to manual downloads. Only the public names of standalone installers, disk images and portable ZIPs change during staging. Older releases keep their original names. The application continues to read the existing `update-<os>-<arch>.json` feed. Every signed update must have a matching target, URL, byte count and signature. The release publishes the platform download table, signing status, checksums and links to the tagged sources.

The uploaded companion APK and the copy in each portable Windows package must have the same digest. CI artifacts use debug signing. Only the version-tag workflow receives the production Android keystore.
