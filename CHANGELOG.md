# Super Cage 更新日志

这里记录影响使用、部署和升级的改动。格式参考 [Keep a Changelog 1.1.0](https://keepachangelog.com/en/1.1.0/)，版本采用[语义化版本 2.0.0](https://semver.org/lang/zh-CN/)。当前处于 `0.x` 开发阶段，升级前请留意兼容性和客机组件要求。

日期取自 [GitHub Releases](https://github.com/sweetcornna/Super-Cage/releases) 的公开发布时间（UTC）。点击版本号查看完整代码差异，点击发布说明查看安装包、校验文件和更多细节。早于 0.1.35 的记录见[历次发布](https://github.com/sweetcornna/Super-Cage/releases)。

## [Unreleased]

<!-- 后续面向用户的改动请按分类记录在此处，发布时归档至对应版本节。 -->

## [0.1.43] - 2026-12-29

[发布说明与下载](https://github.com/sweetcornna/Super-Cage/releases/tag/v0.1.43)

### 修复 (Fixed)

- Linux 客机使用自定义用户名时，更新环境组件后新建 Claude 或 Codex 终端不再因为路由检查误改脚本变量而报 HTTP 400（[#85](https://github.com/sweetcornna/Super-Cage/issues/85)、[#86](https://github.com/sweetcornna/Super-Cage/pull/86)）。
- 桌面工作台会跟随终端和智能体更新标题，保留手动命名。Linux 客机中，同一会话的 Herdr 终端和 Claude 条目合并显示，重启后也能识别已结束的会话（[#83](https://github.com/sweetcornna/Super-Cage/pull/83)）。

### 性能优化 (Performance)

- Windows 主机检查客机出站连接时，改为直接读取主机 IP 地址表，减少反复查询网卡 DNS 和 DHCP 配置造成的 CPU 开销。出站规则不变（[#84](https://github.com/sweetcornna/Super-Cage/pull/84)）。

### 升级注意 (Upgrade Notes)

- 升级桌面端后，请给每个 Linux 客机执行一次「更新环境组件」，再重新打开工作台。Windows 主机还需重启虚拟机，才能使用新的地址检查。无需迁移配置。
- 已在 macOS 上复现并验证路由检查修复，Linux、Windows 构建及静态检查见 [CI](https://github.com/sweetcornna/Super-Cage/actions/runs/52443725369)。未在一台机器上覆盖所有主机与客机组合。

## [0.1.42] - 2026-12-22

[发布说明与下载](https://github.com/sweetcornna/Super-Cage/releases/tag/v0.1.42)

### 修复 (Fixed)

- 出口屏蔽 IP 归属地查询网站时，改由 Cloudflare 确认出口的国家和时区，不再因此无法联网；出口 IP 检测增加第三家服务。查询仍全部经过所选代理。出口规则选择「同一州／省」或「同一城市」时不适用（[#73](https://github.com/sweetcornna/Super-Cage/issues/73)）。

### 破坏性变更与升级注意 (Breaking / Upgrade Notes)

- 从 0.1.41 升级无需更新客机组件，也无需迁移配置。从 0.1.40 或更早版本升级，仍需按 0.1.41 的说明点击「更新环境组件」。

## [0.1.41] - 2026-12-22

[发布说明与下载](https://github.com/sweetcornna/Super-Cage/releases/tag/v0.1.41)

### 变更 (Changed)

- 侧栏只保留工作台、浏览器、账号管理和已启用的集成，其余入口收进可展开的「更多」；首页环境就绪后收成一行，不再重复项目列表与状态文字。
- 设置分为五组。Orca Server、T3 Code、Magpie、Herdr 与原应用会话恢复合并到「设置 → 集成」，不常用的选项收进「高级设置」；Agent CLI 页不再重复列出已安装的程序。

### 修复 (Fixed)

- Linux 客机可以通过内置 Tailscale 连接电脑和手机上的 Orca。更新环境组件后，在「设置 → 集成 → Orca Server → 高级设置」选择「Tailscale 私有网络」并重新配对（[#77](https://github.com/sweetcornna/Super-Cage/pull/77)）。
- Linux 客机自动分配 Orca 本机隧道端口时避开客机端口，不再与虚拟机的自动转发冲突；已有的配对和隧道地址保持不变，仍遇到端口占用时可在 Orca Server 的高级设置中指定另一个空闲端口。Windows 主机恢复 SSH 本地通道就绪检测（[#77](https://github.com/sweetcornna/Super-Cage/pull/77)）。
- 在已共享的父项目下打开子项目时，不再修改当前用户已有目录的所有权，避免共享挂载失败（[#77](https://github.com/sweetcornna/Super-Cage/pull/77)）。

### 性能优化 (Performance)

- 工作台首次加载的资源减少约 28%（gzip 后 364 KB 降至 262 KB），账号管理、初始化向导、集成设置和插画改为用到时再加载。

### 破坏性变更与升级注意 (Breaking / Upgrade Notes)

- 客机组件：需要更新。升级后按提示点击「更新环境组件」，完成后才能通过内置 Tailscale 连接 Orca。
- Orca Server 选择「Tailscale 私有网络」时，电脑也直接连接客机的私网地址，不再经过本机隧道。电脑和手机都要加入同一私网，并重新配对。
- Claude Desktop、Claude Science、Tailscale、虚拟机、SSH、设备和本机终端移到侧栏「更多」；原「设置 → Orca Server」「设置 → T3 Code」和 Agent CLI 页中的 Magpie、Herdr 移到「设置 → 集成」。

## [0.1.40] - 2026-12-18

[发布说明与下载](https://github.com/sweetcornna/Super-Cage/releases/tag/v0.1.40)

### 新增 (Added)

- 支持在网络与代理中选择「整份最低延迟」，让内置 Mihomo 核心在一份订阅或全部来源中按延迟自动选择出口（`url-test`），支持桌面与手机端选择、实时展示当前优选节点及免重启重新优选；链式代理中转跳同步支持整份订阅或自选节点池自动切换（最低延迟 / 断线顺延），同时固定最终出口。[配置方法](docs/guide/network.md#整份最低延迟) · [#74](https://github.com/sweetcornna/Super-Cage/issues/74)

### 变更 (Changed)

- 反馈问题或提出建议时，可直接选择 iOS 或 Android；涉及安全漏洞时，Issue 选择页会引导私下报告。
- 新增开源协作与版本发布规范（`CONTRIBUTING.md`、`CODE_OF_CONDUCT.md`、`CHANGELOG.md`、PR 与 Release Notes 模板）。

### 修复 (Fixed)

- Windows 环境就绪后，打开会话或新建终端遇到其他操作占用时会排队等待并支持请求取消，消除反复出现的「环境正在执行其他操作」409 错误。[#71](https://github.com/sweetcornna/Super-Cage/issues/71)
- 修复多处前后端状态与生命周期问题：门户与工作台乱序响应覆盖、终端重连与 Windows 标题反斜杠误判配额、CLI/Codex 历史边界截断与符号链接越界、手机附件重发丢草稿及排队上传取消不即时释放名额。
- 修复 macOS/Windows/Linux 桌面应用、Android/iOS 客户端及安装脚本的更新回滚、死锁、左右修饰键识别、扫码过期回调与重复截图问题。

### 性能优化 (Performance)

- 工作台状态刷新只读取一次项目授权列表，手机会话列表与桌面标签合并消除 O(N²) 重复遍历；PTY 输出复用缓冲区，环境变量解析、日志脱敏、文件探测与大陆网段二分查找大幅降低内存分配与耗时。
- 代理控制接口复用本地私有套接字连接，Windows 浏览器静态画面不再反复生成重复截图。

### 安全 (Security)

- 加强联网授权与当前环境配置/客机身份的核对，停止控制服务后迟到的检查结果无法重新放行外网，DNS 应答绑定完整问题段与报文长度。
- 收紧私有凭据与更新下载的句柄校验和原子发布，额外卷挂载补全凭据目录防护，加固文件挂载/剪贴板归档防目录替换、归档路径校验、门户更新权限及客机/主机诊断日志脱敏边界；macOS 试用客机密码不再经剪贴板同步外泄。

### 破坏性变更与升级注意 (Breaking / Upgrade Notes)

- 本版包含客机诊断日志脱敏脚本（`cage-log-run`）加固，升级后如提示「更新环境组件」，请按应用内提示完成更新。
- 验证覆盖 macOS arm64 全量 Go/UI/门户/Python/Node/真实 Mihomo 集成与 Linux Debian 容器 WebKit 实机冒烟，以及 Linux/Windows 跨平台静态检查与 Windows C# 333 项单元测试；未在 Windows 真机桌面/安装器或 iOS/Android 真机上实测。

## [0.1.39] - 2026-12-12

[发布说明与下载](https://github.com/sweetcornna/Super-Cage/releases/tag/v0.1.39) · [#72](https://github.com/sweetcornna/Super-Cage/pull/72)

### 修复 (Fixed)

- 手机批量上传会排队，取消后释放名额。同秒上传的同名附件可分别保存，切换项目时目录和附件不再串到其他项目。
- 手机创建会话失败后保留输入和附件。只加载部分会话历史时会提示截断，长文本预览不再截断半个汉字。
- 修复归档确认时选中项错位、SSH 正常退出后偶尔遗留终端，以及复制路径末尾带斜线的文件夹失败的问题。

### 性能优化 (Performance)

- 加快 Claude 和 Codex 长会话的读取，减少整理项目、会话与大目录时的重复计算。

### 破坏性变更与升级注意 (Breaking / Upgrade Notes)

- 如提示“更新环境组件”，请按提示完成。[本轮验证](https://github.com/sweetcornna/Super-Cage/blob/v0.1.39/STATUS.md)覆盖 Linux amd64、浏览器和 Windows 静态检查，未在 Windows、macOS 或手机真机上复验。

## [0.1.38] - 2026-12-07

[发布说明与下载](https://github.com/sweetcornna/Super-Cage/releases/tag/v0.1.38)

### 修复 (Fixed)

- 修复 Claude 额度手动刷新提示成功却仍显示旧读数，以及客机繁忙时查询超时的问题。[#63](https://github.com/sweetcornna/Super-Cage/issues/63) · [#68](https://github.com/sweetcornna/Super-Cage/pull/68)
- 修复 Android 手机配对后工作台黑屏的问题。[#40](https://github.com/sweetcornna/Super-Cage/issues/40) · [#69](https://github.com/sweetcornna/Super-Cage/pull/69)

### 性能优化 (Performance)

- Android 配对扫码改用最高 1080p 预览和后台识别，电脑端二维码缩放更清晰。扫码速度经过离线测量和模拟器验证，未在一加 13 真机复测。

### 破坏性变更与升级注意 (Breaking / Upgrade Notes)

- 升级后请按提示点击“更新环境组件”。完成前无法查询订阅额度。

## [0.1.37] - 2026-12-07

[发布说明与下载](https://github.com/sweetcornna/Super-Cage/releases/tag/v0.1.37) · [#66](https://github.com/sweetcornna/Super-Cage/pull/66)

### 变更 (Changed)

- 桌面版自动分配资源时，默认把主机一半的内存和 CPU 分给客机，给主机应用留出余量。下次启动环境时生效，手动设置和可选范围保持不变。

### 性能优化 (Performance)

- 客机按需分步增加内存，回收时参考最近五分钟的峰值，减少连续构建时的频繁调整。已用模拟负载验证，尚未在真机测量卡顿和换页。

## [0.1.36] - 2026-12-04

[发布说明与下载](https://github.com/sweetcornna/Super-Cage/releases/tag/v0.1.36) · [#64](https://github.com/sweetcornna/Super-Cage/pull/64)

### 变更 (Changed)

- Windows 10 主机最低版本从 22H2 降至 1809。运行原生 Windows 11 客机仍需 Windows 11 和完整 Hyper-V。

### 修复 (Fixed)

- 修复在客机浏览器登录 Google 时提示“此浏览器或应用可能不安全”的问题。
- 修复 Windows 终端输入中文时丢字、远程视图切回后失焦和微软拼音全半角设置被更改等问题。

### 破坏性变更与升级注意 (Breaking / Upgrade Notes)

- 按提示更新环境组件，浏览器登录修复才会生效。Windows 10 1809–1909 上的虚拟机启动和微软拼音完整输入流程仍待真机确认。

## [0.1.35] - 2026-12-01

[发布说明与下载](https://github.com/sweetcornna/Super-Cage/releases/tag/v0.1.35)

### 新增 (Added)

- Windows 版支持在应用内下载并安装后续版本。[#61](https://github.com/sweetcornna/Super-Cage/pull/61)

### 修复 (Fixed)

- Windows 安装和卸载时会请求空闲后台服务退出。仍有环境在工作时会提示具体原因，处理后可重试。[#60](https://github.com/sweetcornna/Super-Cage/pull/60)

### 安全 (Security)

- Windows 更新器校验安装包签名和项目固定公钥。自签证书不会加入系统信任库，手动下载时 SmartScreen 仍可能提示未知发布者。

### 破坏性变更与升级注意 (Breaking / Upgrade Notes)

- 从 Windows 0.1.34 或更早版本升级，需先手动下载安装一次。本版用测试程序验证了更新流程，尚未实测正式应用跨版本更新或虚拟机运行中的更新。

[Unreleased]: https://github.com/sweetcornna/Super-Cage/compare/v0.1.43...HEAD
[0.1.43]: https://github.com/sweetcornna/Super-Cage/compare/v0.1.42...v0.1.43
[0.1.42]: https://github.com/sweetcornna/Super-Cage/compare/v0.1.41...v0.1.42
[0.1.41]: https://github.com/sweetcornna/Super-Cage/compare/v0.1.40...v0.1.41
[0.1.40]: https://github.com/sweetcornna/Super-Cage/compare/v0.1.39...v0.1.40
[0.1.39]: https://github.com/sweetcornna/Super-Cage/compare/v0.1.38...v0.1.39
[0.1.38]: https://github.com/sweetcornna/Super-Cage/compare/v0.1.37...v0.1.38
[0.1.37]: https://github.com/sweetcornna/Super-Cage/compare/v0.1.36...v0.1.37
[0.1.36]: https://github.com/sweetcornna/Super-Cage/compare/v0.1.35...v0.1.36
[0.1.35]: https://github.com/sweetcornna/Super-Cage/compare/v0.1.34...v0.1.35
