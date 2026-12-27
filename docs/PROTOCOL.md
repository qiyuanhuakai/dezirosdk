# 目录校验、信任历史与手动暂存

本页描述 0.2.0-dev.2 的实现。长期设计见 [规范第 4 至 7 节](../Deziro-Native-Spec.md)。客户端和命令行在受信主机上运行，配置目录和信任状态由宿主保护。远端不提供任意脚本、初始根、产品公钥或安装入口。

## 离线演练

若只想观察成功与失败的结果，打开套件内的 Starter，选择[离线演练](../preview/lab.png)。它通过[本地演练代码](../sdk/examples/lab)调用与命令行相同的客户端和发布端，清理后才展示成功。以下命令会保留样本，方便逐个复核。

Windows 整合包在解压根目录执行。源码开发者先运行 `node verify.mjs`，再将首行路径替换为 `.\build\dz.exe`。

~~~powershell
$dz = '.\bin\dz.exe'
$case = Join-Path '.\build' ('demo-' + [guid]::NewGuid().ToString('N'))
& $dz demo --out $case
$flags = @('--root', "$case\root.json", '--policy', "$case\policy.json", '--state', "$case\state", '--target', 'windows-amd64-portable', '--current', '0.1.0')
& $dz snapshot --bundle "$case\first" @flags
& $dz snapshot --bundle "$case\second" @flags
& $dz snapshot --bundle "$case\first" @flags
$LASTEXITCODE
& $dz snapshot --bundle "$case\second" @flags
~~~

前两次依次返回 `v1.0.0`、`v2.0.0`。第三次返回 `deny / CATALOG_ROLLBACK`，退出码为 1。最后一次重新接受第二份完全相同的快照。每条命令创建新进程，依靠同一个 `state` 子目录识别旧视图。

`demo` 使用固定的 `deziro-offline-demo`、虚拟提交号、一次性密钥和只含文本的包。每个顶层角色独立签名。额外的 `server` 目录展示模拟服务器布局，`samples` 保存样本 ZIP。演练通过内存 HTTP 传输验证来源路径、错误摘要、成功暂存及清理。生成数据没有发布权限，元数据四小时后过期。

## 从构建到本地目录

[`dz pack`](BUILD.md) 用于原生便携应用。开发模式可使用套件内的 SDK，候选模式还要求干净的带标签工作区。归档和矩阵记录的是本地读数。核对公开附件时要另取独立的发布记录。两者均不能替代签名。

[`dz trial`](TRIAL.md) 在一批便携包通过本地审计后，用独立临时测试密钥制作单版本签名样本，写入全新目录并回读。仅限本机测试。输出不含私钥和应用程序。

[`dz rehearse`](REHEARSAL.md) 在验证 v2 角色、签名版本、附件和历史检查点后，写入一个不可变的候选目录。只有指定前序指纹仍有效才更新本机 `head.json`。目录中 v1 兼容文件与 v2 目标逐字节相同。此操作没有向线上发布的权限。

## 命令行结果

| 进程状态 | 含义 |
| --- | --- |
| 0 | 当前检查通过，或检查完成且无适用的新版本 |
| 1 | 规则拒绝，例如签名、目标、历史或摘要不匹配 |
| 2 | 必需证据尚未齐备，当前动作不能继续 |
| 3 | 参数、配置或执行错误 |

上述约定适用于 `dz` 与 `dzproof`。兼容命令 `dzfeed` 保留 0.1 的 0/1 退出约定。正式发布必须同时确认动作是发布且全部要求满足。`diagnostics`、`Decision`、离线报告和历史 JSON 均不能还原安装权限。

## v1 兼容目录

[verify.Engine](../sdk/verify/engine.go) 接受 `inspect`、`discover`、`publish`。`verify.Policy` 由调用方提供，绑定产品、仓库、公钥、策略和目标。策略摘要包含版本和排序后的目标。`publish` 遇到单独的 v1 目录只会拒绝或等待证据。受信发布会话将 TUF、账本和逐个目标的实物、GitHub 附件与来源证明交给[统一决定](../sdk/verify/publish.go)。

- 目录上限 1 MiB 与 64 条记录。每个信封的 Ed25519 签名覆盖原始 payload。所有记录先验签并校验目标，包含过期和未选中的记录。拒绝重复键、键名别名、歧义字节编码、额外值和重复版本。
- 完整规范版本使用 `vX.Y.Z` 或正式的预发布形式。稳定通道不选预发布。预览通道按 SemVer 比较预发布编号。改回稳定通道不会降级。已安装版本可以省略 `v`。v1 不接受构建元数据后缀。
- 目标名称形如 `windows-amd64-portable`。制品长度上限 1 GiB。显式命名冲突会被拒绝。只看名字无法确认机器架构。受信发布集合还需要内容和来源证明。
- `Engine.Review` 验一次原始目录。`CatalogView.Records` 返回深拷贝，`Select` 按当前时间和通道重新判断。只有检查成功的视图可供选版。`Selection` 的属性私有，序列化后不能作为可消费的选择。
- `update.Select`、`Client.Check` 和 `Client.Stage` 保留 0.1 调用形式。新代码优先使用 `CheckWithDecision`、`StageFile` 与 `Close`。旧 `Stage` 成功后由调用者自行清理文件和目录。
- 默认从官网 `/updates/v1/<id>.json` 读取。旧的 `RawFallback` 必须同时配置完整提交和批准目录摘要，仅在对应来源不可用时尝试。禁止跟随可变分支、签名失败后换源或退回未校验内容。v1 单独使用时没有完整快照的防回放能力。

## v2 便携包试点

[trust.Config](../sdk/verify/trust/store.go) 接收宿主提供的 `InitialRoot`、`Policy` 和 `StateDir`。`Load` 从指定文件读取根和策略。`Refresh` 接受已物化的离线包。`RefreshSite` 使用同一验证逻辑，网址固定为 `https://deziro.qiyuaner.moe/updates/v2/<id>/`，拒绝重定向。便携应用的目录由[统一发布流程](RELEASE.md)生成。

| 离线包中的文件 | 相对于该产品网址的对象 | 校验 |
| --- | --- | --- |
| `roots/N.root.json` | `roots/N.root.json` | 可选，从下一根开始逐号轮换。新旧权限同时满足后立即持久化 |
| `timestamp.json` | `timestamp.json` | 受信时钟、角色签名、有效期与历史版本 |
| `snapshot.json` | `N.snapshot.json` | 使用 timestamp 指定的版本、长度和 SHA-256 |
| `targets.json` | `N.targets.json` | 使用 snapshot 指定的版本、长度和 SHA-256 |
| `catalog.json` | `<sha256>.catalog.json` | 哈希取自已验证的 targets，内容再按产品公钥验签 |

只在请求下一个根收到 404 时结束在线根轮换。其他角色缺失会阻断刷新。不同角色的版本号可以不同。在线请求只从已核验的上游角色推导对象名。每条产品链最多保留 64 次根轮换，根文件上限 128 KiB。当前剖面要求四个顶层角色、独立的角色密钥、可规范还原的公开密钥和一致快照。尚未开放委派或其他根扩展字段。

策略文件使用 `id`、`repo`、`profile`、`key`、`targets`。`key` 是标准 Base64 的产品公钥，`profile` 为 `portable-v1`，目标矩阵非空且限便携包。`demo` 的 `policy.json` 提供可直接阅读的结构示例。初始根应随受信安装包分发，在独立渠道核对。自签验证不能证明根来自正确的发布者。

TUF 目标集合精确覆盖以下对象。

- `updates/v1/<id>.json` 绑定完整 v1 信封数组。
- `products/<id>/<version>/<target>/<filename>` 绑定每个制品的长度和 SHA-256。签名 custom 字段包含 `schema=1`、`id`、`repo`、`component=app`、`variant=native`、`owner=user`、`version`、`target`、`revision` 和 `entry`。
- 同版本的文件集合、入口名和源码提交不能变化。续期可以更新有效期。绑定的提交是受信元数据中的声明，真实发布还须独立核实构建来源和附件内容。

`<id>.trusted.json` 记录初始根指纹、已接受的轮换、四个角色的版本与摘要、历史版本身份、策略摘要和最近观测时间。回退、同序号不同字节、时钟倒退超过五分钟、已知版本重新指向不同制品都会停止刷新。首次安装只能依靠内置根和有效期，无法凭离线数据知道全球最新版本。删除、恢复到旧备份或允许其他进程随意改写状态都可能破坏本地历史保障。

## 单次暂存

[portable.Discover](../sdk/portable/session.go) 取得与本次快照关联的单次会话。下载前后以及请求显示文件时重新核对历史、策略、时钟和有效期。切换通道、退出、取消时关闭旧会话。哈希和写入使用同一条下载流，完成后刷新文件，再提交临时文件名。

v2 便携应用会在允许定位文件前执行 [`Session.InspectArchive`](../sdk/portable/inspect.go)。它对本次文件句柄重读全量字节，与签名摘要匹配后才解码临时副本。程序的系统、架构、模块、版本、入口、源提交和干净构建标记都须通过。复验后再次检查快照。失败或取消会结束会话。此过程需要容纳归档副本与待检查程序的临时磁盘空间。v1 兼容调用缺少已签署的入口和提交绑定。

`DisplayPath` 只能用于定位文件。目录身份、文件身份、大小和修改时间用于发现常见替换，不能证明路径以后仍指向相同内容。没有允许跨进程传递的安装许可。受控对象通过 `Close` 清理，检测到对象被替换时拒绝操作替换物。应用中关闭窗口或切换通道会清理暂存，用户若想留存，可在关闭前另存副本。

[`Session.ObserveArchive`](../sdk/portable/inspect.go) 为[只读交接演练](TRIAL.md)提供一次性顺序读取。回调只在归档和签名构建绑定一致后运行。须遵守取消信号并完整读取，不得依赖读取中的临时结果。返回时会撤销读取器、复查信任状态并关闭本次暂存。Windows 检查副本禁止共享读取，关闭句柄时删除。Linux 与 macOS 写入前解除文件名关联。回执只证明一次传输完成。

### 进度和异常退出

应用示例用 `Client.StageFileWithOptions` 或 `portable.Session.StageWithOptions` 手动下载。`StageOptions.Progress` 在传输协程中报告已写入字节和签名清单声明的总长度，回调应立即返回。中途通知会合并。即使显示 100%，仍须等待摘要、有效期、取消状态与会话复验结束。包管理器负责的 `-managed`、`-deb`、`-rpm` 不走此路径。

选择 `DefaultCachePolicy()` 后，调用者传入的私有目录下会建立 `.deziro-staging-v1`。应用在每次启动手动下载时先检查上一次的暂存。也可以显式调用 `policy.Prune(ctx, dir)`。未指定 `Cache` 的旧调用保持原有的清理责任。

| 情况 | 应用行为 |
| --- | --- |
| 一个下载或已完成的暂存句柄仍在使用 | 同一缓存的后续写入与回收返回 `CACHE_BUSY`。`Close` 或进程退出释放文件锁 |
| 可识别的保留内容和新包合计超过默认 1 GiB | 在发起下载请求前返回 `CACHE_FULL`，不驱逐有效文件 |
| 进程异常退出 | 下次检查时，记录超过 24 小时或已过签名有效期才可回收。按先到的期限处理 |
| 文件已被替换、目录有额外条目或记录不全 | 跳过自动删除，`CacheReport.Skipped` 可用于提醒用户自行查看。旧版目录不参与回收 |

回收会核对目录名、记录、文件类型与原文件的硬链接，已完成文件还需复核 SHA-256。[缓存回归](../sdk/cache_test.go) 包括进程退出、内容替换和竞争场景。此模式用于能提供系统文件锁和硬链接的私有本地文件系统，例如 Windows 的 NTFS。Windows、Linux 和 macOS 使用各自的独占改名操作，已有同名目标会阻止提交。其他系统尚未接入。不能把共享目录、用户下载目录或特权安装器的工作目录当作此缓存。

## 旧版签发工具与恢复

`dzfeed -init -key <私有目录中的新种子路径>` 仅可初始化不存在的文件。工具同时创建 32 字节种子和相邻的 `.ledger.json`，标准输出仅为公钥。现有 0.1 种子缺少可信账本时拒绝签发。无需为演练运行这个命令。

签发前逐条核验账本签名。锁定产品后，同一标签必须保持完整目标集合一致。先持久化版本预留，再向候选目录写入可用记录。候选写入失败时，只能用同一份制品重试。过期记录仍保留在账本中。本地账本不能抵抗有权限重写整个私有目录的人，也无法替代受保护的远端比较并交换。

文件提交使用同目录临时文件和替换。签发、信任历史和新目录生成均使用独占锁。发生崩溃后若锁残留，先确认所有可能写入的进程已经退出，再保留现场并核实最后一次成功的信任历史或签发账本。只有确定原持有者不再运行时才能人工清除对应锁。历史损坏应从可靠备份恢复，禁止靠清空历史解除阻断。

## 同一会话内的续传

GitHub 直连可以通过 `StageOptions{Resume: true}` 启用[范围读取](../sdk/resume.go)。默认关闭。只有已经收到部分字节、仍持有同一个临时文件和摘要计算器、响应提供单个强 ETag 时才重试。最多两次，整轮共用 15 分钟和原有签名期限。取消、写入失败、空响应及签名失效都不会延长会话。Mirror 酱、框架自带下载和系统包管理器继续使用自身路径。

按 [RFC 9110 的 If-Range 规则](https://www.rfc-editor.org/rfc/rfc9110.html#section-13.1.5)请求剩余部分。首个请求只允许原 GitHub 附件和已批准的 HTTPS 跳转。补传锁定上次最终 URL，禁止再次跳转。必须是单段 `206`，保持原强 ETag，`Content-Range` 的起点、末尾和总长须与已写入字节及签名大小一致。返回完整 `200`、标识更换、范围错位、压缩或格式不明都会停止追加。临时地址和 ETag 只在内存中使用。

整个文件仍须通过原有 SHA-256、大小和信任状态检查。单次会话失败后清理本次暂存，下一次需重新发现候选。没有跨重启续传或并行分片。可用 [`dz trial --resume-check`](TRIAL.md#在本地演练中断) 离线练习。`node verify.mjs --public-range` 会额外访问一个公开的 DezirClip v0.3.3 Windows x64 MyGo 包，用临时测试目录模拟传输中断，再用内置发布记录验签。

## 产品适配的边界

- `dz native` 按明确的 MyGo 或 manifest-proof 策略解析冻结清单。检查签名、允许的仓库路径、归档入口和兼容架构。系统包不走便携包覆盖。MyGo 自身的归档验签和宿主安装步骤仍然必需。
- `dzproof` 是独立的 Menu 离线来源校验器。受信根与发布附件分离，固定来源和 Actions 工作流身份。核对标签、仓库和所有者数字 ID、标签提交、构建事件、签名证书时间、透明日志、签名 subject 与校验表。未来变更工作流或根需要重新审核。
- `dz hosts` 读取冻结在受信计划中的 DezirClip 公钥、历史通道指纹和版本身份。当前只接受已验证的 Minisign 流式 `ED` 格式，要求签名注释中的文件名、版本唯一且准确。区分 Tauri 与 MyGo 入口、独立 CLI 和包管理器。Broso 仅核验发布摘要及校验表。宿主锁、数据库保护、helper、权限、新进程确认与回滚仍由产品负责。
- `dz clip` 为 [DezirClip 桌面迁移](DEZIRCLIP.md) 提供只读建议。`--bridge` 固定核验 v0.3.3 的两份通道和完整清单。升级到后续版本时，Tauri 返回 `MANUAL_MIGRATION`，早于 v0.3.3 的 MyGo 返回 `BRIDGE_REQUIRED`，两者均为 `pending`。注册的 `hybrid-v1` 桌面策略只接受匹配的 MyGo 文件。
- Mirror 酱保持可选，默认未配置。真实凭据、CDN、差量安装和商店分发都没有通过本轮验收。
