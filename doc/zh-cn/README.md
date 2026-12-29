# AndroFuse 文档

AndroFuse 是一款面向 Samsung DeX 设备与通用 Android 设备的开源 Windows 桌面集成客户端（原生支持 `x64` 与 `ARM64`），配套同仓构建的可选 ARM64 Android 伴侣（Companion）应用与可选无头 Android 虚拟机，基于 [MyGo](https://github.com/egoist/mygo)、Go 与跨端共享的 Rust 核心库构建。

`doc/en-us/` 为权威英文文档，`doc/zh-cn/` 为与其保持 1:1 结构同步的简体中文镜像。

## 指南与参考目录

| 文档 | 受众 | 内容范围 |
|---|---|---|
| [user-guide.md](user-guide.md) | 普通用户 | 安装部署、通过 USB / Wi-Fi / 跨网络添加手机、工作区导航、独立应用窗口、Samsung DeX、手机镜像、摄像头、伴侣协同共享、电脑上的 Android 虚拟机、命令行与快捷键速查、本地数据与卸载清理及常见排障 |
| [platform-notes.md](platform-notes.md) | 用户与开发者 | Windows（`x64` 与 `ARM64`）及 Android / One UI 各平台的系统机制集成细节、自动化与真机验证覆盖范围及已知限制 |
| [architecture.md](architecture.md) | 开发者 | 进程拓扑、本仓包与辅助组件、共享 `MyGo-*` 基础模块、Rust 核心库（`androfuse-core`）、C ABI v6、状态目录与全局工程不变量 |
| [protocols.md](protocols.md) | 开发者 | `scrcpy-server v5.0.1` 线协议、隔离应用显示、三星原生 DeX 回环、UID 2000 常驻守护进程、伴侣 TLS 1.3 协议、Media Foundation / WASAPI 管线、摄像头与麦克风桥接、本地 MCP 及已禁用的 Miracast 说明 |
| [functions/INDEX.md](functions/INDEX.md) | 开发者 | 单包单行的模块职责与核心入口符号目录 |
| [development.md](development.md) | 开发者 | 构建环境依赖、常用开发与验证门禁命令、Android 桥接模板校验、`tools/displayprobe` 显示组快照、真机/模拟器集成测试、发布签名与 CI/发布流水线 |
| [upstream.md](upstream.md) | 开发者 | MyGo、MyGo-UI/Helper/Network、Kyokai、scrcpy、EasyTier、ScrcpyDeX、DX-Manager、MyDeX、DeXDesk、DeXter 及 Android 显示/电源框架契约调研结论 |
| [third-party.md](third-party.md) | 用户与开发者 | 开源许可证兼容性矩阵与商标声明 |
| [translation-guide.md](translation-guide.md) | 贡献者 | `doc/en-us/` 与 `doc/zh-cn/` 的结构镜像规则、写作规范及英汉术语对照表 |
| [version-history.md](version-history.md) | 用户与开发者 | 版本发布记录与历史锁定的上游版本 |

## 当前锁定的版本清单

| 组件 | 版本 | 权威定义位置 |
|---|---|---|
| AndroFuse | 0.5.7 | `internal/version/version.go`、`mygo.json`、`core/androfuse-core/Cargo.toml` |
| Go | 1.27.5 | `go.mod` |
| MyGo | v1.0.0-beta.18 | `go.mod` |
| MyGo-UI / MyGo-Helper / MyGo-Network | v0.3.1 / v0.1.2 / v0.4.0 | `go.mod` |
| purego / `golang.org/x/sys` | v0.11.3 / v0.51.0 | `go.mod` |
| Rust | 1.101.0（2024 edition，`rust-version = "1.99"`） | `rust-toolchain.toml`、`core/Cargo.toml` |
| EasyTier（内嵌 `easytier-ffi`，`no_tun`） | v2.7.2（`2d5d1c9`） | `core/androfuse-core/Cargo.toml`、`tools/fetchdeps/main.go` |
| scrcpy（`scrcpy-server` 及应用显示基础源码） | v5.0.1 | `tools/fetchdeps/main.go`、`tools/builddex/appserver.go` |
| Protocol Buffers（`protoc`，仅构建期使用） | 37.1 | `tools/fetchdeps/main.go` |
| Android 伴侣 SDK / NDK | `minSdk 26`、`targetSdk 36`、NDK `29.0.14206865` | `mygo.json`、`internal/androidcore/kotlin/build.gradle.kts`、`scripts/build-android-core.sh` |
