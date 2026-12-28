# 受保护的产品发布

Canvas 是第一个便携应用。生产校验只有一个入口，即 `dz verify --workspace . --profile release`。目录验签、附件检查、来源证明和受保护历史由一次调用收集。普通调用只读。增加 `--out` 可以在全新位置生成已批准的官网更新目录。只有带 `--candidate` 和 `--promote` 的调用才可能写入历史。

## 第 2 次发布与期限复查

2026 年 12 月 28 日，[Canvas v0.1.2](https://github.com/qiyuanhuakai/dezirocanvas/releases/tag/v0.1.2) 使用原有的更新公钥和初始信任根。生产校验核对了 26 条证据，在序号 1 的受保护提交上[有条件晋级至序号 2](https://github.com/qiyuanhuakai/deziro-release/commit/a6bbe121330180fa1ecf5db899652136c45866a3)。[Pages 部署](https://github.com/qiyuanhuakai/deziro/actions/runs/52217450262)后读回的五个更新文件与独立生成结果相同。[两个正式客户端的交接](CANVAS.md)覆盖 Windows 和 Linux x64。

序号 2 的快照 SHA-256 为 `875b229485da38a52b9f8c3844496e274c71bf5c885ed6a18888a2fd53c4ef20`。本次最早到期的是时间戳，截止 `2027-01-27T03:25:28Z`，即北京时间 2027 年 1 月 27 日 11:25:28。序号 1 的期限不再决定最新目录的有效性。复核时请按[只读验证步骤](#现在可以验证什么)读取最新账本，查看获批产品的 `decision.validUntil`。历史日期不能代替实际校验。

有效期限制客户端接受旧目录的时间，防止镜像长期隐藏新版，见 [TUF 角色及有效期](https://theupdateframework.io/docs/metadata/)。本地程序不会因目录过期停用。用两份真实签名目录和 SDK 的可注入时间验证，序号 1 过期后一秒仍能刷新到序号 2。序号 2 到期前一秒可发现新版，达到截止时间时相同目录返回 `EXPIRED` 并保留最后的有效记录。版号不变时只需为同一批附件续签元数据，无需重打程序。

## 首次上线记录

2026 年 12 月 27 日（UTC），[Canvas v0.1.1](https://github.com/qiyuanhuakai/dezirocanvas/releases/tag/v0.1.1) 使用 [SDK v0.2.0-dev.2](https://github.com/qiyuanhuakai/dezirosdk/releases/tag/v0.2.0-dev.2) 完成第一次生产晋级。下列值用于复核当时的状态。日常检查请读取最新受保护历史。

| 项目 | 验收记录 |
| --- | --- |
| 构建 | [六目标验证](https://github.com/qiyuanhuakai/dezirocanvas/actions/runs/52146458311) 与[标签构建](https://github.com/qiyuanhuakai/dezirocanvas/actions/runs/52147804370)来自同一份签名提交。另见[独立重建](CANVAS.md) |
| 公开根 | [初始根](../site/update-roots/dezirocanvas.json) SHA-256 为 `249ff00a582f027657c4fd7d8bdf9e1000eff16363cb627372819db80914c5fc` |
| 快照 | 序号 1，[历史账本](https://github.com/qiyuanhuakai/deziro-release/blob/b06f4f4c92fc4f32674c042a45e638db9abcae1f/ledger.json)中的快照 SHA-256 为 `fa8f7df5d2625b0448875d11cffe83e7c51bcb0c9f5afdaa51f04b1395de2774`。首次批准的期限为 `2027-01-26T18:04:10Z`，已由序号 2 接续 |
| 决定 | 一个产品获批，其余五个待启用。26 条证据由 7 条快照与目标记录、1 条账本记录及各 6 条实物、公开附件和构建证明组成 |
| 晋级 | [批准提交](https://github.com/qiyuanhuakai/deziro-release/commit/b06f4f4c92fc4f32674c042a45e638db9abcae1f)直接接续固定起点。重复提交相同候选返回 `no_change / CURRENT`，历史未新增 |
| 官网 | [部署记录](https://github.com/qiyuanhuakai/deziro/actions/runs/52150575496)已回读。v1 目录、v2 时间戳、快照、目标和按摘要命名的目录共五份文件与独立生成的输出逐字节一致 |

首次写入尝试返回 `deny / BAD_SIGNATURE`，受保护历史未变动。当时的报告缺少具体环节，未能复现原因。重新核对相同候选、八个公开附件及来源证明后，完整校验通过并提交。期间没有更换密钥、重签候选、替换附件或跳过检查。

## 现在可以验证什么

用 Go 1.27.5 和已登录的 [GitHub CLI](https://cli.github.com/manual/gh_attestation_verify) 在仓库根目录运行。读取公开历史和来源证明需要网络。GitHub Actions 中使用只读 `GH_TOKEN`。校验会下载签名目录内的完整归档，并在私有临时文件里检查程序。请预留下载时间和磁盘空间。

~~~powershell
go -C sdk build -trimpath -o ../build/dz.exe ./cmd/dz
& ./build/dz.exe verify --workspace . --profile release --out build/site-readback --report build/release.json
if ($LASTEXITCODE -ne 0) { throw 'Release gate stopped' }
~~~

| 结果 | 含义和处理方式 |
| --- | --- |
| `allow / OK` | 所有启用的产品均有可验证的目录。查看 `history.mode` 判断本次是读回、预检还是有条件晋级 |
| `no_change / CURRENT` | 受信历史已经含有完全相同的版本和证据，重复晋级没有新增提交 |
| `pending / NO_TARGET` | 没有启用的产品。可用 `--workspace site/testdata/pending` 复验 |
| `pending / PROOF_MISSING` | 查看 `missing`、`products[].decision` 和 `rejected`，补充缺失的签名快照、附件或提供器 |
| `pending / SOURCE_UNAVAILABLE`、`RATE_LIMITED` | 保留旧部署。检查 GitHub 访问、网络和配额，等待后重试 |
| `deny` | 签名、作用域、版本、历史或内容冲突。保留旧状态，修正后重新验证 |
| `RECOVERY_REQUIRED` | 无法确定写入结果。先读回受保护历史，再决定是否需要重试 |

上述成功状态退出码为 0。拒绝为 1，缺少证据为 2，命令或本机配置错误为 3。读取时若启用产品不可用，构建停止且不写部分目录。生产模式拒绝 `--previous`，不接受任意上一次网站作为受信账本。

### 定位未通过的检查

主分支在 `v0.2.0-dev.2` 之后增加可选的 `failedCheck`。例如 `BAD_SIGNATURE` 搭配 `trusted_snapshot` 时应复核目录及 TUF 角色，搭配 `signed_tag` 时应检查标签提交的签名。`provenance_bundle` 表示证明文件读取或解析阶段，`attestation_verification` 表示 GitHub CLI 的证明校验阶段，`build_provenance` 表示已验证声明和实际构建条件或目标的比对阶段。旧的已发布 CLI 只有错误码和部分 `missing` 信息。

`failedCheck` 跟随对应的 `status` 和 `code`。候选被拒而旧版本成功保留时，检查 `products[].rejected`。旧版本也失败时再看 `previousRejected`。报告不输出外部进程原文、临时地址或密钥，检查名称本身不授予发布权限。

## 一次发布经过哪些检查

1. [产品注册](../site/update-products.json) 和 [产品公钥](../site/update-keys.json) 由发布人控制。独立的 [Canvas 初始根](../site/update-roots/dezirocanvas.json) 随应用内置。v1 原始签名信封和 TUF 角色均由 Go 核心验证。客户端遇到错误不会转去解析更宽松的更新源。
2. 从[独立发布仓库](https://github.com/qiyuanhuakai/deziro-release)读取受保护提交，检查签名、线性历史、防删除和防强推规则，回溯至[固定起点](https://github.com/qiyuanhuakai/deziro-release/commit/e0fcba7a56f1b866a53ad48b15ff490df18ea10c)。历史包含历次版本身份、角色序号、观察时间、前序摘要及当前已签名的完整目录。不会因清空本地缓存而重置。
3. [TUF 校验](../sdk/verify/trust/publication.go)拒绝同序号换内容、旧序号、同版本换包、旧稳定版覆盖当前稳定版、空矩阵和已过期的任一角色。发布按产品全矩阵进行。每个版本要求六个目标完整且来自同一提交。
4. [GitHub 证明提供器](../sdk/internal/promotion/inspect.go)核对标签所指提交的 GitHub 签名、公开状态、附件名称、长度与 SHA-256。先用 GitHub CLI 验证签名的校验表，再核对同一份已验证 SLSA 声明中的全部归档、仓库身份、工作流、标签、提交及 GitHub 托管执行器。重新下载每个公开归档，核对可执行文件格式、架构、Go 模块、入口、版本、源码提交及干净构建。最后再读一次附件清单和标签。
5. [统一决定](../sdk/verify/publish.go)逐个匹配签名目标、实物、公开附件和构建证明。证据绑定到同一产品、策略、快照和历史。历史报告、用户填写的成功标志和单独通过的 v1 签名均不能授权发布。
6. [条件提交](../sdk/internal/promotion/ledger.go)把账本和对应的角色字节放入一次 GitHub 签名提交，提交的父版本必须等于校验前看到的提交。并发冲突后重新读取和计算。若写入后连接中断，重新读取并比对实际父提交与完整内容。重试时不覆盖已发布的标签或附件。
7. 官网以只读权限重跑校验，一次生成 `updates/v1/<id>.json` 和 `updates/v2/<id>/`。兼容目录与 TUF 目标是相同字节。签名根、私钥、归档和候选目录均不复制到网站。根轮换时只复制已验证的后继公开根。预检不允许使用 `--out`。

多个产品可以在一批中独立审核。候选失败后，只能保留账本中经完整重验、仍有效的旧版本。报告记录 `retained` 与原始拒绝详情。若所有实际提案都失败，命令返回失败。若有一个产品连可保留的版本都没有，整批和官网部署都不推进。

## 管理签发权限

仅在受信 Windows 机器上从审核过的源码编译 `dzsign`。这是专用签名工具，不提供部署权限。日常签署产品目录和顶层 TUF 的 targets、snapshot、timestamp。首次建根另用独立密钥，根角色不参与日常签署。五把 Ed25519 私钥用 [Windows 用户范围的 DPAPI](https://learn.microsoft.com/windows/win32/api/dpapi/nf-dpapi-cryptprotectdata) 分别加密，保存在当前用户的本地应用数据目录下。系统和当前用户拥有目录权限。密钥不出现在仓库、日志或 CI 中。同一用户下的恶意程序仍可能访问凭据，受信机器和账户需要单独保护。

~~~powershell
go -C sdk build -trimpath -o ../build/dzsign.exe ./cmd/dzsign
& ./build/dzsign.exe public --out build/inspect-public
~~~

`public` 只导出公开根和策略。`init` 仅用于首次建根，已有目录会拒绝重复初始化。正式 Canvas 已有初始根。勿删除、覆盖或在另一台机器上重新初始化。仅复制加密文件到新系统不保证可恢复。应把账户恢复资料和系统备份放到独立受控位置，验证可恢复性后再迁移设备。长期根轮换需新旧根双签，更新公钥和根之前另做客户端迁移验证。本版本不提供自动换根。

## 版本签发和晋级

以 `v0.1.2` 为例。产品仓库的 `release.yml` 从干净标签构建六个归档，生成 `SHA256SUMS.txt` 和 `provenance.sigstore.json`。先将这八个文件放到独立的 `build/canvas-assets`，目录中不要放日志、其他版本或私钥。签名工具会在读取日常密钥前检查标签和来源。仅将核对过的同一批文件发布到产品的 GitHub Release。公开回读完成后，更新目录才允许晋级。下列命令会实际签发，请先核对计划发布或续签的标签。

~~~powershell
$tag = 'v0.1.2'
$candidate = 'build/candidate-' + [guid]::NewGuid().ToString('N')
$issue = & ./build/dzsign.exe issue --tag $tag --artifacts build/canvas-assets --out $candidate
if ($LASTEXITCODE -ne 0) { throw 'Signing stopped' }
$base = ($issue | ConvertFrom-Json).base
~~~

首次发布新版本时，此时才将刚才那八份文件原样发布到 Canvas 的同名 GitHub Release。核对附件列表和摘要后，在原窗口继续运行。续签现有版本时保留原发布页和所有附件。

~~~powershell
& ./build/dz.exe verify --workspace . --profile release --candidate $candidate
if ($LASTEXITCODE -ne 0) { throw 'Public readback failed' }
& ./build/dz.exe verify --workspace . --profile release --candidate $candidate --promote $base
if ($LASTEXITCODE -ne 0) { throw 'Inspect current history before retrying' }
& ./build/dz.exe verify --workspace . --profile release
if ($LASTEXITCODE -ne 0) { throw 'Inspect committed history before deploying' }
~~~

同版本只能对同一批文件续签。签名端在交付前保留角色序号，允许失败后跳过序号。新的签发使用新目录。遇到并发写入，先读取最新账本再决定是否需要新签发。`--promote` 需要对专用仓库的写权限。构建网站的作业没有这一权限。

**续签周期**　根有效期五年，目录和目标六个月，快照三个月，时间戳三十天。按最早失效时间管理，建议提前七天用同一批归档重新签发并晋级，随后检查 Pages 的新序号。保留原标签。单独重跑官网构建不会延长有效期。若已经过期，本地应用仍可用，更新暂停至有效目录恢复。

续签前先核对当前批准的版本。将 `$tag` 设为该版本后，用 `gh release download $tag --repo qiyuanhuakai/dezirocanvas --dir build/canvas-assets` 在新目录取回原附件。不得重复 `init`，不得重新构建同一版本。签名回执的 `validUntil` 是本次可用期的截止时间。若发布方已换版本，改用新的批准标签。

账本成功读回后，在[官网工作流](https://github.com/qiyuanhuakai/deziro/actions/workflows/pages.yml)触发一次部署。核对 `https://deziro.qiyuaner.moe/updates/v2/dezirocanvas/timestamp.json` 和本次候选中的 `timestamp.json` 完全相同，再用受信客户端检查。若网站尚未更新，优先检查部署记录与缓存，避免重复签发。[签名回归](../sdk/internal/signing/vault_windows_test.go)用独立临时密钥验证了失效后的同版本续签、换包拒绝和未完成导出的序号保留。

**当前范围**　生产审核针对便携应用。`audit`、`trial`、`rehearse`、`native`、`hosts` 和 `clip` 输出 `evidenceRefs` 供审阅，复用同一类带身份的证据引用。未接入正式发布适配器的策略明确阻断。没有系统安装器授权、静默替换或重启权限。账本单文件目前限 900 KiB，单次回溯上限为 128 次晋级。接近上限时需审计后建立新检查点，不能自动重置信任。
