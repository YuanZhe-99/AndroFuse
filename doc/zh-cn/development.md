# 开发指南

AndroFuse 支持在 Windows（`x64` 与 `ARM64`）开发机上原生编译运行，同时支持在 Windows 与 Linux 环境下构建 Android UID 2000 设备端辅助包及 `arm64-v8a` Android 伴侣（Companion）APK。

## 环境前置要求

- **Go 1.27.5+**（`go.mod`，桌面端采用 `CGO_ENABLED=0` 纯 Go 构建）。MyGo（`github.com/egoist/mygo v1.0.0-beta.18`）已声明为 Go 工具依赖，直接通过 `go tool mygo` 调用。
- **Rust 1.101.0**（`rust-toolchain.toml`，2024 edition），并安装 `rustfmt`、`clippy` 与 `cargo-deny`。CI、发布打包与安全通告审计统一固定在同一工具链版本；`core/Cargo.toml` 通过 `rust-version = "1.99"` 声明工作区最低编译器版本。
- **Windows C/C++ 与 LLVM 工具链**：安装包含 `aarch64-pc-windows-msvc` 与 `x86_64-pc-windows-msvc` 目标的 Visual Studio Build Tools，并将与当前编译主机架构一致的 LLVM `clang.exe`（ARM64 主机为 `VC\Tools\Llvm\ARM64\bin`，x64 主机为 `VC\Tools\Llvm\x64\bin`）加入 `PATH`（编译内嵌 EasyTier 所依赖的 `ring` 所需）。若需在本地打包 Windows `.exe` 安装程序，还需安装 NSIS（`makensis`）。
- **Android 工具链**（构建 `tools/builddex` 与伴侣 APK 所需）：JDK 17、Android SDK Platform 36、Build Tools `36.0.0`（含 AIDL 与 D8）及 `35.0.0`（供 Gradle 工程使用），以及 NDK `29.0.14206865`（`aarch64-linux-android`）。

## 常用开发与验证命令

日常迭代开发时请保持 Go 与 Cargo 构建缓存常热，优先运行所改包的目标单测（例如 `go test -p 1 ./internal/lease`），仅在需要全新复验时显式加上 `-count=1`，并将完整多架构 Rust 编译交由 CI 执行。如果上级目录存在用于多仓库联调的本地 `go.work` 文件，在单独运行本仓验证门禁与 `tools/*` 命令时请先设置 `GOWORK=off`。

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

## Android 桥接模板检查

CI 会针对 `go list -m` 解析出的 `MyGo-Network` 模块目录运行 PowerShell 校验脚本，核对四份共享 Android 桥接 Kotlin 模板的一致性（脚本仅读取本地文件）：

```powershell
$networkRoot = go list -m -f '{{.Dir}}' github.com/YuanZhe-99/MyGo-Network
./tools/check-androidbridge.ps1 -NetworkRoot $networkRoot
```

`tools/check-androidbridge.ps1` 先比对 SDK 中 Go 与 Kotlin 源码的官方签名证书指纹、核验 `package` 头声明并将模板换行符标准化为 LF，再逐字节比对 `internal/androidbridge/android` 下的 `MyGoBridgeClient.kt`、`MyGoCertAllowlist.kt`、`MyGoIdentityProvider.kt` 与 `MyGoNetworkSnapshot.kt`。升级 `MyGo-Network` 后可追加 `-Write` 同步更新这四份文件，审阅差异后去掉 `-Write` 复查（`BridgePackages.kt`、`Power.kt` 与 `StandbyRecovery.kt` 为本仓独立维护文件）。

## 独立应用显示拓扑快照

`go run ./tools/displayprobe` 可从当前连接的 ADB 目标设备采集一次只读的 JSON 诊断快照，不执行任何控制修改，也不会在磁盘落盘原始系统转储文件：

- 当同一设备存在多条在线传输通道时，可通过环境变量 `ANDROID_SERIAL` 或 `-t <transport-id>`（来自 `adb devices -l`）指定目标通道，必要时可用 `-adb <path>` 指定 `adb` 可执行文件路径。
- 排查显示组与息屏行为时，建议分别在启动前、首帧解码后、输入或 `TYPE_RESIZE_DISPLAY` 缩放后以及关闭会话后各采集一次快照（`go test ./tools/displayprobe` 可运行离线解析器单元测试）。
- 输出 JSON 汇总了采集时间区间、逻辑显示与 `DisplayGroup` 归属、`PowerGroup` 唤醒状态、物理面板 `state` 与 `committedState`、窗口与输入焦点、`VirtualDeviceManager` 虚拟设备成员关系以及活跃的屏幕/CPU 唤醒锁。由于各系统服务转储按顺序依次读取，正在发生的电源切换可能跨越单次采样边界；SurfaceFlinger 电源模式列表与适配器标志掩码均为独立列表，不与逻辑显示 ID 按下标一一对应。实机采集的原始对比数据请保存在仓库外部目录。

## 发布签名说明

- **Android 伴侣 APK**：版本附注标签触发的 `release.yml` 使用固定的 RSA-4096 PKCS12 正式签名密钥库签发 `AndroFuse-<version>-android-arm64.apk`（`alias: androfuse`，证书 SHA-256 指纹为 `07:10:13:27:F1:D5:B8:7C:63:95:13:DD:02:4C:63:66:BE:66:C2:A0:4B:0C:5A:63:55:EF:1B:09:DE:14:1B:5C`），由 GitHub Secrets（`ANDROFUSE_ANDROID_KEYSTORE`、`ANDROFUSE_ANDROID_KEYSTORE_PASSWORD`、`ANDROFUSE_ANDROID_KEY_ALIAS`、`ANDROFUSE_ANDROID_KEY_PASSWORD`）注入，并在 `apksigner verify --print-certs` 检出 `CN=Android Debug` 时直接终止构建。严禁重新生成该密钥库，否则 Android 系统会拒绝原地覆盖升级旧版伴侣。日常 CI、发布预览与本地 `go run ./tools/buildapk` 均采用标准 Android 调试签名；从调试版切换安装官方正式版前需先卸载调试版。
- **Windows 安装包与辅助程序包**：由存放在 GitHub Secrets 中的两把独立 Ed25519 私钥分别签名：
  - `MYGO_UPDATER_PRIVATE_KEY` 用于签发 MyGo 自动更新清单与归档包（对应 `mygo.json` 中的公钥 `updates.publicKey`）。
  - `ANDROFUSE_SIGNING_KEY` 用于通过 `tools/sign` 签发 `bin/` 辅助程序目录清单（`bundle.json` + `bundle.sig`）。
- **打包完整性强校验**：`scripts/build.sh` 会将同版本伴侣 APK 放入 `companion/`（若已构建）、将精简版 Google 官方 `platform-tools` 放入 `platform-tools/`、将固定 SHA-256 的 `scrcpy-server-v5.0.1` 置于 `androfuse.exe` 同级目录，并将 `androfuse-dex-helper.jar` 与 `androfuse-app-server.jar`（连同 `licenses/scrcpy-LICENSE.txt`）一并打包进 `bin/`；任何必需设备端组件缺失或摘要不匹配都会立即终止构建。

## 持续集成与发布验证

### 依赖与模板日常维护

Dependabot 每周自动检查 GitHub Actions、根目录 Go 模块以及 `core` 下的 Cargo 依赖；内嵌 EasyTier 版本通过 `go run ./tools/fetchdeps -check-upstream` 单独核查。升级 `MyGo` 时，先运行 `go tool mygo migrate-ui .` 预览迁移建议，并在合并前跑通四语种 `TestViewsRender` 界面渲染检查。

### 持续集成流水线（`ci.yml`）

`CI` 在拉取请求、`main` 分支推送及手动触发（`workflow_dispatch`）时以 `GOWORK=off` 隔离模式运行：

- **`Changes` 变更分类与 `Checks` 静态门禁**：`Changes` 识别变更路径，纯文档编辑可跳过耗时的跨平台原生编译（对比基准未知、手动触发或修改 `version-history.md` 时运行完整矩阵）。`Checks` 使用固定 SHA-256 的 `actionlint v1.7.12` 校验工作流语法，执行 `.github/scripts` Python 单元测试，并依次检查 `gofmt`、`go mod tidy -diff`、`go mod verify`、`GOOS=windows go vet`、`mygo i18n check`、`checkdocs`、`tools/check-androidbridge.ps1`、`cargo fmt`、`cargo deny`、`govulncheck v1.11.0` 与 `gitleaks v8.30.1`。
- **原生 Windows 与 Android 构建任务**：`Rust` 与 `Windows` 分别在原生 `windows-11-arm`（`aarch64-pc-windows-msvc` / `arm64`）与 `windows-latest`（`x86_64-pc-windows-msvc` / `amd64`）运行器上执行 `cargo clippy`、`cargo test`、`CGO_ENABLED=0 go test ./...`、`mygo vet`、`androfuse-dex-helper.jar` + `androfuse-app-server.jar` 编译、桌面与服务二进制编译及 `tools/checkpe` 原生 PE 头校验；`Android Companion (arm64-v8a)` 在 `ubuntu-24.04` 上编译 `libandrofuse_core.so` 与调试签名 APK，并通过 `zipalign -c -P 16 4` 核验 16 KB 页对齐。
- **`Result` 汇总门禁**：对照 `Changes` 分类核验所有应运行的任务均已成功，方可判定整条流水线通过。

### 先提交后打标的发布流水线与产物分发（`release.yml`）

- **非发布预览与附注标签正式发布**：手动触发 `workflow_dispatch` 或修改 `.github/distribution.json`、`.github/scripts/**`、`release.yml` 的拉取请求会在不接触正式签名密钥的前提下运行完整打包预览，并在 `release-preview` 产物中输出双语发布页。唯有推送附注标签 `vX.Y.Z` 才会正式发布 GitHub Release：必须先将发布提交推送至 `main`，等待该提交上的完整 `main` CI 通过后，再推送附注标签。
- **`Preflight` 预检与伴侣 APK 摘要一致性**：`Preflight` 严格核验附注标签格式、`main` 分支血统、该提交对应的 `main` CI 成功记录、`internal/version/version.go` 与 `mygo.json` 版本一致性，以及 `doc/en-us/version-history.md` 与 `doc/zh-cn/version-history.md` 中匹配的 `vX.Y.Z` 章节。各架构 Windows 打包任务会将正式签名的 `AndroFuse-<version>-android-arm64.apk` 注入 `companion/` 目录，`Publish and audit` 会强制校验每个 Windows 便携 `.zip` 内置的伴侣 APK 与独立上传的 APK 具有完全一致的 SHA-256 摘要。
- **公开下载命名（`.github/distribution.json`）与签名更新流兼容**：`.github/scripts/packages.py` 在分发整理阶段将手动下载文件统一重命名为 `androfuse-<version>-windows-amd64-setup.exe`、`androfuse-<version>-windows-amd64-portable.zip`、`androfuse-<version>-windows-arm64-setup.exe`、`androfuse-<version>-windows-arm64-portable.zip`、`AndroFuse-<version>-android-arm64.apk` 及 `SHA256SUMS.txt`（历史版本保持原有文件名不变），同时原样保留应用内自动更新读取的 `update-windows-amd64.json` / `update-windows-arm64.json` 清单及 `.tar.gz` / `.delta` 签名更新包（逐一核验目标架构、下载地址、字节数及与 `mygo.json` 匹配的 Ed25519 签名）。发布步骤会核查远端状态，绝不覆盖存在冲突的草稿或已公开发布的版本。
