# Native Kit 0.2.0-dev.2 开发进度

从 [0.1.0 原型基线](archive/baseline-0.1.0.json) 和 [修订 0.2 审计](../Deziro-Native-Spec.md) 开始。下表写明每个结论适用的范围。[本次验收记录](evidence/verification.md) 列出实际执行的检查。[复验指南](evidence/README.md) 说明如何取样。

## 当前可以使用什么

- [v0.2.0-dev.2](https://github.com/qiyuanhuakai/dezirosdk/releases/tag/v0.2.0-dev.2) 的仓库标签和 `sdk/v0.2.0-dev.2` 指向同一份 [GitHub 签名提交](https://github.com/qiyuanhuakai/dezirosdk/commit/732135f8aba2a61e9c5a7f3828f1d8bda4057bb8)。已通过公共 Go 模块代理和直连解析，模块校验和为 `h1:6Mg0cb4suymOZYPmd6JUh1KbVy4UCT6+g0MrMH99uow=`。[跨平台 CI](https://github.com/qiyuanhuakai/dezirosdk/actions/runs/52142177691) 和 [发布构建](https://github.com/qiyuanhuakai/dezirosdk/actions/runs/52142211625) 通过。
- [Canvas v0.1.2](https://github.com/qiyuanhuakai/dezirocanvas/releases/tag/v0.1.2) 已沿用正式信任根发布。[官网](https://deziro.qiyuaner.moe/#dezirocanvas)提供六个便携包和[签名更新目录](https://deziro.qiyuaner.moe/updates/v2/dezirocanvas/timestamp.json)。Windows 与 Linux x64 的 v0.1.1 原版已接受序号 2，下载并校验 v0.1.2。保留下载包并手动启动新版后，再次检查确认已是最新。[验收范围](CANVAS.md)与[发布记录](RELEASE.md)分列两代正式程序和六目标面板测试。
- [v0.2.0-dev.1](https://github.com/qiyuanhuakai/dezirosdk/releases/tag/v0.2.0-dev.1) 已通过 Go 公共代理和 GitHub 直连获取验证。仓库标签和 `sdk/v0.2.0-dev.1` 都指向 [61f25f4](https://github.com/qiyuanhuakai/dezirosdk/commit/61f25f4cd84042b2c4ffcb0aff373fd1b72d769c)。独立工程已验证 `sdk/portable` 和 `sdk/cmd/dz`，模块校验和为 `h1:gaodrYoEBKVF0tHffCrJA/UXTVL5+K462PUgKPU+XWw=`。
- Starter 及由它生成的工程已升级到 [ui-native v0.10.2](https://github.com/qiyuanhuakai/deziro-ui/releases/tag/v0.10.2) 与 MyGo v1.0.0-beta.17。更新核心不依赖 MyGo 或界面模块。
- 0.2.0-dev.1 修复了经过符号链接时 `dz new` 和 `dz pack` 对 Go 工作区的路径处理。Windows 在目录被短暂占用时会重试移动，总退避时间最多 630 毫秒，仍然拒绝覆盖已有目标。见[工作区回归测试](../sdk/internal/project/module_test.go)、[打包测试](../sdk/internal/packaging/build_test.go)和[Windows 占用测试](../sdk/internal/fsx/movenew_windows_test.go)。
- 在本地全量验收后，针对 macOS 的紧凑窗口调整了 [DezirClip 迁移界面](../preview/migration-verified.png)。文件名跟随平台选项显示。两种语言均检查文件名与说明、页脚的位置，并在 Windows 和 Ubuntu 上重新测试了[文件选择与校验](../starter/migration_test.go)。
- [应用模板](MYGO-TEMPLATE.md)支持自定义 GitHub 所有者，生成独立的应用标识和仓库链接。`minimal` 只需要 MyGo 与界面依赖。其他预设可引用本地 SDK，或指定 `--sdk-version` 固定模块并启用 CI。各预设保留 [MITNC-1.0](../LICENSE) 许可文本。
- [已有产品试点](PILOTS.md)包括 Canvas 的手动更新入口和 Transito 的 MyGo 更新检查。早期试点已测试两套构建。Canvas 正式接入使用独立签名，Transito 保留原有更新公钥和安装流程。
- [DezirClip Native 预览通道](DEZIRCLIP.md#复验已发布的-native-预览版)已用 RC1、RC2、RC3 三批实物验证，包含从上一版证明重建下一份索引。v0.4.0 正式版仍待验收。

| 里程碑 | 已完成 | 还需要验证 |
| --- | --- | --- |
| M0 固化基线 | 原型 ZIP 逐字节指纹、9 个可重放差异、6 个产品向量和固定的公开附件记录 | 原型重放需另行提供原始 ZIP |
| M1 统一核心 | `verify` 包驱动签发前检查、Go API、CLI 和官网目录构建。Canvas 已在正式构建中使用，R03、R04、R07 已有回归 | 其他产品逐个核定策略和接入范围 |
| M2 可信发布 | [统一入口](RELEASE.md)核对 TUF、制品和 GitHub 托管构建证明。Canvas 已完成两次有条件晋级、官网部署、回读及[序号 1 到 2 的客户端迁移](https://github.com/qiyuanhuakai/deziro-release/commit/a6bbe121330180fa1ecf5db899652136c45866a3)。根和日常签发角色分开保管 | 同版本正式续签、其他产品的生产策略、跨账户恢复及正式换根演练 |
| M3 应用与模板 | 6 个预设、组合工程、独立模块模式、[启动检查与下载偏好](PREFERENCES.md)、多文档、[Starter 离线演练](../preview/lab-result.png)、[应用打包](BUILD.md)、[Windows 和 Linux 隐藏窗口](PLATFORMS.md) | 发布稳定版 Go 模块以及各平台可见桌面、快捷键、托盘和辅助功能验收 |
| M4 安装协调 | [六目标只读管道交接](TRIAL.md)、[实例锁与 16 个重启恢复场景](LIFECYCLE.md)、已签名的 MyGo 清单、Slides 证明、Menu Sigstore、Transito universal、DezirClip 两份稳定通道与[迁移向导](../preview/migration.png) | 安装归属、宿主排他锁、实际安装、启动确认和回滚尚未投入产品运行 |
| M5 分发扩展 | 直连和受控回退、[同会话续传](PROTOCOL.md#同一会话内的续传)、公开 GitHub 附件的范围请求实测、包管理器制品的只读验证 | 真实第三方线路、跨重启续传、系统包管理器和商店交接 |

[注册表](../site/update-products.json)启用 Canvas。配置本身不产生授权。`dz verify --workspace . --profile release` 仅在完整证据有效时放行。[未启用样本](../site/testdata/pending/update-products.json)保留 `NO_TARGET` 和退出码 2 的回归。下方验收记录中的 `release-gate.json` 属于该离线样本。

## 原型差异 R01 至 R09

| 编号 | 已经验证 | 保留边界 |
| --- | --- | --- |
| R01 | [跨进程快照](../sdk/verify/trust/store_test.go) 拒绝回退和同序号冲突，刷新使旧会话失效。[发布演练](evidence/rehearsal.json) 拒绝回放到旧内容 | 无持久状态的 v1 调用仍只知道当前数组 |
| R02 | [官网构建](../sdk/internal/site/build_test.go) 拒绝全过期目录，仅保留经重新校验的有效旧数据 | 生产回读使用受保护历史。过期旧目录不可继续使用 |
| R03 | [共享校验](../sdk/verify/engine_test.go) 和 [跨入口测试](../sdk/cmd/dz/contract_test.go) 一致拒绝 `v01.0.0` | 已在本地关闭 |
| R04 | 所有条目均由共享解析器核验。错误的 MyGo 文件名会阻止整份产品目录晋级 | 已在本地关闭 |
| R05 | [只读归档检查](../sdk/verify/artifact/archive_test.go) 核对 PE、ELF、Mach-O 和通用切片。[Canvas 复验](CANVAS.md) 已逐版本复现 v0.1.1 和 v0.1.2 的六个主程序，每版核对 86 个随附文件条目 | v0.1.0 的 3 个程序仍带 `+dirty`，旧版不会纳入应用内更新。后续版本均须提交独立来源证明并通过六目标核验 |
| R06 | [状态检查](../sdk/internal/site/build_test.go) 区分待启用、启用和停用，启用后缺少目录会拒绝空部署 | 静态官网可只发布营销页面，前提是无启用产品、无目录输入或输出 |
| R07 | [生成器](../sdk/internal/project/plan_test.go) 拒绝设备保留名、非法模块路径和已有目标。生成或编译失败不残留半成品 | 已在本地关闭 |
| R08 | [本地签发账本](../sdk/internal/release/ledger_test.go) 跨空输出目录约束同版本身份。[已受信历史](../sdk/verify/trust/store_test.go) 保护入口、提交和摘要。[本机指针](../sdk/internal/rehearsal/run_test.go) 拦截过时的并发写入 | [生产账本](RELEASE.md)已改用受保护历史和原子提交。旧的本地演练仍依赖本地状态，无法代替生产历史 |
| R09 | [兼容路由](../sdk/internal/release/native_test.go) 只在真实双切片核验后允许 Transito 的 universal 回退，专用制品优先 | 兼容仅限已声明的宿主路径。通用 v1 未开放任意跨架构回退 |

## 审阅项 S01 至 S09

| 编号 | 落地情况 | 尚未覆盖 |
| --- | --- | --- |
| S01 | [MyGo 证据](../sdk/verify/native.go)、[Menu 来源证明](../adapters/sigstore)、[DezirClip](DEZIRCLIP.md) 按产品检查。Broso 只校验摘要 | 受信构建凭证与真实宿主的安装决定 |
| S02 | [兼容副本](../sdk/client_test.go) 要求完整提交和固定摘要。v2 重新核对根、角色和历史 | 便携路径外的产品需各自的受信发布策略 |
| S03 | [单次暂存](../sdk/portable/session_test.go) 与[缓存管理](../sdk/cache_test.go) 覆盖竞争、限额、取消、异常退出、过期和清理。被替换文件保留。[一次性读取](../sdk/verify/trust/staged_test.go)覆盖取消、回调失败和信任状态变化 | 可信安装归属和交接时仍需由宿主重新确认文件 |
| S04 | [应用控制器](../starter/internal/app) 管理任务世代、字节进度、设置切换和取消。后端示例通过标准输入输出握手和关闭。[恢复演练](evidence/lifecycle.json)检查真实本地测试子进程与样本状态 | 实际产品的唯一更新协调器、重启确认与失败恢复 |
| S05 | [官网发布](https://github.com/qiyuanhuakai/deziro/actions/runs/52150575496) 固定工具摘要并重验远端账本。已逐字节核对 v1、v2 共五份线上文件，也检查了六个下载入口和未启用产品的缺失路径 | 下次续签后的缓存切换与客户端回读 |
| S06 | [轮换与撤销回归](../sdk/verify/trust/store_test.go) 覆盖双签根、时钟倒退、旧密钥拒绝与历史保留 | 根和日常角色已分开。跨账户长期恢复、委派和实际换根仍需验证 |
| S07 | 两个开发预览版均已通过 Go 公共代理与独立工程验证。[Canvas 正式版](https://github.com/qiyuanhuakai/dezirocanvas/blob/v0.1.1/go.mod) 固定使用 `v0.2.0-dev.2`，无需本地替换 | 正式稳定版标签及其下游升级回归 |
| S08 | [设置生命周期](../starter/internal/app/app_test.go)、[启动偏好回归](../starter/internal/app/preferences_test.go)和[视图交互](../starter/view_test.go)覆盖跨窗口撤回、跳过与延后、切换、取消、焦点和高对比度 | 需经真实产品采用后再稳定公开接口 |
| S09 | [Windows](evidence/verification.json) 和 [Linux](evidence/linux-verification.json) 分列离屏交互、原生隐藏窗口、交叉编译、模拟 HTTP 与实物校验。另测一个公开 GitHub 附件的 HTTPS 续传 | 未验证跨系统安装、真实第三方镜像、差量恢复和开机自启动 |

## 下一批验收

- Canvas 第 2 次发布的时间戳有效至 `2027-01-27T03:25:28Z`。以最新只读校验返回的 `validUntil` 为准。若仍是同一版，提前一周复核并完成同版续签。下次产品发布需复测进度刷新时取消下载、macOS 与 ARM64 的两代正式程序交接。
- DezirClip 已核对 [v0.3.3 末版及两个稳定通道](evidence/clip-v0.3.3.json)，通过六个 MyGo 制品的[单文件验签](DEZIRCLIP.md#校验一个下载文件)和 [v0.3.2 与 v0.3.3 原版 Go 和 Rust 判断代码回放](DEZIRCLIP.md)。[取样](DEZIRCLIP.md#采集公开索引)包含旧预览通道。套件可[离线生成 Native 索引](DEZIRCLIP.md#离线生成-native-索引)，下一次发布仍需实际候选文件、发布方晋级与独立测试用户的数据保留和回退验收。
- 继续核对官网已部署快照和客户端接受的序号。下一项是 Transito 的 MyGo 和包管理器路径，再根据两个产品的实际重复代码划分公共应用运行时。保持 deziro-ui 独立。
