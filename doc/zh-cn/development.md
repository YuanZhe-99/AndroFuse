# 开发指南

## 环境要求

- **Go**：`1.27.5`（桌面端纯 Go 构建，`CGO_ENABLED=0`）
- **MyGo**：`github.com/egoist/mygo v1.0.0-beta.15`（通过 `go tool mygo` 调用）。2026-12-23 尚无 1.0.0 正式标签。桌面和伴侣使用保留式视图，各窗口单独持有信号。
- **Rust**：`1.99.1`（`rust-toolchain.toml`），含 `rustfmt`、`clippy` 与 `cargo-deny`
- **Windows 工具链**：Visual Studio / MSVC（支持 `aarch64-pc-windows-msvc` 与 `x86_64-pc-windows-msvc`）
- **Android** 需要 JDK 17、SDK 平台 36、Build Tools 36.0.0（AIDL 和 D8）、Gradle 使用的 35.0.0 和 arm64-v8a 对应的 NDK 29.0.14206865。

## 常用命令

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

## 独立应用显示快照

`go run ./tools/displayprobe` 对当前 ADB 目标做一次只读采样。多条传输并存时，在进程环境中设置 `ANDROID_SERIAL`，或用 `-t` 指定 `adb devices -l` 中的数字传输 ID。用 `-adb` 选择可执行文件。在启动前、首帧后、输入或缩放后以及关闭后分别采集。离线解析测试使用 `go test ./tools/displayprobe`。

JSON 记录采集时间区间。各服务依次采集，期间可能发生状态切换。缺失字段表示未知。SurfaceFlinger 电源模式与适配器标志掩码分别列出，不按下标映射显示 ID。仅汇总能识别字段的活跃屏幕锁和 CPU 锁。应对照各物理屏的 `state` 与 `committedState`、每个电源组和实际解码帧变化。单次采样无法排除闪亮，需结合限时 logcat 与外部光传感器。原始数据和所有对照轨迹均保存在仓库外。

## 发布签名

Android 伴侣 APK 使用固定的发布密钥库签名（PKCS12，别名 `androfuse`，RSA 4096，证书 SHA-256 `07:10:13:27:F1:D5:B8:7C:63:95:13:DD:02:4C:63:66:BE:66:C2:A0:4B:0C:5A:63:55:EF:1B:09:DE:14:1B:5C`）。`ci.yml` 与 `release.yml` 从仓库机密 `ANDROFUSE_ANDROID_KEYSTORE`（base64）、`ANDROFUSE_ANDROID_KEYSTORE_PASSWORD`、`ANDROFUSE_ANDROID_KEY_ALIAS`、`ANDROFUSE_ANDROID_KEY_PASSWORD` 读取；密钥库与口令另存于维护者的私有数据仓库，永不提交到本仓库。切勿重新生成：Android 会拒绝用不同密钥签名的更新。本机构建（`go run ./tools/buildapk`）仍使用调试签名，安装发布版前需先卸载调试版。

Windows 发布包有两重签名，两把密钥均为 Ed25519，保存在维护者的私有数据仓库：`MYGO_UPDATER_PRIVATE_KEY` 为 MyGo 更新签名（公钥即 `mygo.json` 中的 `updates.publicKey`；已安装的应用只接受用它签名的更新，切勿重新生成），`ANDROFUSE_SIGNING_KEY` 为辅助程序包签名（`bundle.json` + `bundle.sig`，`tools/sign`）。发布流程先构建 APK，再把它下载到 `resources/windows/companion/`，因此每个 Windows 安装包都在 `androfuse.exe` 旁的 `companion/` 中附带同版本伴侣；`scripts/build.sh` 在 `build/AndroFuse-<版本>-android-arm64.apk` 存在时也会这样做。`scripts/build.sh` 还会把固定 SHA-256 的 `scrcpy-server-v5.0.1` 放在 `androfuse.exe` 旁（`.dev/cache/` 中没有时先运行 `tools/fetchdeps`），把 `androfuse-dex-helper.jar` 放进 `bin/`，缺少任一项即构建失败：没有它们，安装后的 AndroFuse 无法显示任何手机画面。

`tools/fetchdeps` 同时校验源码归档。`tools/builddex` 使用该归档和 `server/appdisplay/` 中的版本化扩展，在 `build/` 中构建专用应用服务端。打包时两个 JAR 都放入 `bin/`。更换工具链前应核对构建输出的 SHA-256 与桌面和守护进程的固定值。仅在已授权且所有物理屏都关闭的手机上运行独立窗口实测，`ANDROFUSE_TEST_APP` 用于选择测试包。
