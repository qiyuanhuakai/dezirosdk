# 实测记录与复验指南

[验收摘要](verification.md) · [验收数据](verification.json) · [文件计数](fixtures.json) · [未启用样本](registry.json) · [未启用时的发布结果](release-gate.json) · [官网对比](site.json)

这份记录来自 Windows x64 上的一次本地开发构建。它涵盖已发布的公开附件、原型 ZIP、独立测试密钥和隔离工程。原型 ZIP 与第三方应用安装包均未打入套件。没有运行下载的产品程序，也没有用生产私钥签发内容。

`registry.json` 和 `release-gate.json` 用[六个产品待启用的固定配置](../../site/testdata/pending/update-products.json)回放 `NO_TARGET`。运行 [正式发布校验](../RELEASE.md) 会改用当前启用的产品、受保护的远端历史和公开附件。

## 实物范围

累计核对 **198 个文件，2,855,677,857 字节**。数字包含签名、历史通道、校验表和候选元数据。每一行按实际落盘文件计数。另行随源码提供的清单、信任根和精简 GitHub 快照不重复计入。

| 样本 | 文件数 | 核验结论 |
| --- | ---: | --- |
| [Canvas v0.1.0](../../examples/canvas/audit-v0.1.0.json) | 6 | 6 个便携归档的大小、摘要、程序身份和架构可核对。darwin-amd64、linux-arm64、windows-arm64 带构建修改标记，结果为 `pending / PROOF_MISSING` |
| [Slides v0.2.8、v0.3.0](native.json) | 8 | 两版各 4 个归档。核对签名清单、目标、归档与二进制构建信息 |
| [Transito v0.4.10](native.json) | 13 | 7 个归档及 6 个 Linux 系统包。macOS universal 核对两个切片，专用目标优先 |
| [Menu v0.2.0](menu-proof.json) | 10 | 9 个签名 subject，实测 10 个附件。使用独立固定的 Sigstore 根和工作流来源身份 |
| [Broso v0.4.60](hosts.json) | 2 | Windows 安装包与校验表一致。未证明安装包签名、构建来源或安装可用性 |
| [DezirClip v0.3.0](hosts.json) | 50 | 49 个发布附件和 1 份历史通道。18 个 Minisign 签名，10 个通道入口，4 个 CLI 归档。Arch 包仅核对公开摘要 |
| [DezirClip v0.3.2](clip-v0.3.2.json) | 12 | 10 个桌面包、1 份稳定通道和 1 份候选记录。另核对 49 项附件元数据与候选记录。其余附件未重复下载 |
| [DezirClip v0.3.3](clip-v0.3.3.json) | 55 | 全部 53 个附件、两份稳定通道。核对 52 项候选记录、18 份 Minisign 签名、4 个 CLI、4 对 AppImage 和控制文件。独立 Native 通道的 6 个入口与旧通道一致 |
| [DezirClip v0.4.0-rc.1 至 rc.3](../DEZIRCLIP.md#复验已发布的-native-预览版) | 42 | 每版 6 个桌面包、6 个签名和 2 个 AppImage 控制文件。三次重建的预览索引和控制文件均逐字节匹配 |

[客户端迁移判断](clip-transition.json) 以 v0.3.3 为切换点，其中 v0.4.0 和预发布判断使用模拟输入。实际 RC1、RC2 和 RC3 的独立记录位于验收数据的 `Published DezirClip Native previews`。回归测试另用临时密钥与无执行能力的内容验证签名与拒绝路径。实物验收和模拟结果均不会批准安装。

[Canvas 源码复现](../CANVAS.md) 覆盖 6 个已发布主程序和 86 个随附资源条目。它们来自已计数的 6 个归档。详见 [15 次隔离构建的对照记录](canvas-rebuild.json)。

## 复验

仅检查已收录报告的一致性，不重新下载或执行测试时使用 `node scripts/evidence.mjs --check`。

从源码运行 `node verify.mjs` 可进行基础验收。`node verify.mjs --full` 增加竞态检测、独立 Sigstore 模块、预设组合、跨系统编译，以及在 Windows 主机上创建隐藏窗口的测试。未提供实物目录时只核对随附的冻结元数据，并在报告中标明范围。需要 Go、Node.js、Git，竞态检测另需可用的 cgo 工具链。首次运行可能下载 Go 模块。

要重放上表全部样本，请使用 GitHub CLI 获取公开文件。`fetch-fixtures.mjs` 只接收明确提供的样本目录，不覆盖已有文件。已有文件不匹配时会停止。所有文件缓存完整后，`--verify-only` 不需要联网。

~~~powershell
node scripts/fetch-fixtures.mjs --canvas build/canvas --native build/manifests --menu build/menu --hosts build/host --clip build/clip/v0.3.2 --clip-final build/clip/v0.3.3 --clip-previews build/clip
node scripts/fetch-fixtures.mjs --verify-only --canvas build/canvas --native build/manifests --menu build/menu --hosts build/host --clip build/clip/v0.3.2 --clip-final build/clip/v0.3.3 --clip-previews build/clip
~~~

把原始 `Deziro-Native-Kit-0.1.0.zip` 放在下载目录，或替换命令中的路径。只接受 SHA-256 为 `562f3b7bdaf5a600d376f5ff9282b55c8a42fdce454d6d3f374055aa3cd736d5` 的原型。原型复验会在独立临时目录执行它的旧测试。[官网回放](../../site/README.md) 需要准备 `build/site-base`。

~~~powershell
node verify.mjs --full `
  --baseline "$HOME\Downloads\Deziro-Native-Kit-0.1.0.zip" `
  --canvas build/canvas --canvas-source "$HOME\dezirocanvas" --native build/manifests --menu build/menu `
  --hosts build/host --clip build/clip/v0.3.2 --clip-final build/clip/v0.3.3 --clip-previews build/clip `
  --clip-source "$HOME\dezirclip" --website build/site-base --public-range --public-clip
~~~

`build/verification.json` 记录本次运行。`--canvas-source` 仅用于已有本地 Git 仓库且准备好 Go 1.27.5 模块缓存时。缺少某项可选输入时去掉对应参数，报告会如实标注。普通验收不会自动改写本目录的历史证据。维护者如需更新，先准备完整报告、`build/fixtures.json`、`build/site.json` 与 `build/discovery-benchmark.txt`，然后执行 `node scripts/evidence.mjs`。脚本会拒绝不完整实物、错误发布状态或含本机私有路径的报告。

## 证据能说明什么

- `--public-clip` 需要 `--clip-final DIR` 和可用的 GitHub CLI。Windows 记录中的 `Public DezirClip` 项另外读取了实时版本清单和六份生效文件，包含四份索引与两个控制文件，用本地签名制品复验 v0.3.3 稳定版和 RC3 预览版。公开通道继续推进后，这次固定版本的在线对照可能不再成立。默认离线验证使用归档样本。旧预览索引只做元数据回放，未下载 v0.3.0-rc.4 的安装包。

- `--clip-previews` 额外使用 RC1、RC2、RC3 真实桌面制品重建预览通道。三版的其余附件只核验公开的固定元数据。
- `--clip-final` 对六个 Native 制品逐个离线验签。每个制品都另测文件缺失、错误处理器和等长改动。Windows x64 的[桌面验签画面](../../preview/migration-verified.png)来自离屏交互，测试替代了文件选择器，保留真实文件读取与验签。
- `--public-range` 为可选联网项。它只访问一个 19,050,825 字节的公开发布附件，使用临时签名目录，读到 1 MiB 时停止首个响应，随后以 `206` 取回 18,002,249 字节。[统一记录](verification.json)中的 `Public HTTPS range` 列出主机、状态、字节数和最终核验。实际流量还包含协议开销和预读。不保存临时下载地址。去掉此参数即可跳过该联网项。

- [重启与恢复](lifecycle.json) 用真实的本机测试服务和模拟版本重放 16 个场景。成功确认 1 个、确认安全回退 8 个、进入恢复状态 4 个、切换前停止 3 个。见[场景与判读](../LIFECYCLE.md)。

- `--clip-source` 需要带 v0.3.2 和 v0.3.3 两个标签的本地 DezirClip 仓库以及 Rust 工具链和已缓存依赖。[源码回放](../DEZIRCLIP.md) 核对六个目标下的通道切换与候选选择。该参数省略时，验收不依赖 Rust。

- [Windows 隐藏窗口](windows-native.json) 在真实原生句柄下执行创建、尺寸调整、偏好落盘、关闭和退出。离屏测试另覆盖点击、输入、高对比度与焦点。未手动测试托盘、辅助技术、真实安装或多显示器操作。
- [离线演练](demo.json) 包含启动后重读信任状态、拒绝老快照、同长度篡改和暂存清理。HTTPS 响应由内存模拟。演练根和目录仅在本次生成的有效期内使用，报告中的时间不会随新运行自动延长。
- 18 次交叉编译来自 3 个项目乘以 Windows、Linux、macOS 的 amd64 和 arm64。目标主机上的真实启动和升级仍需各自验收。
- 另有 [6 份候选归档](pack-test.json) 来自带版本标签的临时测试工程。[本地演练](../TRIAL.md) 会按六个目标下载并复查内部程序。临时生成的桌面应用还按本机架构验证[启动偏好](../PREFERENCES.md)、正常下载、等长篡改、再次成功和跳过当前版本。程序均为真实构建，GitHub 发布记录与网络响应使用模拟数据。这六份不计入上方 198 个实物。
- [本地晋级结果](rehearsal.json) 记录预期指纹不符、两次提交、重复提交和回放旧目录。生成的 v1 与 v2 目录只在本地回放。生产发布保持关闭。
- [发现耗时](discovery-benchmark.txt) 对比 64 条记录每次完整验签和进程内复用已经认证的只读记录。只比较内存中的发现操作，不含网络、磁盘和安装。复用仅限同一主体及有效快照。复测命令如下。

~~~sh
go -C sdk test -run '^$' -bench '^BenchmarkDiscovery$' -benchmem -count=3 -benchtime=300ms ./verify
~~~

## 固定输入

[Canvas 矩阵](../../examples/canvas/matrix-v0.1.0.json) · [MyGo 清单与计划](../../sdk/testdata/native/set.json) · [宿主计划](../../sdk/testdata/hosts/set.json) · [DezirClip v0.3.2 取样](../../sdk/testdata/clip-v0.3.2.json) · [DezirClip v0.3.3 计划](../../sdk/testdata/clip-v0.3.3/plan.json) · [Menu 证明](../../adapters/sigstore/testdata/menu-0.2.0) · [旧版差异](../archive/baseline-0.1.0.json)

冻结输入描述对应版本，不保证等同于当前官网最新版本。重新获取同名附件时仍需匹配原摘要。不要用刚下载的摘要自动替换已有固定值。
