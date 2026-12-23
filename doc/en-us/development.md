# Development

## Prerequisites

- **Go**: `1.27.5` (pure-Go desktop builds with `CGO_ENABLED=0`)
- **MyGo**: `github.com/egoist/mygo v1.0.0-beta.15` (invoked via `go tool mygo`). The final 1.0.0 tag was unavailable on 2026-12-23. The desktop and Companion use retained views and window-owned signals.
- **Rust**: `1.99.1` (`rust-toolchain.toml`) with `rustfmt`, `clippy`, and `cargo-deny`
- **Windows Toolchain**: Visual Studio / MSVC build tools for `aarch64-pc-windows-msvc` and `x86_64-pc-windows-msvc`
- **Android** requires JDK 17, SDK platform 36, Build Tools 36.0.0 (AIDL and D8), 35.0.0 for the Gradle project and NDK 29.0.14206865 for arm64-v8a.

## Common Commands

```bash
# Generate PNG icons from resources/icon.svg
go run ./tools/icon

# Download and SHA-256 verify scrcpy-server-v5.0.1 and the build-time protoc 36.2 into .dev/cache/
go run ./tools/fetchdeps

# Report whether EasyTier has a newer release than the embedded pin (exit code 2 if so)
go run ./tools/fetchdeps -check-upstream

# Compile the helper and isolated app server into build/
go run ./tools/builddex

# Regenerate i18n Go catalog accessors after editing locales/*.json
go tool mygo generate

# Build the Rust core library (debug/release); on Windows ARM64, put LLVM clang on PATH first
# Use the Visual Studio VC/Tools/Llvm/ARM64/bin directory for the native compiler.
cargo build --manifest-path core/Cargo.toml --workspace

# Build the Android core (embedded EasyTier) into the androidcore native module before building the APK
bash scripts/build-android-core.sh arm64-v8a
go run ./tools/buildapk

# Package the native GUI, service, core, both device servers and the matching Companion.
bash scripts/build.sh windows/amd64 windows/arm64

# Build and launch the interactive desktop client into build/
Copy-Item core/target/debug/androfuse_core.dll build/androfuse_core.dll
go build -tags mygo_nowebview -ldflags=-H=windowsgui -o build/androfuse.exe ./cmd/androfuse

# Run host self-check and ADB / Samsung DeX capability probes
go run ./cmd/androfuse-svc probe --json

# Start an Android Emulator (AVD) for offline ADB mirror, independent app windows, and fallback work
emulator -avd Pixel_9a_API_36

# Run the isolated display check on a dedicated authorized phone with all panels already off.
$env:CGO_ENABLED="0"
$env:ANDROFUSE_LIVE_DEVICE="1"
go test -count=1 -v -run '^TestLiveAppWindowScreenOffAndBoundedBack$' ./internal/dex
Remove-Item Env:ANDROFUSE_LIVE_DEVICE

# Reproduce the USB↔Wi-Fi handoff path by dropping the phone's TLS Wi-Fi transport (PowerShell)
$env:CGO_ENABLED="0"; $env:ANDROFUSE_LIVE_DEVICE="1"; go test -v -run TestLiveDeXSurvivesTransportDrop ./internal/dex

# First pairing over adb + mesh hand-over against a phone or emulator (tap Allow when prompted; PowerShell)
$env:CGO_ENABLED="0"; $env:ANDROFUSE_LIVE_COMPANION="emulator-5554"; go test -v -run TestLiveCompanionPairAndMeshJoin ./internal/gui

# A direct ADB session leaves the Enhanced mode daemon's scrcpy-server copy in place (PowerShell)
$env:CGO_ENABLED="0"; $env:ANDROFUSE_LIVE_SERIAL="emulator-5554"; go test -v -run TestLiveADBSessionKeepsDaemonServer ./internal/scrcpy

# Enhanced mode daemon on an emulator: pairing (codes tapped automatically), mirror with sound, app window, copy restore,
# Wireless debugging off and a Companion update by the daemon (run tools/buildapk first; adb unroot; PowerShell)
$env:CGO_ENABLED="0"; $env:ANDROFUSE_LIVE_EMULATOR="1"; go test -v -run TestLiveEmulatorDaemon$ ./internal/dex

# Render every view in both languages and appearances and keep the frames as PNGs
$env:CGO_ENABLED="0"; $env:SCREENSHOT_DIR="$PWD\.dev\shots"; go test -run TestViewsRender ./internal/gui

# Run full offline verification gate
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

## Independent app display snapshots

`go run ./tools/displayprobe` takes one read-only snapshot from the current ADB target. With multiple transports, set `ANDROID_SERIAL` in the process environment or use `-t` with the numeric transport ID from `adb devices -l`. Use `-adb` to select a specific executable. Run before launch, after first frame, after input/resize and after close. For offline parser tests use `go test ./tools/displayprobe`.

The JSON reports the collection interval. Service dumps are sequential, so a state transition can split a sample. Missing fields are unknown. SurfaceFlinger modes and adapter flag masks are separate lists, with no positional mapping to display IDs. Only active screen/CPU locks with recognized fields are summarized. Compare physical `state` and `committedState`, each power group, and actual decoded frame changes. A sample cannot exclude a transient flash. Use a bounded logcat trace and an external light sensor for that test. Keep raw data and all comparison traces outside the repository.

## Release Signing

The Android Companion APK is signed with a fixed release keystore (PKCS12, alias `androfuse`, RSA 4096, certificate SHA-256 `07:10:13:27:F1:D5:B8:7C:63:95:13:DD:02:4C:63:66:BE:66:C2:A0:4B:0C:5A:63:55:EF:1B:09:DE:14:1B:5C`). `ci.yml` and `release.yml` read it from the repository secrets `ANDROFUSE_ANDROID_KEYSTORE` (base64), `ANDROFUSE_ANDROID_KEYSTORE_PASSWORD`, `ANDROFUSE_ANDROID_KEY_ALIAS` and `ANDROFUSE_ANDROID_KEY_PASSWORD`; the keystore and its password are kept in the maintainer's private data repository and never committed here. Never regenerate it: Android refuses updates signed with a different key. Local builds (`go run ./tools/buildapk`) stay debug-signed, so uninstall a debug build before installing a release one.

Windows releases are signed twice, both keys Ed25519 and kept in the maintainer's private data repository: `MYGO_UPDATER_PRIVATE_KEY` signs MyGo updates (its public half is `updates.publicKey` in `mygo.json`; installed apps only accept updates signed with it, so never regenerate it) and `ANDROFUSE_SIGNING_KEY` signs the helper bundle (`bundle.json` + `bundle.sig`, `tools/sign`). The release workflow builds the APK first and downloads it into `resources/windows/companion/`, so every Windows package ships the same-version Companion in `companion/` next to `androfuse.exe`; `scripts/build.sh` does the same with `build/AndroFuse-<version>-android-arm64.apk` when it exists. `scripts/build.sh` also ships the SHA-256-pinned `scrcpy-server-v5.0.1` next to `androfuse.exe` (running `tools/fetchdeps` when `.dev/cache/` lacks it) and `androfuse-dex-helper.jar` in `bin/`, and fails when either is missing: without them an installed AndroFuse cannot show any phone screen.

`tools/fetchdeps` also verifies the source archive. `tools/builddex` builds the dedicated app server in `build/` using only that archive and the versioned extension in `server/appdisplay/`. Packaging includes both JARs in `bin/`. Check the printed SHA-256 against the desktop and daemon pins before changing toolchains. Start the live app test only on an authorized phone with all physical displays off. `ANDROFUSE_TEST_APP` selects the test package.
