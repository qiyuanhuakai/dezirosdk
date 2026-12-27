# DezirClip 从双桌面过渡到 MyGo Native

[v0.3.3 已发布](https://github.com/qiyuanhuakai/dezirclip/releases/tag/v0.3.3)，这是最后一版 Tauri。后续桌面只保留 MyGo Native。套件已核对 [v0.4.0-rc.1](https://github.com/qiyuanhuakai/dezirclip/releases/tag/v0.4.0-rc.1)、[v0.4.0-rc.2](https://github.com/qiyuanhuakai/dezirclip/releases/tag/v0.4.0-rc.2) 和 [v0.4.0-rc.3](https://github.com/qiyuanhuakai/dezirclip/releases/tag/v0.4.0-rc.3) 的真实预览制品。v0.4.0 正式版仍使用模拟清单。

## 用户迁移路径

在 Windows 或 Linux x64 套件中打开 Starter 的 **DezirClip** 页，即可按版本和平台查看提示。也可以直接用 `.\bin\DeziroStarter.exe -clip` 启动。Linux 使用 `./bin/DeziroStarter -clip`。[查看界面](../preview/migration.png)。Linux 选项仅适用于 AppImage，包管理器安装的版本请通过原渠道更新。此页复用命令行的只读判定，不会自动切换或安装应用。

- **早期 MyGo**　先升级至 v0.3.3。此后读取独立的 `native-stable.json`。在“设置 → 关于”选择预览时才额外查询 `native-preview.json`。本次公开取样中还没有独立的 Native 预览索引。
- **Tauri**　可以保留末版继续用。若要换桌面，先到“设置 → 数据管理”备份到新位置并记下数据目录，关闭旧版自启，从托盘退出。选择系统和处理器相符的 MyGo Native 包，安装后核对历史、附件、受保护内容、标签、快捷键和外观。两个桌面分开运行。
- **数据或权限不符**　先退出新桌面，保留两份数据。使用旧版确认数据路径和系统密钥，避免覆盖导入。核对完成前保留旧版和独立备份。
- **旧 AppImage**　先手动或通过应用内更新换到带更新信息的版本。包管理器安装的 DEB、RPM 和 Arch 包仍由原包管理器维护。

`dz clip` 根据明确输入给建议，不读取个人剪贴板、配置、数据目录或系统密钥。没有修改产品仓库、已安装应用和线上通道。

## 校验一个下载文件

打开迁移向导，按当前版本选择 **Tauri** 或 **MyGo < 0.3.3**，再选择系统和处理器。点 **校验安装包**，在文件选择器中打开刚下载的 v0.3.3 **MyGo** 包。核对结果在窗口底部显示。切换平台或架构会清除上一次结果。已在 MyGo 0.3.3 的用户会看到独立更新通道。

![使用 Windows x64 发布包验签后的迁移页](../preview/migration-verified.png)

命令行也能独立完成同一项检查，无需准备全部附件或相邻的签名文件。Windows x64 示例使用下载目录中的原始文件名。

~~~powershell
.\bin\dz.exe clip --tag v0.3.3 --target windows-amd64-setup `
  --file "$HOME\Downloads\DezirClip-v0.3.3-windows-x64-MyGo-setup.exe"
~~~

`--target` 可用 `windows-{amd64,arm64}-setup`、`linux-{amd64,arm64}-appimage` 或 `darwin-{amd64,arm64}-dmg`，每次选其中一个架构。程序把用户指定的目标与[内置发布记录](../sdk/testdata/clip-v0.3.3)交叉核对。它检查两个通道是否一致，核对签名文件的发布摘要，并从同一次读取中计算 SHA-256 和验证 Minisign。公钥由[固定计划](../sdk/internal/clipplan/plan.go)提供。结果只适用于本次读到的字节。检查不拆解安装器内部架构，不授权安装，也不会发送路径或文件。

| 结果 | 处理方法 |
| --- | --- |
| `OK`，退出码 0 | `expected` 和 `verified` 同时匹配，`minisignVerified=true`。保留备份并按迁移步骤核对数据 |
| `PROOF_MISSING`，退出码 2 | 找不到所选文件，重新选择本地完整包 |
| `TARGET_MISMATCH` 或 `NO_TARGET`，退出码 1 | 核对架构、系统、桌面和原始文件名。重名下载带有 `(1)` 时也会拒绝。不要通过改名强行切换桌面 |
| `SIZE_MISMATCH`、`BAD_SIGNATURE` 或 `DIGEST_MISMATCH`，退出码 1 | 请勿运行。通过[公开发布页](https://github.com/qiyuanhuakai/dezirclip/releases/tag/v0.3.3)重新获取并再次校验 |

## 模拟指定客户端的选择

在套件根目录运行。源码构建后可将 `.\bin\dz.exe` 替换为 `.\build\dz.exe`。

~~~powershell
.\bin\dz.exe clip --tag v0.3.3
.\bin\dz.exe clip --tag v0.4.0 --current v0.3.2 --variant mygo --target windows-amd64-setup
.\bin\dz.exe clip --tag v0.4.0 --current v0.3.3 --variant tauri --target windows-amd64-setup
.\bin\dz.exe clip --tag v0.4.0 --current v0.3.3 --variant mygo --target windows-amd64-setup
.\bin\dz.exe clip --tag v0.4.0-rc.1 --current v0.3.3 --variant mygo --target linux-arm64-appimage
~~~

| 输入 | 预期结果 | 客户端动作 |
| --- | --- | --- |
| 仅 `--tag v0.3.3` | `final-tauri`，6 个 MyGo、4 个 Tauri 入口 | 展示末版矩阵 |
| 已装 Tauri，目标 v0.4.0 | `pending / MANUAL_MIGRATION`，退出码 2 | 提示用户阅读迁移说明，保持现有安装，禁止跨桌面原位覆盖 |
| 已装 MyGo v0.3.2，目标 v0.4.0 | `pending / BRIDGE_REQUIRED`，退出码 2 | 先从 `stable.json` 更新到 `requiredBridge=v0.3.3` |
| 已装 MyGo v0.3.3，目标 v0.4.0 | `mygo-only / same_desktop_only` | 继续核对同一桌面的证据，安装权留给宿主 |
| 仅接受正式版，目标是 RC | `no_change / WAIT_FOR_STABLE` | 不提示安装预发布版 |
| Tauri 冒充 v0.4.0 或 macOS 版 | `deny / TARGET_MISMATCH` | 停止检查并核实宿主报告 |

没有本机元组时只输出版本规划。需要建议时必须一起提供 `--current`、`--variant` 和 `--target`。`--preview` 只影响是否提示预发布版，不能放宽桌面和架构限制。上述模拟结果见 [clip-transition.json](evidence/clip-transition.json)。

## 复核真实 v0.3.3

~~~powershell
.\bin\dz.exe clip --tag v0.3.3 --bridge sdk/testdata/clip-v0.3.3
~~~

这条命令完全离线，使用内置指纹核验[取样计划](../sdk/testdata/clip-v0.3.3/plan.json)、GitHub 快照、候选记录、[双桌面稳定通道](../sdk/testdata/clip-v0.3.3/stable.json)与 [Native 稳定通道](../sdk/testdata/clip-v0.3.3/native-stable.json)。已有 6 个相同的 Native 入口，旧通道还保留 4 个 Tauri 入口。未提供制品时按预期返回 `pending / PROOF_MISSING` 和退出码 2。附加下列命令可用 GitHub CLI 取得固定样本，再进行实物检查。

~~~powershell
node scripts/fetch-fixtures.mjs --clip-final build/clip/v0.3.3
.\bin\dz.exe clip --tag v0.3.3 --bridge sdk/testdata/clip-v0.3.3 `
  --artifacts build/clip/v0.3.3 --report build/clip-v0.3.3.json
~~~

[实测报告](evidence/clip-v0.3.3.json) 覆盖 55 个文件，共 579,646,139 字节。

| 范围 | 检查内容 |
| --- | --- |
| 53 个发布附件 | 52 项候选记录及候选 JSON，核对附件 ID、大小、时间、状态、SHA-256 及来源提交的一致性 |
| 2 份稳定通道 | 旧通道 10 个入口。Native 的 6 个 URL 与签名必须逐个相同，且不能夹带 Tauri 入口，签名只计一次 |
| 18 份 Minisign 签名 | 两种桌面的 10 个通道包及 8 个 DEB、RPM。文件名、版本和原始内容都需匹配 |
| 4 组 AppImage | 检查类型、系统架构、`.upd_info`、对应 `.zsync` 的 URL、长度、内容标识和块表尺寸。Tauri 固定末版，Native 按本架构跟踪正式版。未应用差量 |
| 4 个 `dzc` 归档 | 核对各自的摘要文件、归档内容、主程序身份和架构。Arch 二进制包与源包只比对公开附件摘要 |

上述行有交集。`allow / OK` 仅表示本次文件复核通过。签名、候选清单和公开摘要不能替代独立构建证明或安装回执。历史通道附件如已被移除，不能使用新通道内容替代。

## 采集公开索引

[旧版发布脚本](https://github.com/qiyuanhuakai/dezirclip/blob/522da9db643d618a04cc9f2bb061d81eed27aae6/scripts/updater-release.mjs#L1801)按 `stable` 和 `preview` 选择通道。MyGo v0.3.3 客户端读取带 `native-` 前缀的文件。为避免写错通道，可先采集公开状态，然后在离线目录中检查并生成独立的索引。

以下命令需要可用的 GitHub CLI 和已存在的父目录。`build/clip-readback` 必须尚不存在。只有 `--capture-github` 会调用 GitHub CLI 读取公开发布信息。它通过 [GitHub 按标签查询版本](https://docs.github.com/en/rest/releases/releases#get-a-release-by-tag-name)和[分页列出附件](https://docs.github.com/en/rest/releases/assets#list-release-assets)核对清单，再用附件 ID 取得生效中的索引和预览控制文件。它不下载程序包，也不发布任何内容。

~~~powershell
.\bin\dz.exe clip --tag v0.3.3 --capture-github build/clip-readback `
  --report build/clip-readback.json
~~~

- `github.json` 是所选版本的精简清单。只有已公开版本可供取样。`channels/` 只保存当前通道，不复制历史备份、个人资料或临时下载链接。
- 2026 年 12 月 27 日的[公开回读记录](evidence/verification.json)核对了 53 个 v0.3.3 附件和 6 份生效文件。`stable.json`、[preview.json](../sdk/testdata/clip-v0.3.3/preview.json) 和 `native-stable.json` 与原件一致。另三份是 RC3 的 `native-preview.json` 和两个 AppImage 控制文件。
- 若前后读取到的发布状态发生变化、存在未完成的索引切换或预览文件不全，命令会放弃保存。`SOURCE_UNAVAILABLE` 时检查本机 `gh` 可用性、访问权限和网络状态。`captured` 只代表取样成功。安装包验签仍须提供本地制品。

## 检查首次 Native 通道切换

在发布目录里先核对旧客户端能看到什么，再核对 Native 客户端即将收到的六个包。单用 `--cutover` 只读取传入的目录，不下载或修改通道。复查 v0.3.3 时，可以复用上节下载的文件。

~~~powershell
.\bin\dz.exe clip --tag v0.3.3 --cutover build/clip/v0.3.3 `
  --artifacts build/clip/v0.3.3 --report build/clip-cutover.json
~~~

[实测结果](evidence/clip-cutover.json) 匹配 6 个 MyGo 包、6 份签名和 2 个 AppImage 的 `.zsync` 控制文件。两份索引的文件指纹与取样计划一致。只检查索引时可去掉 `--artifacts`，命令会返回 `pending / PROOF_MISSING` 和退出码 2。缺失索引时查看 `failed`，程序不会从套件补入文件。

首次切换时，按下表准备 `--cutover` 指向的目录。表中列出首次预览切换和未来正式切换的不同输入。

| 检查场景 | stable.json | native-stable.json | 另需提供 |
| --- | --- | --- | --- |
| v0.3.3 复查 | v0.3.3 原文件 | v0.3.3 原文件 | 使用已固定的发布清单 |
| v0.4.0-rc.1 候选 | v0.3.3 原文件 | v0.3.3 原文件 | `native-preview.json` 及两份预览控制文件 |
| v0.4.0 首次正式切换 | v0.3.3 原文件 | 六个新 MyGo 入口 | 对应正式版发布清单 |

下面是取得实际候选文件后的用法。将目标版本改成正式标签即可检查首次正式切换。

~~~powershell
.\bin\dz.exe clip --tag v0.4.0-rc.1 --cutover staging/channels `
  --github-snapshot staging/github.json --artifacts staging/files `
  --report build/first-native-review.json
~~~

- `staging/github.json` 按[精简清单格式](../sdk/testdata/clip-v0.3.3/github.json)列出发布的全部附件。检查会拒绝旧桌面的安装包、错误仓库、重复 ID、版本或预发布标记不一致，以及缺失的签名和控制文件。它无法独立确认提供者是否隐去了远端附件。
- `staging/files` 放六个 MyGo 通道包和同名 `.sig`、两个 AppImage 的同名 `.zsync`。签名使用 v0.3.3 已固定的公钥验证。预览版还要在 `staging/channels` 放置 `DezirClip-MyGo-preview-amd64.AppImage.zsync` 与 `DezirClip-MyGo-preview-aarch64.AppImage.zsync`，内容分别与发布目录中对应架构的控制文件完全一致。
- 旧稳定索引按原始字节固定，改动说明文字或格式也会触发复核。若同时提供 `preview.json`，还会核对旧预览索引指纹。未提供时报告省略 `legacyPreviewSHA256`。此检查只适用于从 v0.3.3 发起的首次切换。正式切换后要重新固定 Native 稳定基线，再验证下一轮预览。
- `allow / OK` 只表示所列桌面文件和本地索引一致。其余包的实际内容、构建来源、服务端原子切换、用户数据保留及安装回退各自验收。`productionReady` 始终为 `false`。

## 复验已发布的 Native 预览版

从 Kit 源码根目录执行下列命令。第一次需要 GitHub CLI 和网络，后两条复用本地附件。每个版本的 14 份附件放在 `build/clip/<标签>/files/`，总计约 289 MB。

~~~sh
node scripts/fetch-fixtures.mjs --clip-previews build/clip
node scripts/fetch-fixtures.mjs --verify-only --clip-previews build/clip
node verify.mjs --clip-previews build/clip
~~~

[RC1](../sdk/testdata/clip-v0.4.0-rc.1/github.json)、[RC2](../sdk/testdata/clip-v0.4.0-rc.2/github.json) 和 [RC3](../sdk/testdata/clip-v0.4.0-rc.3/github.json) 各有 33 项发布记录。脚本核验每版 6 个桌面程序、6 份 Minisign 签名和 2 个 AppImage 控制文件。其余条目只核对元数据和命名，RPM 用 `0.4.0-0.rc.2`，Arch 用 `0.4.0rc2`。不会运行安装包。

[回放脚本](../scripts/check-previews.mjs) 用冻结的 v0.3.3 通道生成 RC1，再依次用上一版的清单、索引及制品生成 RC2 和 RC3。三次均逐字节对比新索引和两个控制文件。缺少上一版证明、回放同版或混入 Tauri 入口会停止。结果在 `Published DezirClip Native previews`。省略 `--clip-previews` 时只检查元数据，`verified` 和 `rebuilt` 均为零。

## 离线生成 Native 索引

`--stage-native` 以 `--cutover` 指定的当前通道为基线。在新目录里构建候选，验签、比对摘要、重新打开生成文件并检查基线未变后才保留目录。不会替换已有输出，不会在结果中写入 `stable.json` 或 `preview.json`。可先用公开版本重现一次。

~~~powershell
.\bin\dz.exe clip --tag v0.3.3 --cutover build/clip-readback/channels `
  --github-snapshot build/clip-readback/github.json --artifacts build/clip/v0.3.3 `
  --stage-native build/native-rebuilt --report build/native-rebuilt.json
~~~

只给原始 `stable.json` 和 14 份对应文件也可以重建 v0.3.3。重建出的 `native-stable.json` 为 6,454 字节，公开样本与输出的 SHA-256 均为 `6b56d242573a0e47355cdfc888954f3f9a3a52257a585084a9bac8440b4278d3`。缺失或损坏的制品、错误密钥、现有输出目录及被改动的旧索引都会使生成失败。

首次后继版本须提供实际的 GitHub 清单和对应签名制品。下例只说明候选版参数，未提供可发布的 v0.4.0 文件。

~~~powershell
.\bin\dz.exe clip --tag v0.4.0-rc.1 --cutover staging/current-channels `
  --github-snapshot staging/github.json --artifacts staging/files `
  --notes staging/release-notes.md --stage-native staging/next-native `
  --report staging/review.json
~~~

两份稳定索引都必须仍为 v0.3.3。预览版只生成 `native-preview.json` 和两份预览控制文件，首次正式版只生成 `native-stable.json`。`--notes` 可省略，提供时使用不带 BOM 的 UTF-8 文本，最多 64 KiB。索引上限与原版客户端一致，为 256 KiB。报告的 `preparedFiles` 给出每个文件的大小和 SHA-256。命令不执行远程切换。

### 连续验证候选版

只要已有独立预览索引或任一控制文件，生成后继版本时就需要 `--previous-preview`。先以当前生效的候选版为标签采集到 `staging/previous`，再以新版本为标签采集到 `staging/proposed`。每个目录都保留独立取得的 `github.json` 和 `channels/`，另在各自的 `files/` 放入对应的 14 份制品和签名。以下标签用于说明流程。

~~~powershell
.\bin\dz.exe clip --tag v0.4.0-rc.2 --cutover staging/proposed/channels `
  --previous-preview staging/previous --github-snapshot staging/proposed/github.json `
  --artifacts staging/proposed/files --stage-native staging/next-native `
  --report staging/review.json
~~~

工具独立复验两组签名、版本、文件名和内容，比较两次采集的六份当前通道文件，并在输出前重读。新版的版本号和发布时间须晚于现有预览，两个版本不可复用发布 ID 或附件 ID。缺失制品、通道变动或复用同一版本都会阻止生成。`previousPreview` 单独记录前一版的证据。首次转正式版时使用相同参数并更换新标签及输入。两个稳定通道已不再同时指向 v0.3.3 后应重新审定基线。

## 重放原版桌面的更新判断

可在已有 DezirClip 本地 Git 仓库、Go 1.25 或更新版本、Rust 2024 工具链以及发布时所用 Cargo 依赖缓存的机器上执行。无需切换或清理产品工作区。

~~~powershell
node scripts/replay-clip-host.mjs --repo "$HOME\dezirclip"
~~~

[回放脚本](../scripts/replay-clip-host.mjs) 从 Git 对象中读取 [v0.3.2 的请求实现](https://github.com/qiyuanhuakai/dezirclip/blob/b17868f2869b016756ce00b41ae3633ac3b10c46/frontends/dzc-surface/cmd/dzc-desktop/updater.go) 和 [v0.3.3 的请求实现](https://github.com/qiyuanhuakai/dezirclip/blob/522da9db643d618a04cc9f2bb061d81eed27aae6/frontends/dzc-surface/cmd/dzc-desktop/updater.go)。两个版本的 Go 编码器和 Rust 手动更新判断代码逐字节相同。脚本核对源码指纹，要求 14 个 Rust 依赖均在两份锁文件中。只编译这些源码和[测试连接代码](../scripts/clip-host)，在临时目录离线运行。原版 Go 调用通过标准输入输出与 Rust 交换数据。网络响应、子进程路径、当前版本和平台来自测试输入。

| 请求端 | 稳定通道 | 明确选择预览时追加 | 收到实发稳定清单 |
| --- | --- | --- | --- |
| MyGo v0.3.2 | `stable.json` | `preview.json` | 六个目标均可选 v0.3.3，同系统和架构的 MyGo 文件及其签名与原始清单一致 |
| MyGo v0.3.3 | `native-stable.json` | `native-preview.json` | 六个目标均为当前版本，未给出重复安装候选 |

[验收报告](evidence/verification.json) 的 `DezirClip Go and Rust` 项包含 11 个上游单元测试、24 个稳定记录回放（含预览索引返回 404）、6 个真实旧预览索引回放、18 个模拟后继组合、42 个连续候选版判断与 66 个拒绝情形（其中 6 个缺少空 `platforms` 对象）。v0.3.2 客户端同时读到旧预览 v0.3.0-rc.4 与稳定 v0.3.3 时，六个目标都选择 v0.3.3。原版回放中的 v0.4.0、rc.1 和 rc.2 只提供测试元数据。另有[临时密钥签名测试](../sdk/internal/release/cutover_test.go)，生产入口拒绝这些测试签名。真实 v0.3.3 的 Minisign 实物验证由 `dz clip` 单独完成。回放没有启动实际桌面、产品 CLI、剪贴板服务或安装器，也没有在其他操作系统上执行程序。

## 如何核对候选包

`dzc` 的便携包仅供独立 CLI 使用。通用桌面模板和 `dz pack` 不会以 `dezirclip` 身份生成便携应用。`portable-v1` 及 v2 的原生便携应用绑定也拒绝该组合。历史 CLI 文件仍可通过只读 v1 接口和 `dz hosts` 核对。请使用产品自己的 MyGo 打包流程和 `dz clip` 查验桌面通道。

未指定 `--capture-github` 时，`dz clip` 只使用本地输入。产品版本使用规范标签。v0.3.3 之后的预发布版也属于单桌面，包括 v0.3.4-alpha.1 和 v0.4.0-rc.1。当前实现以 v0.3.0 起的文件命名和签名格式为兼容基线。

| 系统 | MyGo 平台 | 通道制品 | 旧 Tauri |
| --- | --- | --- | --- |
| Windows | `windows-x86_64`、`windows-aarch64` | NSIS setup | 仅至 v0.3.3 |
| Linux | `linux-x86_64`、`linux-aarch64` | AppImage | 仅至 v0.3.3 |
| macOS | `darwin-x86_64`、`darwin-aarch64` | DMG | 无 |

- v0.3.3 可在 `--channel stable.json` 之外指定 `--native-channel native-stable.json`。后续版本直接把 Native 通道传给 `--channel`。从 v0.3.3 开始，提供发布清单时，AppImage 必须有同名 `.zsync` 附件。
- 保留 `mygo_platforms` 下六个入口，且必须保留空对象 `"platforms": {}`。[v0.3.3 Rust 解析器](https://github.com/qiyuanhuakai/dezirclip/blob/522da9db643d618a04cc9f2bb061d81eed27aae6/crates/dzc-host/src/update.rs#L184-L190) 仍要求该字段。省略它会导致桥接客户端无法读取更新，写入 Tauri 入口也会被拒绝。缺少 MyGo 目标时返回 `PROOF_MISSING`。
- `--github-snapshot` 读取[精简 GitHub 清单示例](../sdk/testdata/clip-v0.3.2-github.json)。要求完整列出所有附件及其 ID、更新时间、状态、大小和 SHA-256。除通道包及 `.sig` 外，允许已知的 Linux 包、Arch 源包和 `dzc` 及其配套文件。未知的附件格式须先复核。只给清单或通道时，不能宣称已验证制品。
- `--channel`、`--public-key` 与 `--artifacts` 一起使用才会读取每个通道包并验证 Minisign 签名、文件名与版本。提供完整清单后还会比对包的大小、摘要及通道内签名和 `.sig` 附件的摘要。只检查通道对应的实际文件。其他附件的元数据不能代替二进制验收。
- 单桌面阶段只认当前 MyGo 命名约定。若 v0.4.0 移除文件名中的 MyGo 标记或更改签名与通道格式，需同时更新 [Go 映射](../sdk/internal/clipprofile/profile.go)、[官网手动下载配置](../site/manual-downloads.json) 和真实回归样本。不要靠去掉变体检查来兼容改名。

下面的命令复验 v0.3.2。示例从历史测试计划读取已经固定的公开验证密钥。接入实际产品时应使用宿主独立固定的公钥，禁止从下载内容中选取公钥。

~~~powershell
node scripts/fetch-fixtures.mjs --clip build/clip/v0.3.2
$hosts = Get-Content -Raw -Encoding utf8 sdk/testdata/hosts/set.json | ConvertFrom-Json
$key = ($hosts.products | Where-Object id -eq 'dezirclip').publicKey
.\bin\dz.exe clip --tag v0.3.2 --github-snapshot sdk/testdata/clip-v0.3.2-github.json `
  --channel build/clip/v0.3.2/stable.json --artifacts build/clip/v0.3.2 `
  --public-key $key --report build/clip-v0.3.2.json
~~~

[实测结果](evidence/clip-v0.3.2.json) 覆盖了 v0.3.2 的 49 项元数据和 10 份通道制品。v0.3.0 的旧候选策略、18 份签名和独立 CLI 在 [hosts.json](evidence/hosts.json) 中单独记录。历史策略 `dual-desktop-arch-v1` 不适用于 v0.4.0。新版候选证明格式由实际发布流程决定。

## 产品端仍需完成的交接

1. 在隔离环境中验证旧客户端始终保留最后可用版本，核对 MyGo v0.3.3 自动转向独立通道的行为，覆盖正式版和预览版。
2. 用独立测试用户验证退出旧进程、Host 排他锁、数据库备份与恢复、权限、托盘、自启动和快捷键。新桌面必须复用正确的数据目录。切勿为测试直接复制、上传或覆盖个人剪贴板数据。
3. 原宿主负责用户确认、helper 交接、安装、启动回执与回滚。安装来源为包管理器时继续通过对应管理器更新。独立 CLI 不参与桌面自动更新。
4. 在后续 MyGo 构建上按新候选格式重新核对通道与附件。将缺架构、安装失败和恢复演练结果纳入发布审查。`productionReady` 在此适配器中始终为 `false`。
