# 发布 Super Cage

先在版本 PR 中核对改动与升级要求。合并后从同一提交构建各平台安装包，上传到草稿 Release 核对摘要，最后由维护者手动发布。构建流程只做快速检查，测试覆盖范围见[文末](#不检查什么)。

在 Apple Silicon Mac 上运行 [`scripts/release/release.sh`](../scripts/release/release.sh)。下文的 `X.Y.Z` 代表本次版本号，`A.B.C` 代表上一版。命令参数不带 `v`，Git 标签带 `v`。

## 一次性准备

- 准备 Xcode、Go 1.27.3+、Node.js 24、uv 和已登录的 `gh`。Android 环境见[构建与签名](../mobile/README.md#android-构建与签名)。
- 配置文件 `~/.config/super-cage/release.env`，从 [`scripts/release/release.env.example`](../scripts/release/release.env.example) 复制后 `chmod 600`。文件里写 Developer ID 签名身份、公证用的 App Store Connect API 密钥（.p8 路径、key id、issuer）、Android 密钥库和密码文件的路径。环境变量优先于文件。密码不写进文件，只写保存密码的文件路径。
- Windows 签名（可选）：`release.env` 里写 `CAGE_WINDOWS_KEYSTORE` 和 `CAGE_WINDOWS_PASSWORD_FILE`，并 `brew install osslsigncode makensis sevenzip`。证书是自签的，Windows 和 SmartScreen 都不信任它，只有应用内更新认它：应用里固定了公钥（`desktop/windows/PublisherKeys.cs`，证书见 `packaging/windows/publisher.pem`）。私钥只在发布用的 Mac 上使用，不放进 GitHub，这样 GitHub 账户被盗也签不出应用会接受的更新。丢失私钥后，所有 Windows 用户都要手动安装一次。换私钥时，先用旧私钥发一版同时列出新旧两个公钥的应用。
- 默认分支上要有 GitHub 工作流 `release-build.yml`。它按指定提交构建 Windows 安装器、Linux .deb 和服务器包。Windows 部分依赖缓存里的 QEMU 运行时和对应源码（命中时约 15 分钟，未命中约 30 分钟）；`keep-release-caches.yml` 每 3 天读一次这两份缓存，防止 GitHub 在 7 天无人读取后清掉它们。

## 更新日志与 Release Notes 规范

### 两层记录各写什么

| 记录 | 读者与内容 |
| --- | --- |
| [CHANGELOG.md](../CHANGELOG.md) 与 [GitHub Release Notes](https://github.com/sweetcornna/Super-Cage/releases) | 面向用户和运维。仓库按版本留存改动、升级要求和验证范围，发布页在此基础上补充当次安装、校验和完整对比链接。两处对兼容性、客机组件和已验证平台的说法须一致。 |
| [STATUS.md](../STATUS.md)（可选） | 面向工程复盘。记录基线、机器、输入、各轮测量、诊断过程和未解决的问题。发布说明只提炼对用户有用的结论，保留测量条件，不粘贴原始日志或整轮数据。 |

每条从用户遇到的场景写起，说明受影响的平台、行为变化和要做的操作。按**新增、变更、修复、性能优化、安全、破坏性变更与升级注意**分类，省略空分类。性能结论注明实测或模拟条件。安全条目只写已公开的影响、修复与升级建议，未公开的细节按[安全政策](../SECURITY.md)处理。

在条目旁链接相关 Issue 或 PR。例如，整份订阅优选关联 [#74](https://github.com/sweetcornna/Super-Cage/issues/74)，Windows 环境忙提示关联 [#71](https://github.com/sweetcornna/Super-Cage/issues/71)。先核对实际合入的改动和验证记录，勿将仍在讨论的问题列为已修复。

[GitHub 自动生成说明](https://docs.github.com/en/repositories/releasing-projects-on-github/automatically-generated-release-notes)按 [`.github/release.yml`](../.github/release.yml) 中的 **PR 标签**归组，提交标题里的 `feat`、`fix` 等前缀不会自动变成标签。纯发版准备可标 `release-prep`，无需展示的改动可标 `skip-changelog`。用生成的 PR 列表查漏，再将同一问题的多次提交合成一条。`draft` 读取手写的 `notes.md`，不会调用自动分类。

### 从 Unreleased 到发布草稿

1. **合并日常 PR 时**，把面向用户的条目放到 `## [Unreleased]` 下。注明是否需要“更新环境组件”、更新前会受什么影响、是否需要重启或手动迁移。没有相关操作时在发布说明中明确写“无需更新客机组件”。
2. **`prepare` 自动提交后、推送版本 PR 前**，进入脚本打印的 `release-X.Y.Z` 工作树。脚本只改版本文件、README 和 `docs/` 的版本引用。手动把本次条目移至 `## [X.Y.Z] - YYYY-MM-DD`，按计划公开日（UTC）填写，顶部保留新的 `## [Unreleased]`。更新文末对比链接，将日志改动作为同一版本 PR 的后续提交。

   ```md
   [Unreleased]: https://github.com/sweetcornna/Super-Cage/compare/vX.Y.Z...HEAD
   [X.Y.Z]: https://github.com/sweetcornna/Super-Cage/compare/vA.B.C...vX.Y.Z
   ```

3. **构建完成、首次 `draft` 前**，复制下方模板到本地 `notes.md`。从该版本日志填入改动，逐一核对构建提交、客机组件版本、实际附件与验证记录。注明实测的主机、客机、架构和操作，单列未测平台、真机与升级路径。仅跑过 vet、模拟器或浏览器的，写清各自覆盖的范围。删除空分类和占位符。
4. **审核草稿时**，把网页正文与 `notes.md` 逐项对照，核对安装包名称和对比链接。已有草稿时，再跑 `draft` 只会补传缺失附件，正文需要在草稿页面修改。公开后若 UTC 日期与计划不符，用文档 PR 更正日志日期。

### Release Notes 标准模板

```md
## Super Cage X.Y.Z

<一句话说明谁会受益、最重要的变化和升级前要做的事。>

### 新增
- <平台和使用入口，用户现在能完成什么>（[#编号](https://github.com/sweetcornna/Super-Cage/issues/编号)）

### 变更
- <原有行为、现在的默认行为和生效时机>

### 修复
- <受影响的场景和修复后的结果>（[#编号](https://github.com/sweetcornna/Super-Cage/pull/编号)）

### 性能优化
- <工作负载、实测或模拟条件、前后差异>

### 安全
- <已公开的影响范围和建议操作>

### 破坏性变更与升级注意
- 客机组件：<需要 / 无需更新。如需更新，写明入口、影响和完成标志>
- 兼容性：<受影响的旧版本、手动安装、配置迁移或重启要求>

### 验证范围与未验证平台
- 已验证：<主机与客机版本、架构、真机或模拟器、执行的操作及结果>
- 未验证：<系统、设备、安装或升级路径、已知限制>

### 安装与校验
- <按实际附件写出系统、架构、文件名和签名状态。注明 Windows 自签证书提示等注意事项>
- macOS、Android、Server 和 NoVirt 对照 `SHA256SUMS`，Linux 桌面对照 `SHA256SUMS-linux-desktop.txt`，Windows 桌面对照 `SHA256SUMS-windows-desktop.txt`。
- 在下载目录使用 `shasum -a 256 文件名`（macOS）、`sha256sum 文件名`（Linux）或 `Get-FileHash -Algorithm SHA256 文件名`（PowerShell），与对应文件名旁的摘要核对，一致后再安装。

[完整改动对比](https://github.com/sweetcornna/Super-Cage/compare/vA.B.C...vX.Y.Z)
```

## 步骤

1. **准备版本 PR**　`scripts/release/release.sh prepare X.Y.Z`

   脚本基于 `origin/main` 新建 `release-X.Y.Z` 分支，默认工作树在 `.claude/worktrees/release-X.Y.Z-prepare`。它修改 `scripts/release-version.mjs` 列出的版本文件，以及 README 和 docs 里的下载链接和安装包名，运行 `node scripts/check-version.mjs` 后提交。逐条审阅输出里的 `check` 行，保留有历史意义的旧版本号。按[日志归档步骤](#从-unreleased-到发布草稿)补交 `CHANGELOG.md` 后推送、开 PR。

   版本 PR 的 CI 会运行 `make test-version-tripwires`。如果某条兼容路径到了约定的移除版本，在同一 PR 中移除它，或说明理由并明确延后到哪个版本。审阅最终提交后，用脚本提示的 `gh pr merge --merge --match-head-commit` 命令合并。
2. **构建**　`scripts/release/release.sh build X.Y.Z`
   默认取 `origin/main` 的提交，可用 `--sha` 指定，该提交的 `VERSION` 必须等于版本号。以下几路并行：
   - GitHub：`gh workflow run release-build.yml -f sha=<提交>`，等它结束后下载 `release-windows`、`release-linux`、`release-server` 三个 artifact。
   - Mac：干净 clone 后运行 `build-app.sh`（Developer ID 签名），再用 `scripts/package-macos.sh` 公证并装订 App，制作 DMG，签名后公证并装订 DMG。Mihomo 核心有本地缓存，按固定的 SHA-256 校验后才使用。
   - Windows（配置了 `CAGE_WINDOWS_KEYSTORE` 时）：下载完成后，`scripts/release/sign-windows.mjs` 拆开 GitHub 构建的未签名安装器，逐个文件核对安装器自带的清单，签名 `Cage.exe`、`cage.exe`、`cage-attach.exe`，用该提交的 `Cage.nsi` 重新打包，再签名卸载程序和安装器，得到 `-windows-amd64-setup-signed.exe`，代替未签名的安装器发布。
   - Android（配置了 `CAGE_ANDROID_KEYSTORE` 时）：clone 后运行 `npm ci` 和 `mobile/build.sh android-release`。versionCode 默认取当天 `YYYYMMDD01`，同一天第二次发布用 `--android-code YYYYMMDD02`，它只能增大。

   完成后默认汇总到 `.claude/worktrees/release-X.Y.Z.noindex/assets/`，写三个校验文件，并运行下面的检查。clone 用完即删，加 `--keep-clones` 保留。日志和每步用时在同目录的 `logs/` 下。
3. **草稿**　按[标准模板](#release-notes-标准模板)写好并复核正文，再运行 `scripts/release/release.sh draft X.Y.Z --notes notes.md`。
   在 GitHub 上创建目标为该提交的草稿 Release，只上传三个校验文件列出的文件和校验文件本身。上传后逐个对比 GitHub 给出的 `digest` 与本地 SHA-256，缺少、多出或不一致都会报错。`--dry-run` 只打印要执行的命令。草稿已存在时只补传缺少的文件。
4. **发布**　先在网页上看一遍草稿，再运行 `scripts/release/release.sh publish X.Y.Z`。
   它把草稿设为正式版并标为 latest，然后确认 tag 指向该提交、latest 就是这一版、公开下载的 `SHA256SUMS` 与本地一致。这一步从不自动执行。
5. **本机安装**（可选）　`scripts/release/release.sh install X.Y.Z`
   把 DMG 里的应用装进 `/Applications`，旧版先移到 `.claude/worktrees/app-backups.noindex`。

## build 的其他选项

| 选项 | 作用 |
| --- | --- |
| `--gh-run ID` | 复用已有的工作流运行，不再新启动 |
| `--skip-gh` | 不用 GitHub，只汇总已有的产物并列出缺少的文件 |
| `--local-server` | 在本机打服务器包，GitHub 不可用时使用（约 1–2 分钟） |
| `--no-notarize` | 不向 Apple 提交，用于测试；这样的构建 `draft`、`publish` 和 `install` 都会拒绝 |
| `--android` / `--no-android` | 强制构建或跳过 APK。README 链接了 APK，缺少时链接检查会失败 |
| `--skip-mac` | 复用同一提交已完成的 Mac 产物 |
| `--fresh` | 丢弃另一个提交留下的构建目录 |

`scripts/release/release.sh assemble X.Y.Z` 只重新汇总和检查，不构建。

## 用时

下面是 2026-11-23 在 M 系列 Mac 上的实测，公证部分取自 0.1.17：

| 环节 | 用时 |
| --- | --- |
| Mac 构建 | 约 3 分钟（169–201 秒） |
| 打包 DMG，不公证 | 16 秒 |
| 两次公证加装订 | 约 6 分钟（0.1.17 实测 375 秒） |
| Android | 约 25 秒 |
| 本机打服务器包（`--local-server`） | 约 45 秒 |
| GitHub 工作流 | 约 18 分钟，Windows 最慢；和 Mac 通道同时运行 |
| 下载三个 artifact（约 1.1 GB） | 约 4.5 分钟，在工作流结束后进行 |
| 汇总和全部检查（20 个文件） | 约 10 秒 |
| 草稿上传（约 1.5 GB） | 取决于网络 |

所以一次正式构建约 25 分钟，主要花在 GitHub 工作流和下载上，Mac 通道在等待期间完成。两次测试运行的实测结果：

- `build 0.1.17 --no-notarize --skip-gh --local-server`：从 clone 到检查结束共 3 分 16 秒。
- `build 0.1.17 --no-notarize --gh-run <一次已结束的运行>`：共 6 分 34 秒，汇总出 0.1.17 的全部 20 个文件。

## 检查什么

每项都在一分钟以内：

- 按 [release-tool.mjs](../scripts/release/release-tool.mjs) 核对预期文件与实际产物，QEMU 源码名取自该提交的 `packaging/windows/dependencies.json`。
- 三个校验文件逐一通过 `shasum -c`。
- `release-metadata.json`、`linux-desktop-build-metadata.json`、`windows-desktop-build-metadata.json` 的 `version` 与 `commitSha` 都等于本次版本和提交。
- Mihomo 源码包只上传一份，Mac、Linux、Windows 三份构建副本都必须与固定的 SHA-256 逐字节相同。
- DMG：`scripts/verify-macos-release.sh` 检查签名、公证票据、Gatekeeper、版本和 macOS 客机源码；`scripts/release/check-dmg.sh` 检查已发布版本的应用内更新对镜像的要求，包括 bundle id、可执行文件名、团队、条目数和大小上限、嵌套组件签名以及 arm64。
- 服务器包和 NoVirt 包：没有 `._` 文件，没有 macOS 扩展属性；`cage-tenant` 记录的 `vcs.revision` 等于该提交且 `vcs.modified=false`。
- .deb 的结构有效；Windows 安装器小于 512 MiB。
- APK 的包名、版本、arm64-v8a、签名证书指纹和对齐。
- 该提交的 README 和 docs 里指向这一版的下载链接和安装包名，都是实际汇总出的文件。

## 不检查什么

- 不跑 Go、UI、浏览器的测试套件，也不做安装测试（.deb 安装、Windows 安装、手机模拟器）。
- [PR 检查](../.github/workflows/ci.yml)只跑快速子集。`internal/workbench`、`internal/cage` 的常规测试和浏览器冒烟测试需按改动单独运行，见[本地自检清单](../CONTRIBUTING.md#本地自检清单)。[三平台构建与测试](../.github/workflows/full-tests.yml)需要手动触发，发布前按实际运行结果填写验证范围。
- 不验证已发布版本能否通过应用内更新拿到新版，也不把服务器包的文件列表与上一版对比。需要时手动做。
- 签名后的 Windows 安装器只核对签名、清单和大小，不在 Windows 上安装。GitHub 上构建的安装器（文件名带 `-unsigned`）只检查名称和大小。没有配置 Windows 私钥时，README 指向的 `-signed` 安装器不存在，链接检查会失败。
- iOS 和 TestFlight 不在这个流程里。
