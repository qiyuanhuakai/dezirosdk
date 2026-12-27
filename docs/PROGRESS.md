# Native Kit 0.2.0-dev.1 开发进度

从 [0.1.0 原型基线](archive/baseline-0.1.0.json) 和 [修订 0.2 审计](../Deziro-Native-Spec.md) 开始。下表写明每个结论适用的范围。[本次验收记录](evidence/verification.md) 列出实际执行的检查。[复验指南](evidence/README.md) 说明如何取样。

## 当前可以使用什么

- 0.2.0-dev.1 修复了经过符号链接时 `dz new` 和 `dz pack` 对 Go 工作区的路径处理。Windows 在目录被短暂占用时会重试移动，总退避时间最多 630 毫秒，仍然拒绝覆盖已有目标。见[工作区回归测试](../sdk/internal/project/module_test.go)、[打包测试](../sdk/internal/packaging/build_test.go)和[Windows 占用测试](../sdk/internal/fsx/movenew_windows_test.go)。
- 在本地全量验收后，针对 macOS 的紧凑窗口调整了 [DezirClip 迁移界面](../preview/migration-verified.png)。文件名跟随平台选项显示。两种语言均检查文件名与说明、页脚的位置，并在 Windows 和 Ubuntu 上重新测试了[文件选择与校验](../starter/migration_test.go)。
- [应用模板](MYGO-TEMPLATE.md)支持自定义 GitHub 所有者，生成独立的应用标识和仓库链接。`minimal` 只需要 MyGo 与界面依赖。其他预设可引用本地 SDK，或指定 `--sdk-version` 固定模块并启用 CI。各预设保留 [MITNC-1.0](../LICENSE) 许可文本。
- [已有产品试点](PILOTS.md)包括 Canvas 的手动更新入口和 Transito 的 MyGo 更新检查。已测试两套构建，生产信任配置和发布流程保持原状。
- [DezirClip Native 预览通道](DEZIRCLIP.md#复验已发布的-native-预览版)已用 RC1、RC2 两批实物验证，包含从上一版证明重建下一份索引。v0.4.0 正式版仍待验收。

| 里程碑 | 本地成果 | 离产品启用还差什么 |
| --- | --- | --- |
| M0 固化基线 | 原型 ZIP 逐字节指纹、9 个可重放差异、6 个产品向量和固定的公开附件记录 | 原型重放需另行提供原始 ZIP |
| M1 统一核心 | `verify` 包驱动签发前检查、Go API、CLI 和官网目录构建。R03、R04、R07 已有本地回归 | 下游产品和官网仍需逐个合入 |
| M2 可信发布 | 受限的 TUF 顶层角色、版本身份、离线和 HTTPS 刷新、本地签发账本、站点保留策略、[条件提交演练](REHEARSAL.md)与[六目标客户端回读](TRIAL.md) | 受保护的发布账本、独立来源证明、持久原子晋级、生产密钥运营与撤销演练 |
| M3 应用与模板 | 6 个预设、组合工程、独立模块模式、[启动检查与下载偏好](PREFERENCES.md)、多文档、[Starter 离线演练](../preview/lab-result.png)、[应用打包](BUILD.md)、[Windows 和 Linux 隐藏窗口](PLATFORMS.md) | 发布正式 Go 模块以及各平台可见桌面、快捷键、托盘和辅助功能验收 |
| M4 安装协调 | [六目标只读管道交接](TRIAL.md)、[实例锁与 16 个重启恢复场景](LIFECYCLE.md)、已签名的 MyGo 清单、Slides 证明、Menu Sigstore、Transito universal、DezirClip 两份稳定通道与[迁移向导](../preview/migration.png) | 安装归属、宿主排他锁、实际安装、启动确认和回滚尚未投入产品运行 |
| M5 分发扩展 | 直连和受控回退、[同会话续传](PROTOCOL.md#同一会话内的续传)、公开 GitHub 附件的范围请求实测、包管理器制品的只读验证 | 真实第三方线路、跨重启续传、系统包管理器和商店交接 |

当前六个注册产品均为 `pending`。`dz verify --workspace . --profile release` 返回 `NO_TARGET` 和退出码 2。它是发布门禁的预期结果。验收通过不会将任何产品改为启用。

## 原型差异 R01 至 R09

| 编号 | 已经验证 | 保留边界 |
| --- | --- | --- |
| R01 | [跨进程快照](../sdk/verify/trust/store_test.go) 拒绝回退和同序号冲突，刷新使旧会话失效。[发布演练](evidence/rehearsal.json) 拒绝回放到旧内容 | 无持久状态的 v1 调用仍只知道当前数组 |
| R02 | [官网构建](../sdk/internal/site/build_test.go) 拒绝全过期目录，仅保留经重新校验的有效旧数据 | 需要提供上一份完整可信部署。过期旧目录不可继续使用 |
| R03 | [共享校验](../sdk/verify/engine_test.go) 和 [跨入口测试](../sdk/cmd/dz/contract_test.go) 一致拒绝 `v01.0.0` | 已在本地关闭 |
| R04 | 所有条目均由共享解析器核验。错误的 MyGo 文件名会阻止整份产品目录晋级 | 已在本地关闭 |
| R05 | [只读归档检查](../sdk/verify/artifact/archive_test.go) 核对 PE、ELF、Mach-O 和通用切片。[Canvas 复验](CANVAS.md) 复现 6 个程序的准确字节，核对 86 个随附文件条目 | 3 个程序仍带 `+dirty`。本地重建不能替代独立来源证明。未放行 Canvas |
| R06 | [状态检查](../sdk/internal/site/build_test.go) 区分待启用、启用和停用，启用后缺少目录会拒绝空部署 | 静态官网可只发布营销页面，前提是无启用产品、无目录输入或输出 |
| R07 | [生成器](../sdk/internal/project/plan_test.go) 拒绝设备保留名、非法模块路径和已有目标。生成或编译失败不残留半成品 | 已在本地关闭 |
| R08 | [本地签发账本](../sdk/internal/release/ledger_test.go) 跨空输出目录约束同版本身份。[已受信历史](../sdk/verify/trust/store_test.go) 保护入口、提交和摘要。[本机指针](../sdk/internal/rehearsal/run_test.go) 拦截过时的并发写入 | 丢弃本地状态会失去历史。跨机器仍需受保护的账本与原子提交服务 |
| R09 | [兼容路由](../sdk/internal/release/native_test.go) 只在真实双切片核验后允许 Transito 的 universal 回退，专用制品优先 | 兼容仅限已声明的宿主路径。通用 v1 未开放任意跨架构回退 |

## 审阅项 S01 至 S09

| 编号 | 落地情况 | 尚未覆盖 |
| --- | --- | --- |
| S01 | [MyGo 证据](../sdk/verify/native.go)、[Menu 来源证明](../adapters/sigstore)、[DezirClip](DEZIRCLIP.md) 按产品检查。Broso 只校验摘要 | 受信构建凭证与真实宿主的安装决定 |
| S02 | [兼容副本](../sdk/client_test.go) 要求完整提交和固定摘要。v2 重新核对根、角色和历史 | 缺少生产晋级服务与已部署 v2 目录 |
| S03 | [单次暂存](../sdk/portable/session_test.go) 与[缓存管理](../sdk/cache_test.go) 覆盖竞争、限额、取消、异常退出、过期和清理。被替换文件保留。[一次性读取](../sdk/verify/trust/staged_test.go)覆盖取消、回调失败和信任状态变化 | 可信安装归属和交接时仍需由宿主重新确认文件 |
| S04 | [应用控制器](../starter/internal/app) 管理任务世代、字节进度、设置切换和取消。后端示例通过标准输入输出握手和关闭。[恢复演练](evidence/lifecycle.json)检查真实本地测试子进程与样本状态 | 实际产品的唯一更新协调器、重启确认与失败恢复 |
| S05 | [官网补丁](../site/README.md) 从静态数据读取身份，固定工具摘要，启用更新时要求附件核对。回放不执行营销脚本 | 补丁仅在隔离目录应用过，未提交至线上仓库 |
| S06 | [轮换与撤销回归](../sdk/verify/trust/store_test.go) 覆盖双签根、时钟倒退、旧密钥拒绝与历史保留 | 生产密钥分权、离线长期恢复、委派以及实际运维演练 |
| S07 | [本地工作区与隔离模块代理](../sdk/internal/project/module_test.go) 验证版本化依赖，无 `local-sdk` 副本 | 正式模块标签与真实公共代理解析 |
| S08 | [设置生命周期](../starter/internal/app/app_test.go)、[启动偏好回归](../starter/internal/app/preferences_test.go)和[视图交互](../starter/view_test.go)覆盖跨窗口撤回、跳过与延后、切换、取消、焦点和高对比度 | 需经真实产品采用后再稳定公开接口 |
| S09 | [Windows](evidence/verification.json) 和 [Linux](evidence/linux-verification.json) 分列离屏交互、原生隐藏窗口、交叉编译、模拟 HTTP 与实物校验。另测一个公开 GitHub 附件的 HTTPS 续传 | 未验证跨系统安装、真实第三方镜像、差量恢复和开机自启动 |

## 下一批验收

- Canvas 的修复提交已在六个目标上重建为干净程序。下一个发布标签需要独立来源证明和正式签名。保留旧版本记录，避免覆盖同一标签下的附件。
- DezirClip 已核对 [v0.3.3 末版及两个稳定通道](evidence/clip-v0.3.3.json)，通过六个 MyGo 制品的[单文件验签](DEZIRCLIP.md#校验一个下载文件)和 [v0.3.2 与 v0.3.3 原版 Go 和 Rust 判断代码回放](DEZIRCLIP.md)。[取样](DEZIRCLIP.md#采集公开索引)包含旧预览通道。套件可[离线生成 Native 索引](DEZIRCLIP.md#离线生成-native-索引)，下一次发布仍需实际候选文件、发布方晋级与独立测试用户的数据保留和回退验收。
- 生产环境应将晋级权、站点部署权和签名密钥分离。在隔离的远端测试环境复验本地已有的并发晋级、失败重试和回滚拒绝，再验证历史备份恢复。每个产品单独启用。
