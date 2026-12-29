# 开发指南

AndroFuse 支持在 Windows（`x64` 与 `ARM64`）开发机上原生编译运行，同时支持在 Windows 与 Linux 环境下构建 Android UID 2000 设备端辅助包及 `arm64-v8a` Android 伴侣（Companion）APK。

## 环境前置要求

- **Go 1.27.5+**（`go.mod`，桌面端采用 `CGO_ENABLED=0` 纯 Go 构建）。MyGo（`github.com/egoist/mygo v1.0.0-beta.15`）已声明为 Go 工具依赖，直接通过 `go tool mygo` 调用。
- **Rust 1.101.0**（`rust-toolchain.toml`，2024 edition），并安装 `rustfmt`、`clippy` 与 `cargo-deny`。CI、打包和安全公告检查使用同一版工具链。工作区的 `rust-version` 表示编译器最低版本。
- **Windows C/C++ 与 LLVM 工具链**：安装包含 `aarch64-pc-windows-msvc` 与 `x86_64-pc-windows-msvc` 目标的 Visual Studio Build Tools，并将与当前编译主机架构一致的 LLVM `clang.exe`（ARM64 主机为 `VC\Tools\Llvm\ARM64\bin`，x64 主机为 `VC\Tools\Llvm\x64\bin`）加入 `PATH`（编译内嵌 EasyTier 所依赖的 `ring` 所需）。若需在本地打包 Windows `.exe` 安装程序，还需安装 NSIS（`makensis`）。
- **Android 工具链**（构建 `tools/builddex` 与伴侣 APK 所需）：JDK 17、Android SDK Platform 36、Build Tools `36.0.0`（含 AIDL 与 D8）及 `35.0.0`（供 Gradle 工程使用），以及 NDK `29.0.14206865`（`aarch64-linux-android`）。

## 常用开发与验证命令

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

> **关于 `go.work` 的提示**：如果上级目录存在用于多仓库联调的本地 `go.work` 文件，在单独运行本仓验证门禁与 `tools/*` 命令时请先设置 `GOWORK=off`。

## Android 桥接模板检查

CI 使用模块系统解析出的 MyGo-Network 目录运行 PowerShell 检查。离线检查时，将 `$networkRoot` 指向本地固定版本的模块副本。脚本自身只读取本地文件。

```powershell
$networkRoot = go list -m -f '{{.Dir}}' github.com/YuanZhe-99/MyGo-Network
./tools/check-androidbridge.ps1 -NetworkRoot $networkRoot
```

脚本先比对 SDK 中 Go 与 Kotlin 源码的签名指纹，检查包声明，将模板换行统一为 LF，再逐字节比对 `internal/androidbridge/android` 下的 UTF-8 文件 `MyGoBridgeClient.kt`、`MyGoCertAllowlist.kt`、`MyGoIdentityProvider.kt` 和 `MyGoNetworkSnapshot.kt`。有意升级 SDK 时，在脚本调用末尾加上 `-Write`，审阅这四个文件，再去掉 `-Write` 复查。`BridgePackages.kt` 和 `Power.kt` 单独维护。此检查仅核对模板一致性，APK 编译与真机检查需另行执行。

## 独立应用显示拓扑快照

`go run ./tools/displayprobe` 可从当前连接的 ADB 目标设备采集一次只读的 JSON 诊断快照，不执行任何控制修改，也不会在磁盘落盘原始系统转储文件：

- 当同一设备存在多条在线传输通道时，可通过环境变量 `ANDROID_SERIAL` 或 `-t <transport-id>`（来自 `adb devices -l`）指定目标通道，必要时可用 `-adb <path>` 指定 `adb` 可执行文件路径。
- 排查显示组与息屏行为时，建议分别在启动前、首帧解码后、输入或 `TYPE_RESIZE_DISPLAY` 缩放后以及关闭会话后各采集一次快照（`go test ./tools/displayprobe` 可运行离线解析器单元测试）。
- 输出 JSON 汇总了采集时间区间、逻辑显示与 `DisplayGroup` 归属、`PowerGroup` 唤醒状态、物理面板 `state` 与 `committedState`、窗口与输入焦点、`VirtualDeviceManager` 虚拟设备成员关系以及活跃的屏幕/CPU 唤醒锁。由于各系统服务转储按顺序依次读取，正在发生的电源切换可能跨越单次采样边界；SurfaceFlinger 电源模式列表与适配器标志掩码均为独立列表，不与逻辑显示 ID 按下标一一对应。实机采集的原始对比数据请保存在仓库外部目录。

## 发布签名说明

- **Android 伴侣 APK**：由版本标签触发的 `release.yml` 使用固定的 RSA-4096 PKCS12 正式签名密钥库签名（`alias: androfuse`，证书 SHA-256 指纹为 `07:10:13:27:F1:D5:B8:7C:63:95:13:DD:02:4C:63:66:BE:66:C2:A0:4B:0C:5A:63:55:EF:1B:09:DE:14:1B:5C`），由 GitHub Secrets（`ANDROFUSE_ANDROID_KEYSTORE`、`ANDROFUSE_ANDROID_KEYSTORE_PASSWORD`、`ANDROFUSE_ANDROID_KEY_ALIAS`、`ANDROFUSE_ANDROID_KEY_PASSWORD`）注入。严禁重新生成该密钥库，否则 Android 系统会拒绝覆盖升级旧版伴侣应用。本地运行 `go run ./tools/buildapk` 生成的 APK 使用标准 Android 调试签名，切换安装正式发布版前需先卸载调试签名版。
- **Windows 安装包与辅助程序包**：由存放在 GitHub Secrets 中的两把独立 Ed25519 私钥分别签名：
  - `MYGO_UPDATER_PRIVATE_KEY` 用于签发 MyGo 自动更新包（对应 `mygo.json` 中的公钥 `updates.publicKey`）。
  - `ANDROFUSE_SIGNING_KEY` 用于通过 `tools/sign` 签发 `bin/` 辅助程序目录清单（`bundle.json` + `bundle.sig`）。
- **打包完整性强校验**：`scripts/build.sh` 会将同版本伴侣 APK 放入 `companion/`（若已构建）、将精简版 Google 官方 `platform-tools` 放入 `platform-tools/`、将固定 SHA-256 的 `scrcpy-server-v5.0.1` 置于 `androfuse.exe` 同级目录，并将 `androfuse-dex-helper.jar` 与 `androfuse-app-server.jar`（连同 `licenses/scrcpy-LICENSE.txt`）一并打包进 `bin/`；任何必需设备端组件缺失或摘要不匹配都会立即终止构建。

## 持续集成与发布验证

Dependabot 每周检查 GitHub Actions 和 Go 模块。它还检查 `core` 下的 Cargo 依赖。嵌入的 EasyTier 按发布提交单独维护，用 `go run ./tools/fetchdeps -check-upstream` 检查。更新 MyGo 时，用 `go tool mygo migrate-ui .` 预览迁移建议，并在合并前验证实际界面行为。

`CI` 检查拉取请求、推送到 `main` 的提交和手动运行。`Result` 按变更分类检查各任务的结果。普通文档改动可跳过平台任务。基准不明、修改版本历史或手动检查时运行完整矩阵。`GOWORK=off` 隔离当前模块。CI 执行 `python3 -B -m unittest discover -s .github/scripts`，并使用经过摘要校验的 actionlint 检查工作流语法。

手动运行 `Release` 可预览发布结果，无需正式签名密钥，也不会公开版本。修改交付脚本的拉取请求同样会生成预览。仅推送附注标签 `vX.Y.Z` 才能发布。先推送提交，等待 `main` 的完整 CI 通过，再推送标签。预检核对同一提交、版本号和两种语言的版本历史。发布时检查远端草稿和公开后的文件，不覆盖有冲突的草稿或已公开版本。可在 `release-preview` 产物中查看双语页面。

`.github/distribution.json` 定义平台目标和手动下载文件名。分发阶段仅调整独立安装程序、磁盘映像与便携 ZIP 的公开名称。历史版本仍沿用原名。应用继续读取原有的 `update-<os>-<arch>.json` 清单。每个签名更新包均须通过目标、地址、字节数和签名检查。发布页包含平台下载表、签名状态、校验清单及对应标签的源码链接。

每个 Windows 便携包中内置的伴侣 APK 必须与单独发布的 APK 摘要一致。CI 产物使用调试签名，正式 Android 密钥库仅传给版本标签触发的工作流。
