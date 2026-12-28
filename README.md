# Deziro Native Kit · 0.2.0-dev.2

用六种预设创建 MyGo 原生桌面应用，或在现有 Go 项目中单独使用更新 SDK。[Deziro](https://deziro.qiyuaner.moe/) 的命令行工具、更新检查和官网构建共用一套 Go 校验规则。

Six MyGo native desktop templates, the `dz` CLI and a Go SDK for checking updates. Source available under [MITNC-1.0](LICENSE).

[下载开发版](https://github.com/qiyuanhuakai/dezirosdk/releases) · [核验 GitHub 签名](docs/VERIFY.md) · [跨平台测试](https://github.com/qiyuanhuakai/dezirosdk/actions/workflows/check.yml) · [开发规范](Deziro-Native-Spec.md)

**本版打通了 Canvas 的便携更新发布流程。** [统一校验](docs/RELEASE.md)核对 TUF、GitHub 构建证明、六个公开归档和[受保护的发布历史](https://github.com/qiyuanhuakai/deziro-release)。只有 Canvas 配置为 `active`。其余五个产品仍为 `pending`。客户端提供手动检查、下载、验证和定位文件。

[开发进度与审计编号](docs/PROGRESS.md) · [实测记录](docs/evidence/README.md) · [校验协议](docs/PROTOCOL.md) · [官网补丁](site/README.md)

## 新建 MyGo 应用

需要 Git 和 Go 1.27.5 或兼容的更新版本。Linux 图形界面需要 GTK 4.14 或更高版本。用 [`dz new --owner`](docs/MYGO-TEMPLATE.md) 生成自己账号下的项目。第一次运行会下载依赖。

~~~sh
git clone https://github.com/qiyuanhuakai/dezirosdk deziro-kit
cd deziro-kit
go -C sdk run ./cmd/dz new my-notes --name "My Notes" --owner example-team --preset workbench --kit .. --dest ../../my-notes
go -C ../my-notes test ./...
go -C ../my-notes run . -tools
~~~

把 `example-team` 换成你的 GitHub 用户名或组织名。项目生成在套件旁边的 `my-notes` 目录，README 列出运行方法、修改入口和依赖配置。此命令只生成本地文件。

![在 Linux 上使用 My Notes 打开一份 Markdown 笔记，主窗口和编辑窗口各自独立](preview/my-notes-linux.png)

## 在已有应用中使用 SDK

在现有 Go 模块中选择需要的包。下面的命令固定开发版，使用前可先在 [Go 模块标签](https://github.com/qiyuanhuakai/dezirosdk/tags) 核对 `sdk/v0.2.0-dev.2`。

~~~sh
go get github.com/qiyuanhuakai/dezirosdk/sdk/portable@v0.2.0-dev.2
~~~

[DeziroCanvas v0.1.2](https://github.com/qiyuanhuakai/dezirocanvas/releases/tag/v0.1.2) 沿用 v0.1.1 的 SDK、更新公钥和信任根。Windows 和 Linux x64 已用两个正式版完成[跨版本更新验收](docs/CANVAS.md)。在「设置 → 软件更新」检查更新、下载并校验，点击「显示文件」。**先复制或解压下载包，再退出旧版。** 退出或重新检查会清除临时包。请手动启动新目录中的程序。v0.1.0 用户请先到[官网](https://deziro.qiyuaner.moe/#dezirocanvas)下载。

已有应用可以按需接入。[产品试点](docs/PILOTS.md)保留旧版 Canvas 的实验入口和 Transito 的 MyGo 接入示例。Transito 的正式更新通道保持原样。

**Canvas 复验**　v0.1.1 和 v0.1.2 各自的 6 个主程序均可从对应标签源码逐字节复现。v0.1.0 的 3 个 `+dirty` 标记保留为回归样本。[阅读对照实验](docs/CANVAS.md)

**DezirClip 迁移**　[v0.3.3](https://github.com/qiyuanhuakai/dezirclip/releases/tag/v0.3.3) 是 Tauri 末版。旧 MyGo 先升到 v0.3.3，Tauri 用户按提示手动迁移。v0.4.0-rc.1 和 rc.2 已用真实发布包[验证 MyGo Native 预览通道](docs/DEZIRCLIP.md#复验已发布的-native-预览版)。v0.4.0 正式切换仍为演练。

发布前可用 `dz clip --capture-github` [采集公开索引](docs/DEZIRCLIP.md#采集公开索引)，再用 `--stage-native` [离线重建 Native 通道](docs/DEZIRCLIP.md#离线生成-native-索引)。两个步骤均保留旧桌面的索引。

## 先试用

要检查升级中断后的行为，可运行 `.\bin\dz.exe lifecycle --out restart-test`。[重启与恢复演练](docs/LIFECYCLE.md) 用隔离的子进程和样本数据检查实例锁、启动确认与回退，不会触碰已安装的产品。

Windows x64 整合包解压后，双击 `bin/DeziroStarter.exe` 可以体验文本计数、明暗外观和中英文切换。`bin/DeziroWorkbench.exe` 的“文档”页可以新建、打开或另存 UTF-8 文本和 Markdown。“后端”页可以手动启动、检查和关闭本机示例子进程。两个应用都不需要启动服务器。未配置产品公钥时，检查更新按钮保持禁用。

Linux x64 整合包在 `deziro-kit` 目录下执行 `./bin/DeziroStarter -clip` 打开迁移向导，或运行 `./bin/DeziroWorkbench -tools` 打开工作台。图形界面使用 GTK 4.14 或更高版本。命令行检查可以单独运行。见[两个系统的启动与复验](docs/PLATFORMS.md)。

![Starter 工作区](preview/workspace.png)

选择 **离线演练 → 开始演练**，即可验证两次签名发布，并观察篡改、旧目录回放、并发写入冲突的处理结果。可取消或重试。演练只使用临时的文本包，不联网、不安装，不改变真实更新配置。此页只随套件的 Starter 提供，生成的新应用不包含样本签发代码。

![Starter 离线演练结果](preview/lab-result.png)

选择 **DezirClip** 页，或运行 `.\bin\DeziroStarter.exe -clip`，按当前桌面、安装方式和架构查看 v0.3.3 迁移建议。需要切换时，点 **校验安装包**，选择已下载的 MyGo 文件即可离线验签。[查看核验步骤](docs/DEZIRCLIP.md#校验一个下载文件)。点“v0.3.3 发布说明”会打开对应的 GitHub 页面。向导不运行安装包、不检测本机安装、不接触剪贴板，也不会进入新生成的应用。

![DezirClip 迁移页](preview/migration.png)

![Workbench 文档页](preview/workbench.png)

在解压后的 `deziro-kit` 根目录运行下面的 PowerShell 命令。离线演练仅生成两份带签名的示例快照和两个只含 `README.txt` 的 ZIP。每次请选择一个新目录，临时密钥只在内存中使用。

~~~powershell
.\bin\dz.exe version
.\bin\dz.exe demo --out .\build\demo
Get-Content -Encoding utf8 .\build\demo\result.json
.\bin\dz.exe rehearse --root .\build\demo\root.json --policy .\build\demo\policy.json --bundle .\build\demo\first --artifacts .\build\demo\samples --store .\build\local-site --expect empty --text-demo
~~~

正常结果会依次选中 `v1.0.0` 和 `v2.0.0`，重放旧快照得到 `CATALOG_ROLLBACK`，篡改同长度内容得到 `DIGEST_MISMATCH`，暂存清理结果为 `true`。示例元数据四小时后失效。可在另一个新目录重新生成。[手动重放步骤](docs/PROTOCOL.md#离线演练)

`dz rehearse` 把第一份快照编成静态目录。按照[本地晋级演练](docs/REHEARSAL.md)可以进一步测试过时写入、版本切换、幂等重试和回退拒绝。该命令只操作指定本地目录。

有自己的候选归档时，可以用 [`dz trial`](docs/TRIAL.md) 检查真实程序。它会使用本次新建的测试密钥，为本地快照签名，并按每个目标模拟客户端下载、复核归档和清理。加上 `--resume-check` 可模拟传到一半时断线，`--pipe-check` 可用独立子进程再次核对归档字节。不会执行归档中的程序。

## 从源码开始

建议使用 Go 1.27.5、Node.js 24 和 Git。此次 Windows 验收使用 Go 1.27.5 与 Node.js 22.24.0。不需要 npm 安装。首次构建需要 Go 模块代理或已填充的模块缓存。竞态检测另需本机的 cgo 编译环境。完整桌面示例依赖 MyGo v1.0.0-beta.17 和 ui-native v0.10.2。

~~~sh
node verify.mjs
go -C starter run .
~~~

`verify.mjs` 会构建 `build/dz` 和 `build/dzfeed`，在 Windows 上带 `.exe`。无需先构建即可使用兼容入口。

~~~sh
node new.mjs deziroexample "Deziro Example" ../deziroexample
go -C ../deziroexample test ./...
go -C ../deziroexample run .
~~~

## 生成自己的工程

其他 GitHub 账号或组织请使用 [`--owner` 创建自己的应用](docs/MYGO-TEMPLATE.md)。省略时沿用 Deziro 的默认命名。

### 生成 Deziro 系列项目

从套件根目录执行。Windows 整合包也可以把命令中的 `.\build\dz.exe` 改为 `.\bin\dz.exe`。生成器会在临时目录解析依赖并编译检查，成功后一次性提交新目录。请使用现有父目录下尚未创建的目标路径。

~~~powershell
.\build\dz.exe new dezironotes --name "Deziro Notes" --preset workbench --with hybrid,cli --dest ..\dezironotes --dry-run
.\build\dz.exe new dezironotes --name "Deziro Notes" --preset workbench --with hybrid,cli --dest ..\dezironotes
go -C ..\dezironotes test ./...
go -C ..\dezironotes run . -tools
~~~

退出示例应用后，可以打一个本机试用包。`dz pack` 会检查声明、目标架构、可执行文件和归档摘要。面向全部六个平台构建、生成候选矩阵和核对公开附件的步骤见[应用打包指南](docs/BUILD.md)。

~~~powershell
.\build\dz.exe pack --project ..\dezironotes --target windows-amd64-portable --out ..\notes-win
~~~

| 预设 | 生成内容 |
| --- | --- |
| `minimal` | 单个原生窗口和计数示例，依赖图中不含更新 SDK |
| `desktop` | 工作区、更新与[启动偏好](docs/PREFERENCES.md)、关于页、设置和本地诊断 |
| `resident` | 按配置目录区分单实例、托盘可用时隐藏窗口、退出和暂存维护 |
| `overlay` | 浮动时钟、穿透和复位，用户可主动注册全局快捷键，Wayland 下收敛可用操作 |
| `workbench` | 多文档窗口、保存和冲突提示、退出确认、MyGo 本地恢复副本 |
| `hybrid` | 通过标准输入输出连接示例后端，带请求编号、超时、健康检查和关闭 |

`--with cli` 添加 `-info`。除 minimal 外，可额外组合 `resident`、`hybrid`。项目元数据在 `deziro.project.json`，包含名称、版本、模块、能力、安装标识和目标平台。新产品版本从 0.1.0 开始，与模板版本分开。替换 `workspace.go` 可从自己的业务界面起步。

- 默认生成本地 `go.work`，引用套件的 `sdk/`。通常保留项目与套件的相对位置即可。跨盘或符号链接导致相对引用不可靠时，生成器会记录本机的绝对路径。`go.work` 已加入忽略清单。CI 示例保存在 `packaging/check.yml.example`。
- 除 `minimal` 外，可加 `--sdk-version v0.2.0-dev.2` 将 [SDK 模块](sdk/go.mod) 固定在 `go.mod`，生成后项目不再依赖本地 Kit，跨平台 CI 随之启用。`minimal` 本身不依赖 SDK。
- 只给 `--public-key` 使用 v1 兼容检查。同时给 `--trust-root` 和产品公钥可嵌入受信 v2 初始根。请从独立渠道核对它们。演练生成的根只能用于演练。
- `-snapshot FILE` 在不打开窗口、不读取个人设置的情况下渲染 PNG。可加 `-updates`、`-about`、`-dark` 或 `-lang en`。带附加页面的模板还支持 `-tools`。`-diagnostics` 只打印本地诊断，`-config-dir DIR` 指定一次独立的配置目录。

配置产品信任信息后，更新页默认手动检查。可选择启动时检查，便携版还能选择检查并下载。可以[跳过版本、延后 24 小时或恢复提醒](docs/PREFERENCES.md)。手动检查始终只查询可用版本。下载时可查看已写入的字节数和取消任务。应用会在内容核验、时效和会话检查都完成后才允许定位文件。默认私有暂存区使用本地文件锁和硬链接，限额 1 GiB，回收期限最长 24 小时。[查看缓存和清理边界](docs/PROTOCOL.md#单次暂存)

![深色更新页](preview/updates.png)

## 验收和打包

~~~sh
node verify.mjs --full
node scripts/package.mjs
node scripts/verify-dist.mjs
~~~

`--full` 增加竞态检测、独立 Sigstore 模块、六个预设和一个组合工程、三组工程面向六个目标的交叉编译。原始 ZIP、官网源码以及真实发布附件为显式输入，完整命令和取样说明见 [复验指南](docs/evidence/README.md)。`build/verification.json` 和 `build/verification.md` 记录实际运行的项目。

`node scripts/package.mjs` 从 `scripts/kit-files.txt` 收录的源码在独立目录重建工具，输出到 `dist/`。`--source-only` 只创建源码包与官网补丁。Windows 和 Linux x64 整合包分别包含源码、五个程序、模块清单与第三方许可文本。归档内含 `KIT-SHA256SUMS.txt`，外部交付件摘要在 `dist/SHA256SUMS.txt`。这些是本地开发构建，未做平台代码签名。

`node scripts/verify-dist.mjs` 复核交付清单，解压三个归档并与当前源码逐文件比对。若只打包源码，请同时使用 `--source-only`。Windows 或 Linux x64 上可对刚构建的本地套件运行 `node scripts/verify-dist.mjs --smoke --rebuild`，验证本机对应的五个程序、生成工程和源码验收。结果写入 `build/dist-verification.json`。

在已登录 GitHub CLI 的环境中运行 `dz verify --workspace . --profile release`。它从[受保护的发布账本](https://github.com/qiyuanhuakai/deziro-release)读回当前目录，逐个下载并验证公开制品。尚无签名快照时返回 `PROOF_MISSING`。`--workspace site/testdata/pending` 可重放六个产品都未启用时的 `NO_TARGET`。详见[签发、晋级与失败恢复](docs/RELEASE.md)。

## 源码导航

| 路径 | 用途 |
| --- | --- |
| [sdk/verify](sdk/verify) | 产品身份、规范版本、目录和策略、已验证记录复用、标准原因码 |
| [sdk/verify/trust](sdk/verify/trust) | TUF 元数据、受信历史、根轮换和离线或官网读取 |
| [sdk/verify/artifact](sdk/verify/artifact) | 只读检查便携归档、主程序、助手和真实二进制架构 |
| [sdk/verify/clip](sdk/verify/clip) | DezirClip 的发布清单、签名通道与桌面迁移判断 |
| [sdk/portable](sdk/portable) | 一次性手动暂存会话、签名绑定与内部程序复查 |
| [sdk/cmd](sdk/cmd) | `dz` 和 `dzfeed` |
| [adapters/sigstore](adapters/sigstore) | 独立的 Menu 来源证明模块及 `dzproof` |
| [starter](starter) | 桌面示例、无界面控制器、设置和交互测试 |
| [sdk/internal/project](sdk/internal/project) | 工程生成器、模板和独立模块测试 |
| [sdk/internal/packaging](sdk/internal/packaging) | 单平台和多平台便携应用归档、构建记录和候选矩阵 |
| [sdk/internal/rehearsal](sdk/internal/rehearsal) | 本地条件提交、静态站点和历史检查点 |
| [sdk/examples/lab](sdk/examples/lab) | Starter 的离线演练，隔离样本并在操作后清理 |
| [site](site) | 官网注册表、人工下载清单、Pages 补丁和回放数据 |

## 许可

Copyright © 2026 qiyuanhuakai. 以 [MIT + NO CLAUDE License（MITNC-1.0）](LICENSE) 提供源码。标识为 `LicenseRef-MITNC-1.0`。许可包含适用对象限制和再分发条件，使用前请阅读完整条款。

生成的项目带有 `LICENSE-Deziro-Native-Kit.txt`，用于保留模板代码的许可声明。第三方依赖、外部发布样本和证明文件各自保留原有权利与许可。整合包附带 `THIRD-PARTY-NOTICES.txt` 和模块清单。
