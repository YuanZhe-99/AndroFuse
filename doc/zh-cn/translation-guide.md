# 翻译与术语指南

## 1. 适用范围

`doc/en-us/` 是 AndroFuse 的权威英文文档目录，`doc/zh-cn/` 是其完整的简体中文镜像。软件界面文案独立存放在 ARB 本地化词条目录中（`locales/en.json`、`locales/zh-Hans.json`、`locales/zh-Hant.json` 和 `locales/ja.json`，通过代码生成编译为 `locales/catalog_gen.go`）。

桌面端和伴侣均按 `Languages()` 的顺序列出可选语言。请区分「跟随系统」和当前显示的语言。通知渠道名称由词条目录提供，可选 Android 服务和小组件的名称存放在 `packaging/android/res`。

## 2. 结构一致性要求

`doc/` 下的每个语种目录必须包含完全一致的 Markdown 文件集合，且每个对应文件的标题数量与层级序列、表格总行数以及围栏代码块内容必须完全一致。本地验证与 CI 均通过 `go run ./tools/checkdocs` 自动强制执行该检查。

## 3. 保持原样不翻译的内容

源代码、命令行命令与参数、文件路径、JSON/TOML 键名、Go/Rust/Java/Kotlin 包名与标识符、工程不变量编号（`INV-01`–`INV-13`）、版本号、产品与项目专有名词（`AndroFuse`、`MyGo`、`MyGo-UI`、`MyGo-Helper`、`MyGo-Network`、`EasyTier`、`EasyTier MyGo`、`Tailscale`、`scrcpy`、`Samsung DeX`、`One UI`）以及线协议令牌（`AFAPP2`、`AFDEX1`、`daemon.open` 等）一律保持英文原样。

## 4. 写作风格

面向普通用户与外部开发者编写自然、地道、易读的中文说明，避免生硬的逐词直译。中文正文使用标准全角标点，保持技术表述严谨客观，严禁混入面向维护者的进度汇报、调试日记或实验流水账口吻。

## 5. 术语对照表

| 英文 | 简体中文 | 说明 |
|---|---|---|
| user guide | 用户指南 | 面向普通用户的任务导向指南（`user-guide.md`） |
| Function Explanation Layer | 函数说明层 | 导出符号与非平凡声明上的结构化文档注释规范 |
| Samsung DeX Desktop | Samsung DeX 桌面 | 原生三星 DeX 完整桌面工作区 |
| Android desktop mode | Android 桌面模式 | 非 DeX 设备上的虚拟显示桌面回退方案，绝不称作 DeX |
| Android Phone Mirroring / Phone screen | Android 手机镜像 / 手机屏幕 | 手机主屏幕（`Display 0`）投屏与操控 |
| Independent App Windows / App window | 独立应用窗口 / 应用窗口 | 基于虚拟显示的每应用独立无边框 Windows 原生窗口 |
| Apps (launcher) | 应用（应用库） | 支持搜索、收藏、最近使用与桌面快捷方式的主窗口应用库 |
| Quick panel / flyout | 快捷面板 / 浮窗 | Windows 系统托盘图标单击弹出的原生浮窗 |
| navigation island / icon rail / side rail | 导航岛 / 折叠图标栏 / 侧边导航栏 | 桌面外壳导航布局组件（`MyGo-UI`） |
| Virtual Display | 虚拟显示 | Android `DisplayManager` / `scrcpy --new-display` 虚拟屏幕 |
| Display group | 显示组 | 实际的 `DisplayInfo.displayGroupId`，独立于请求标志位进行校验 |
| Power group | 电源组 | 拥有独立唤醒状态的 Android `PowerGroup` |
| Virtual device | 虚拟设备 | Android `VirtualDeviceManager` 中关联隔离显示的虚拟设备实例 |
| Isolated display | 隔离显示 | 经校验绑定虚拟设备且拥有独立显示组（`DisplayGroup > 0`）的虚拟显示 |
| Interactive window | 亮屏窗口 | 要求手机保持亮屏且已解锁的应用窗口模式 |
| Screen-off access | 息屏使用权限 | 在符合条件的 Android 14+ 手机上随伴侣配对核码一并确认的权限 |
| Simulated Display | 模拟显示 | Android `overlay_display_devices` 显示机制 |
| Native DeX Loopback | 原生 DeX 回环 | 免 Root 的 `SemWifiDisplayConfig` `127.0.0.1:7236` 激活路径 |
| DeX Truth Verification | DeX 真伪校验 | 校验真实 Samsung DeX 与 Android 桌面模式兼容回退 |
| Miracast Sink | Miracast 接收端 | Wi-Fi Direct + RTSP + RTP/MPEG-TS + UIBC 接收链路（全平台已停用） |
| Android Companion / Companion APK | Android 伴侣（Companion）/ 伴侣 APK | 同仓构建的可选 ARM64 Android 协同端应用 |
| Enhanced mode | 增强协同 | 经伴侣桥接常驻 UID 2000 守护进程、无需保持无线调试开启的工作模式 |
| Enhance Wi-Fi security | 增强 Wi-Fi 安全性 | 确认伴侣具备独立路由且无线任务空闲后自动关闭无线调试的可选设置 |
| Companion inbox | 伴侣收件箱 | 用于双向传输最大 16 MiB 文件的应用私有存储区 |
| Shared folder | 共享文件夹 | 用户通过 Android 系统存储访问框架（SAF）选择器指定的只读目录 |
| Resumable upload | 断点续传 | 从手机已确认接收的最后字节偏移处继续分片上传 |
| Inline reply | 内联回复 | 通过 Android 通知的 `RemoteInput` 动作直接回复消息 |
| Desktop shortcut | 桌面快捷方式 | 绑定单台已记住手机与单个应用的 Windows `.lnk` 快捷方式 |
| Cross-network | 跨网络 | 设置中内置的用户态（`no_tun`）EasyTier 网络 |
| Direct / Relayed | 直连 / 中继 | 跨网络对端采用点对点直连还是经服务器中继 |
| Android on this PC | 电脑上的 Android | 可选按需下载托管的无头 Android 16 虚拟机（`internal/vm`） |
| Android emulator | Android 模拟器 | 经 ADB 发现的外部模拟器设备（`emulator-*`） |
| Local assistant | 本机助手 | 默认关闭、仅绑定 `127.0.0.1` 的限时令牌与审批卡片 MCP 服务 |
| Lease Ledger | 租约账本 | 崩溃安全的 `leases.json` 虚拟显示与端口转发追踪记录 |
| Self-Check Diagnostics | 主机自检诊断 | 被动检测处理器架构、Media Foundation 硬解、Wi-Fi Direct 与 ADB 状态 |
| Negotiated Resolution | 实际协商分辨率 | 编解码器实际协商传输的画面尺寸 |
| Measured FPS | 实测帧率 | 实际解码并呈现的帧率（静止画面无新帧时真实归零） |
| Zero-Allocation NV12 Ring | 零分配 NV12 环形缓冲 | 直连 Direct3D 11 `ui.Bitmap.UpdateYUV` 的可复用双缓冲平面 |
| Protocol Replay Fixture | 协议回放样本 | 不含真实画面与序列号的离线合成 H.264 测试流 |
| Mouse Mode / Touch Mode | 鼠标模式 / 触控模式 | `PointerIDMouse` 桌面悬停/左右键/滚轮模式与 `PointerIDGenericFinger` 触控模式 |
| Chromeless App Window | 无系统边框独立应用窗口 | 通过 `vd_system_decorations=false` 启动的应用窗口 |
| Bounded Back / predictive back | 有限返回 / 预测式返回 | 结合 Android 预测式返回状态检测、到达应用主界面自动停住防黑屏的返回控制 |
| Fragmented MP4 Recording | 分片 MP4 直存录屏 | 零重编码将 H.264 Annex-B 封装为分片 `.mp4` 文件 |
| Background Standby / on-demand standby | 后台待机 / 按需待机 | 以静默通知保持可连接的 `connectedDevice` 前台服务及事件驱动被动入站待命 |
| Computer connected | 电脑已连接 | 有已认证的伴侣会话，或电脑最近成功查询过状态 |
| Unrestricted (battery usage) | 不受限制 | 允许应用在锁屏息屏后台持续运行的 Android 电池设置 |
| Activity Lease | 活动租约 | 按引用计数的助手活动，或对 Android 唤醒锁与 Wi-Fi 锁的限时请求 |
| Endpoint snapshot | 端点快照 | 整体替换的连接地址列表（显式空列表 `[]` 撤回原有地址） |
| Idle grace period | 空闲宽限期 | 活动结束至暂停后台组网之间的等待时间 |
| Headless recovery | 无界面恢复 | 在不打开 Activity 的情况下恢复已保存的服务 |
| Notification subscription | 通知订阅 | 用户手动开启、仅在当前会话接收通知变化的机制 |
| trust anchor / peer credentials | 信任锚点 / 对端凭据 | 固定证书 / 签名白名单根身份及经内核校验的本地 IPC 调用方身份（`SID` / `SO_PEERCRED`） |
| annotated tag | 附注标签 | 由 `release.yml` 预检核验的 `vX.Y.Z` Git 附注标签 |
| Delay-Load | 延迟加载 | 仅在首次调用符号时才解析加载的 DLL 导入项（如 `packet.dll`） |
| Remembered phones | 记住的手机 | 持久化保存在 `devices.json` 中的已配对/已知手机记录 |
| Reload apps | 重新获取应用 | 应用库中重新拉取本地化应用名称与高清图标的操作 |
| App Network Assistant | App 组网助手 | EasyTier MyGo `mygo-netbridge/v1` 共享覆盖网服务（`locales/zh-Hans.json` 界面简称为 `组网助手`） |
| Trusted Wi-Fi | 受信任的 Wi-Fi | 用户选定的 Wi-Fi，助手在此暂停匹配的组网网络 |
| NodeID | 节点 ID / NodeID | 基于 MyGo-Network 派生的统一 4×4（16 位十六进制）设备标识 |
| Managed by EasyTier MyGo | 已由组网助手接管 | `arbitrator` 自动暂停重复内置 EasyTier 网络时展示的状态徽章 |
| Non-VPN coexistence | 非 VPN 共存模式 | Android 用户态下经 `ListenInbound` 转发虚拟流且不占用系统 VPN 槽位的运行模式 |

## 6. 审校清单

- `go run ./tools/checkdocs` 检查通过（文件列表、标题数量与层级、表格行数及围栏代码块完全一致）。
- 术语与本对照表保持一致，中文行文自然通顺。
- 文档内部的文件链接与章节锚点均指向 `doc/zh-cn/` 下对应的中文文档与标题。
