# Development

AndroFuse builds natively on Windows (`x64` and `ARM64`), with Linux and Windows support for compiling the Android UID 2000 device helpers and the `arm64-v8a` Android Companion APK.

## Prerequisites

- **Go 1.27.5+** (`go.mod`, pure-Go desktop builds with `CGO_ENABLED=0`). MyGo (`github.com/egoist/mygo v1.0.0-beta.18`) is declared as a Go tool dependency and invoked via `go tool mygo`.
- **Rust 1.101.0** (`rust-toolchain.toml`, 2024 edition) with `rustfmt`, `clippy`, and `cargo-deny`. Keep CI, release packaging, and advisory audits on the same pinned toolchain; `core/Cargo.toml` sets `rust-version = "1.99"` as the workspace compiler floor.
- **Windows C/C++ & LLVM Toolchain**: Visual Studio Build Tools with MSVC targets `aarch64-pc-windows-msvc` and `x86_64-pc-windows-msvc`, plus the host-architecture LLVM `clang.exe` (`VC\Tools\Llvm\ARM64\bin` on ARM64 or `VC\Tools\Llvm\x64\bin` on x64) on `PATH` for compiling `ring` inside the embedded EasyTier crate. Install NSIS (`makensis`) when building Windows setup `.exe` installers locally.
- **Android Toolchain** (for `tools/builddex` and the Companion APK): JDK 17, Android SDK Platform 36, Build Tools `36.0.0` (AIDL and D8) plus `35.0.0` (for Gradle packaging), and NDK `29.0.14206865` (`aarch64-linux-android`).

## Common Commands

For fast local iteration, keep Go and Cargo build caches warm, start with the targeted package under edit (for example `go test -p 1 ./internal/lease`), and reserve `-count=1` or full multi-architecture Rust builds for deliberate fresh checks and CI. If a parent directory contains a local `go.work` file for multi-repository development, set `GOWORK=off` when running standalone verification and `tools/*` commands.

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
python3 -B -m unittest discover -s .github/scripts -p 'test_*.py'
cargo fmt --manifest-path core/Cargo.toml --all --check
cargo clippy --manifest-path core/Cargo.toml --workspace --all-targets -- -D warnings
cargo test --manifest-path core/Cargo.toml --workspace
cargo deny --manifest-path core/Cargo.toml check licenses bans sources advisories
go run github.com/zricethezav/gitleaks/v8@v8.30.1 git --no-banner --redact -v .
```

## Android bridge template check

CI verifies the four shared Android bridge Kotlin templates against the `MyGo-Network` directory resolved by `go list -m`. The PowerShell verifier reads local files only:

```powershell
$networkRoot = go list -m -f '{{.Dir}}' github.com/YuanZhe-99/MyGo-Network
./tools/check-androidbridge.ps1 -NetworkRoot $networkRoot
```

`tools/check-androidbridge.ps1` compares the signing certificate fingerprints across the SDK's Go and Kotlin sources, checks the `package` header, normalizes template line endings to LF, and compares the UTF-8 contents of `MyGoBridgeClient.kt`, `MyGoCertAllowlist.kt`, `MyGoIdentityProvider.kt`, and `MyGoNetworkSnapshot.kt` inside `internal/androidbridge/android`. After upgrading `MyGo-Network`, pass `-Write` once to refresh the four files, review the diff, and rerun without `-Write` (`BridgePackages.kt`, `Power.kt`, and `StandbyRecovery.kt` are repository-owned and maintained separately).

## Independent app display snapshots

`go run ./tools/displayprobe` captures a single read-only JSON diagnostic snapshot from a connected ADB target without performing any control mutations or writing raw system dumps to disk:

- Select a specific transport when multiple routes are online via `ANDROID_SERIAL` or `-t <transport-id>` (from `adb devices -l`), and override the `adb` binary path with `-adb <path>` if needed.
- Typical checkpoints during display-group debugging are before launch, after the first decoded frame, after input or `TYPE_RESIZE_DISPLAY`, and after session close (`go test ./tools/displayprobe` runs offline parser unit tests).
- The output reports collection timestamps, logical display and `DisplayGroup` assignments, `PowerGroup` wakefulness, physical panel `state` and `committedState`, window/input focus, `VirtualDeviceManager` device membership, and active screen/CPU wake locks. Because Android service dumps run sequentially, state transitions in flight can span a snapshot boundary, and SurfaceFlinger power modes / adapter flag masks are reported as unindexed lists rather than positionally mapped to logical display IDs. Keep raw device captures outside the repository.

## Release Signing

- **Android Companion APK**: Tagged release builds (`release.yml`) sign `AndroFuse-<version>-android-arm64.apk` with a fixed RSA-4096 PKCS12 release keystore (`alias: androfuse`, certificate SHA-256 `07:10:13:27:F1:D5:B8:7C:63:95:13:DD:02:4C:63:66:BE:66:C2:A0:4B:0C:5A:63:55:EF:1B:09:DE:14:1B:5C`) injected via GitHub Secrets (`ANDROFUSE_ANDROID_KEYSTORE`, `ANDROFUSE_ANDROID_KEYSTORE_PASSWORD`, `ANDROFUSE_ANDROID_KEY_ALIAS`, `ANDROFUSE_ANDROID_KEY_PASSWORD`) and reject the build if `apksigner verify --print-certs` reports `CN=Android Debug`. Never regenerate this keystore—Android refuses in-place upgrades signed with a different certificate. CI checks, release previews, and local `go run ./tools/buildapk` builds use the standard Android debug signature; uninstall a debug APK before installing an official release APK.
- **Windows packages & helper bundles**: Signed with two separate Ed25519 keys stored in GitHub Secrets:
  - `MYGO_UPDATER_PRIVATE_KEY` signs MyGo update feeds and archives against `updates.publicKey` in `mygo.json`.
  - `ANDROFUSE_SIGNING_KEY` signs the `bin/` helper bundle manifest (`bundle.json` + `bundle.sig` via `tools/sign`).
- **Required packaged payloads**: `scripts/build.sh` bundles the same-version Companion APK under `companion/` (when present), minimal official Google `platform-tools` under `platform-tools/`, the SHA-256-pinned `scrcpy-server-v5.0.1` next to `androfuse.exe`, and both `androfuse-dex-helper.jar` and `androfuse-app-server.jar` (plus `licenses/scrcpy-LICENSE.txt`) under `bin/`, failing fast if any required device server artifact or digest check is missing.

## CI and release verification

### Dependency & template maintenance

Dependabot checks GitHub Actions, root Go modules, and `core` Cargo dependencies weekly. Check the pinned embedded EasyTier release separately with `go run ./tools/fetchdeps -check-upstream`. When upgrading `MyGo`, preview API migrations with `go tool mygo migrate-ui .` and run `TestViewsRender` across all four locales before merging.

### Continuous integration (`ci.yml`)

`CI` runs on pull requests, pushes to `main`, and `workflow_dispatch` with `GOWORK=off` module isolation:

- **`Changes` & `Checks`**: Classifies changed paths so pure documentation edits skip heavy native platform jobs (an unknown diff base, `workflow_dispatch`, or edits to `version-history.md` run the full matrix). `Checks` validates workflow syntax with a SHA-256-pinned `actionlint v1.7.12` binary, runs `.github/scripts` Python unit tests, checks `gofmt`, `go mod tidy -diff`, `go mod verify`, `GOOS=windows go vet`, `mygo i18n check`, `checkdocs`, `tools/check-androidbridge.ps1`, `cargo fmt`, `cargo deny`, `govulncheck v1.11.0`, and `gitleaks v8.30.1`.
- **Native Windows & Android jobs**: `Rust` and `Windows` run natively on both `windows-11-arm` (`aarch64-pc-windows-msvc` / `arm64`) and `windows-latest` (`x86_64-pc-windows-msvc` / `amd64`), executing `cargo clippy`, `cargo test`, `CGO_ENABLED=0 go test ./...`, `mygo vet`, full `build/androfuse-dex-helper.jar` + `build/androfuse-app-server.jar` builds, GUI/service compilation, and `tools/checkpe` native PE header verification. `Android Companion (arm64-v8a)` builds `libandrofuse_core.so` and the debug-signed APK on `ubuntu-24.04` and verifies 16 KB ELF page alignment (`zipalign -c -P 16 4`).
- **`Result` gate**: Verifies every job required by the `Changes` classification succeeded before marking the commit green.

### Commit-first release pipeline & artifact staging (`release.yml`)

- **Preview vs. annotated-tag publication**: `workflow_dispatch` and pull requests touching `.github/distribution.json`, `.github/scripts/**`, or `release.yml` run a non-publishing preview without production signing keys and upload the bilingual release page in the `release-preview` artifact. Only a pushed annotated `vX.Y.Z` tag publishes a GitHub Release: push the release commit to `main` first, wait for full `main` CI to pass on that exact commit, and then push the annotated tag.
- **`Preflight` & Companion digest parity**: `Preflight` verifies annotated-tag ancestry on `main`, confirms `main` CI succeeded on the tagged commit, checks version parity between `internal/version/version.go` and `mygo.json`, and requires matching `vX.Y.Z` entries in both `doc/en-us/version-history.md` and `doc/zh-cn/version-history.md`. Each Windows build downloads the signed `AndroFuse-<version>-android-arm64.apk` into `companion/`, and `Publish and audit` verifies that the standalone APK and the `companion/` APK inside every Windows portable `.zip` share the exact same SHA-256 digest.
- **Public download staging (`.github/distribution.json`) vs. signed updater feeds**: `.github/scripts/packages.py` stages manual downloads under uniform public names (`androfuse-<version>-windows-amd64-setup.exe`, `androfuse-<version>-windows-amd64-portable.zip`, `androfuse-<version>-windows-arm64-setup.exe`, `androfuse-<version>-windows-arm64-portable.zip`, `AndroFuse-<version>-android-arm64.apk`, and `SHA256SUMS.txt`) while leaving historical releases untouched and preserving the stable `update-windows-amd64.json` / `update-windows-arm64.json` feeds (`androfuse-<version>-windows-<arch>.tar.gz` and `.delta` packages, verified for target, URL, byte size, and Ed25519 signature against `mygo.json`). Publication audits the remote release state and never overwrites a conflicting draft or an already-published release.
