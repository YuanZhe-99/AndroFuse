# 第三方声明与开源许可

AndroFuse 采用 **GNU General Public License v3.0 only**（`GPL-3.0-only`）开源许可证发布，完整条款见 [LICENSE](../../LICENSE) 与 [THIRD_PARTY_NOTICES.md](../../THIRD_PARTY_NOTICES.md)。

## 许可证兼容性矩阵

| 组件 | 许可证 | 使用形式 | 说明 |
|---|---|---|---|
| `github.com/egoist/mygo` (`v1.0.0-beta.18`) | MIT | 随包编译（Go） | 原生 Direct3D 11 界面框架、`ui.Bitmap.UpdateYUV` NV12 着色器、国际化与打包工具链 |
| `github.com/YuanZhe-99/MyGo-UI`（`v0.3.1`）、`MyGo-Helper`（`v0.1.2`）与 `MyGo-Network`（`v0.4.0`） | MIT | 随包编译（Go） | 桌面外壳组件、托盘快捷面板、响应式绑定、有界文件读取、原子写入、统一 4×4 `NodeID`、`mygo-netbridge/v1` `bridge.Manager` IPC、重复组网仲裁器 `arbitrator`、`endpoints.ListenDynamicTCP`、`peerdisc` 统一设备发现、`landisc` 局域网 mDNS 及代理纯净地址检测 `netaddr` |
| `github.com/ebitengine/purego`（`v0.11.3`） | Apache-2.0 | 随包编译（Go） | Unix/Android 平台零 cgo 动态库加载器 |
| `golang.org/x/sys`（`v0.51.0`） | BSD-3-Clause | 随包编译（Go） | 操作系统底层调用与 Windows 安全/进程接口 |
| Rust `serde`、`serde_json`、`windows-sys`、`windows`、`windows-future` | MIT OR Apache-2.0 | 随包编译（Rust） | 由 `cargo deny check licenses bans sources advisories` 自动核验 |
| `Genymobile/scrcpy`（`scrcpy-server` v5.0.1 及源码包） | Apache-2.0 | 随包分发（JAR） | 官方服务端 JAR 与源码归档由 `tools/fetchdeps` 校验固定 SHA-256；`tools/builddex` 编译隔离应用显示扩展（`androfuse-app-server.jar`）并随安装包附带 `licenses/scrcpy-LICENSE.txt` |
| Android Platform Tools（`adb`） | Apache-2.0 | 随包分发 / 按需下载 | Windows 安装包在 `platform-tools/` 下附带官方 `adb.exe`、USB DLL 与 `NOTICE.txt`，缺失时支持经 Google HTTPS 按需下载 |
| `EasyTier/EasyTier`（`v2.7.2`，rev `2d5d1c9`） | LGPL-3.0 | 静态链接入 `androfuse_core` | 经 `easytier-ffi` 静态链接（用户态 `no_tun` 模式，与 `GPL-3.0-only` 兼容）；Windows 下 `packet.dll` 设为延迟加载且从不分发；上游传递依赖通告在 `core/deny.toml` 中显式列出并随版本更新复核 |
| EasyTier 的传递依赖 Rust Crates | 0BSD, CDLA-Permissive-2.0, bzip2-1.0.6, CC0-1.0, WTFPL | 静态链接入 `androfuse_core` | 全部与 GPL-3.0 兼容，已在 `core/deny.toml` 中逐项审计放行 |
| `protocolbuffers/protobuf`（`protoc` 37.1） | BSD-3-Clause | 仅构建期使用 | 由 `tools/fetchdeps` 按固定 SHA-256 下载至 `.dev/cache/`，不随成品分发 |
| `Aureliano021/ScrcpyDex` | Apache-2.0 | 技术参考 | 洁净室实现 `SemWifiDisplayConfig` 回环 DeX 激活的技术参考 |
| `maze-mei/DX-Manager` | MIT | 技术参考 | 多会话注册表、30 秒断线宽限期与初始 DPI ≥ 160 引导规则参考 |
| `adirh3/DeXDesk` | MIT | 技术参考 | Media Foundation DXVA NV12 解码与 WFD/RTSP 协议分析参考 |
| `Keremerk/MyDeX` 与 `fabriciolima77/DeXter` | MIT / GPL-3.0-or-later | 技术参考 | One UI 虚拟显示行为边界结论与 USB→Wi-Fi 会话续接思路参考 |
| 手机厂商图标（[Simple Icons](https://simpleicons.org/)） | CC0 1.0 | 随包内置 SVG | 仅作指示手机品牌的合理指称使用（`samsung`、`google`、`xiaomi`、`huawei`、`sony`、`lg`、`lenovo`、`asus`）；来源清单见 `internal/gui/assets/logos/SOURCES.md` |

## 商标声明

"Samsung"、"Samsung DeX"、"Galaxy" 与 "One UI" 是 Samsung Electronics Co., Ltd. 的商标。
"Android" 是 Google LLC 的商标。
"Windows" 是 Microsoft Corporation 的商标。
AndroFuse 是独立的开源社区项目，与三星、Google 或微软不存在隶属、合作或官方背书关系。
