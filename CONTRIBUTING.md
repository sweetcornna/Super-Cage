# 为 Super Cage 做贡献

欢迎提交复现步骤、改进使用手册或修补代码。先读[社区行为准则](CODE_OF_CONDUCT.md)。如果你发现隔离绕过、权限越界或凭据泄漏，请直接按[安全政策](SECURITY.md)私下报告。

## 提交 Issue

先[搜索已有讨论](https://github.com/sweetcornna/Super-Cage/issues)，再[选择表单](https://github.com/sweetcornna/Super-Cage/issues/new/choose)。仓库里的 [Issue 模板](.github/ISSUE_TEMPLATE/)分为问题反馈、功能建议、文档问题和使用咨询。

- **故障**　附版本或提交号、安装来源、主机和客机的系统与架构。写清从哪个界面开始、预期发生什么、实际看到什么。涉及联网时注明失败在导入、验证出口还是环境检查阶段。
- **功能或文档**　描述要完成的任务、卡住的步骤和希望得到的结果。界面或手册问题请附具体入口或章节链接。
- **安全漏洞**　使用仓库的 **Security → Report a vulnerability**。若入口未启用，按 [SECURITY.md](SECURITY.md) 联系维护者。公开反馈与群聊中都不要贴真实订阅、私钥、令牌、配对码或未脱敏的诊断包。

## 项目架构速览

追踪一次“应用代理”操作，可以从 [UI](ui/src/proxy-settings.jsx) 进入[工作台接口](internal/workbench/proxy.go)，再看代理核心、出口规则和客机联网授权各自做了什么。

| 路径 | 从这里找什么 |
| --- | --- |
| [`cmd/`](cmd/) | `cage` 主程序、`cage-attach` 终端接续、`cage-tenant` 多租户网关等可执行入口 |
| [`internal/workbench/`](internal/workbench/) | 工作台 HTTP 接口、项目和会话、环境启停、代理应用与联网复检 |
| [`internal/cage/`](internal/cage/) | 客机配置、运行时与[出站控制](internal/cage/gate.go) |
| [`internal/managedproxy/`](internal/managedproxy/) | 订阅解析、节点与链路保存、Mihomo 配置和进程管理 |
| [`internal/exitpolicy/`](internal/exitpolicy/) | 出口 IP 与地区判定、中国大陆网段检查、静态和动态 IP 规则 |
| [`internal/tenant/`](internal/tenant/) | 门户认证、工作区路由、Incus 实例、配额和空闲回收 |
| [`ui/`](ui/) | React 工作台、[手机界面](ui/src/mobile-cli/)和[多租户门户](ui/tenant/) |
| [`desktop/`](desktop/) | macOS、Windows、Linux 原生窗口、输入与系统集成 |
| [`mobile/`](mobile/) | iOS、Android 客户端和配对接入，构建见[手机端说明](mobile/README.md) |
| [`scripts/`](scripts/) | 构建、客机安装、仓库检查、签名与发布 |
| [`third_party/`](third_party/) | 通过 [go.mod](go.mod) 本地替换的 Lima、sshocker、SFTP 与网络依赖。修改时说明上游来源、差异及许可影响 |

## 开发环境与前置依赖

从 fork 检出代码后，在仓库根目录运行命令。准备 Git、Make 和 Bash，保持仓库约定的 LF 换行。

- 主模块需要 **Go 1.26.10+**，[`tools/tailnet`](tools/tailnet/go.mod) 需要 **Go 1.27.3+**。要生成完整客机资源，建议直接使用后者。
- 使用 **Node.js 24** 和随附的 npm。执行 `npm ci --prefix ui` 安装锁定的依赖。工作台开发和构建还需 [uv](https://docs.astral.sh/uv/) 运行 noVNC 补丁脚本。
- 只改文档可直接做下方的仓库检查。开发工作台可运行 `npm --prefix ui run dev`，涉及后端或虚拟机时再构建对应平台的应用。

| 平台 | 本机准备 |
| --- | --- |
| macOS | Apple Silicon、macOS 14+、Xcode 和命令行工具。`bash scripts/build-app.sh` 生成 `_output/Super Cage.app`。 |
| Linux | x86-64，安装 C 编译器、`pkg-config`、`libgtk-3-dev`、`libwebkit2gtk-4.1-dev`、`libjson-glib-dev`。运行 `make cage-linux`。本机客机另需 [KVM 和 QEMU](docs/linux.md#安装前准备)，打包环境见 [Linux 构建工作流](.github/workflows/linux-build.yml)。 |
| Windows | x64、PowerShell 7、[.NET SDK 10.0.404](global.json)、WebView2、7-Zip、MSYS2 UCRT64。打包另需 NSIS。按 [Windows 源码构建](docs/windows.md#windows-源码构建)准备依赖，在 PowerShell 运行 `./scripts/build-windows.ps1`。 |

## 分支与提交规范

从最新的 `main` 创建主题分支，例如 `git switch -c fix/proxy-refresh`。功能、修复、性能、文档和重构分别用 `feat/<topic>`、`fix/<topic>`、`perf/<topic>`、`docs/<topic>`、`refactor/<topic>`。`release-<ver>` 由[发布脚本](docs/releasing.md)创建。

提交标题遵循 [Conventional Commits](https://www.conventionalcommits.org/zh-hans/v1.0.0/)，用范围标明受影响的模块，用一句话说明结果。

| 格式 | 示例 |
| --- | --- |
| `feat(scope): ...` | `feat(proxy): 支持按订阅选择低延迟节点` |
| `fix(scope): ...` | `fix(mobile): 创建会话失败后保留附件` |
| `perf(scope): ...` | `perf(workbench): 减少长会话的重复读取` |
| `docs(scope): ...` | `docs(guide): 说明出口检查失败后的操作` |
| `refactor(scope): ...` | `refactor(tenant): 提取工作区配额计算` |
| `test(scope): ...` | `test(exitpolicy): 覆盖地区未知的出口` |
| `chore(scope): ...` | `chore(release): 更新打包依赖` |

在提交正文或 PR 描述中用 `Closes #123` 表示合并后应关闭该问题，仅关联时写 `Refs #123`。不兼容改动用 `!` 或 `BREAKING CHANGE:` 标明，写出受影响的版本及迁移办法。

## 工程与安全红线

1. **客机业务外网默认关闭。** 不得绕过出站控制（egress gate），不得在代理或 DNS 失败时静默改为主机直连。缺少关键证据时不得发放或延长联网授权。中国大陆出口和无法确认地区的出口都不得放行，静态 IP 和“不限地区”也不例外。改网络路径时同时核对[暂停、恢复和出口变化](docs/guide/network.md#暂停恢复和网络切换)。
2. **保护凭据和租户边界。** 日志、错误、界面回显和截图不得泄漏代理密码、订阅地址、私钥、会话令牌等。用占位数据复现，确认跨账号无法读到其他工作区或未共享的宿主文件。
3. **保持改动精简。** 每个缺陷修复都补一个能复现原问题的回归测试，说明修复前后结果。性能优化给出相同机器、输入和命令下的前后数据，注明波动与代价。没有可测收益时避免增加缓存、依赖或分支。
4. **兼顾各平台。** Go 改动须通过 `make check-linux` 和 `make check-windows`，平台专有路径还需说明实际运行情况。保持仓库文件与版本检查通过。不要把本地诊断、生成物或签名材料提交进仓库。
5. **保留兼容性检查。** 普通 PR 不改 `VERSION`。版本 PR 由 `release.sh prepare` 同步版本文件，再运行 `make test-version-tripwires`。若旧控制器兼容期已到，在同一 PR 移除临时兼容路径，或说明保留理由并明确下一次移除版本，不要跳过检查。

## 本地自检清单

按影响范围选用下列命令。仓库检查读取 Git 已跟踪的文件，新文件暂存后再运行。

```sh
node scripts/check-repository-files.mjs
node scripts/check-version.mjs
node --test scripts/release-version.test.mjs scripts/release/release-tool.test.mjs
```

工作台与门户分别验证。门户的两项测试不启动浏览器。

```sh
npm ci --prefix ui
npm --prefix ui run lint
npm --prefix ui test
npm --prefix ui run build
node --test ui/tenant/app.test.mjs ui/tenant/mock-integration.test.mjs
```

Go 检查需要先生成嵌入资源。`make cage-ui` 已包含安装依赖和前端构建，刚完成上面步骤时只需 `make assets tailnet-assets`。

```sh
make cage-ui assets tailnet-assets
make test-fast
make check-linux
make check-windows
```

- `make test-fast` 包含版本兼容性检查，跳过 `internal/cage` 和 `internal/workbench` 的常规测试。涉及这两个包时，在具备所需客机和命令行工具的环境运行 `make test-go` 或对应的定向测试。
- 涉及并发或网络切换，在支持竞态检测的主机上针对相关包运行 `go test -race`。例如 `go test -race ./internal/managedproxy ./internal/exitpolicy`，也可用 `go test -race ./internal/workbench -run TestProxySelectionKeepsExitBindingsWithTheirNodes` 单独验证切换出口。
- Linux 检查面向 amd64。Windows 检查分别以 `GOOS=windows GOARCH=amd64` 和 `GOOS=windows GOARCH=arm64` 执行 `go vet`。请将静态检查、目标系统实测和正式安装包支持范围分开记录。

## Pull Request 与 Review

1. 向 `main` 提交聚焦一个问题的小 PR。按 [PR 模板](.github/PULL_REQUEST_TEMPLATE.md)说明症状、改动、影响平台和关联 Issue。界面变化附脱敏截图，性能改动附测量方法与结果。
2. 用户或运维能感知的改动，在 [CHANGELOG.md](CHANGELOG.md#unreleased) 的 `[Unreleased]` 下按类别补一条，注明平台、影响和升级动作。仅整理内部代码、测试或文档时，在 PR 中解释为何无需条目。请按[发布分类](.github/release.yml)选择相应的 PR 标签。
3. 写明命令、结果、失败或跳过项和未验证平台。例如“在 Linux amd64 上复现并通过回归测试，Windows 两种架构通过 vet，未在 Windows 真机安装或启动客机”。模拟器、网页和真机分别列出。
4. Review 时核对回归证据、安全边界、跨平台影响、兼容与升级说明。修改后列出复验结果。若 CI 失败，说明失败项与本次改动的关系。

[ci.yml](.github/workflows/ci.yml) 在面向 `main` 的 PR 和 `main` 推送时运行，汇总为 **Main PR CI**。它在 Linux 上检查仓库、脚本和工作流，跑 UI、门户与 Go 快速测试，构建 Linux 后端，检查 Linux / Windows 代码，并单独测试 `tools/tailnet`。

[full-tests.yml](.github/workflows/full-tests.yml) 需要在 Actions 手动触发，覆盖 macOS、Windows、Linux 的平台构建与测试，不会发布。改原生应用或安装器时可请维护者运行，另附目标系统的安装、升级或使用记录。
